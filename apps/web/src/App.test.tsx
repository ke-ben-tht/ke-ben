import '@testing-library/jest-dom/vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App';
import { apiClient } from './shared/api/client';
import * as sse from './shared/api/sse';
import { runViewTransition } from './shared/motion';
import * as webPush from './shared/notifications/webPush';
import type { CaseDetail, CaseItem, CaseSSEEvent, School, UserProfile } from './shared/types/api';

function jsonResponse(payload: unknown, status = 200): Response {
    return new Response(JSON.stringify(payload), {
        status,
        headers: { 'Content-Type': 'application/json' },
    });
}

function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

function createAbortableSSEStream(signal?: AbortSignal | null) {
    let controllerRef: ReadableStreamDefaultController<Uint8Array> | null = null;
    const encoder = new TextEncoder();

    const closeSafely = () => {
        try {
            controllerRef?.close();
        } catch {
        }
    };

    const stream = new ReadableStream<Uint8Array>({
        start(controller) {
            controllerRef = controller;
            if (signal?.aborted) {
                closeSafely();
            } else {
                signal?.addEventListener('abort', closeSafely, { once: true });
            }
        },
    });

    return {
        stream,
        pushText(text: string) {
            controllerRef?.enqueue(encoder.encode(text));
        },
        close: closeSafely,
    };
}

const counselorUser: UserProfile = {
    id: 'cou_1',
    username: 'tvv.linh',
    name: 'Cô Linh',
    role: 'counselor',
    prefs: {},
    status: 'active',
};

const schoolStaffUser: UserProfile = {
    id: 'stf_1',
    username: 'thay.nam',
    name: 'Thầy Nam',
    role: 'school_staff',
    school_id: 'sch_1',
    school_name: 'THPT Nguyễn Du',
    prefs: {},
    status: 'active',
};

const schoolsFixture: School[] = [
    {
        id: 'sch_1',
        name: 'THPT Nguyễn Du',
        level: 'thpt',
        sla_orange_mins: 240,
        sla_yellow_mins: 1440,
        created_at: '2026-12-01T00:00:00Z',
    },
    {
        id: 'sch_2',
        name: 'THCS Lê Quý Đôn',
        level: 'thcs',
        sla_orange_mins: 240,
        sla_yellow_mins: 1440,
        created_at: '2026-12-01T00:00:00Z',
    },
];

const caseSch1: CaseItem = {
    id: 'cas_1',
    case_code: 'KB-SCH1-01',
    school_id: 'sch_1',
    reporter_anon_code: 'KB-ANON1',
    is_witness: false,
    category: 'cyberbullying',
    imminent_danger: false,
    repeated: true,
    sleep_or_school_fear: true,
    lane: 'orange',
    status: 'new',
    escalated_to_school: false,
    flagged_unreliable: false,
    created_at: '2026-12-03T07:00:00Z',
    updated_at: '2026-12-03T07:00:00Z',
};

const caseSch2: CaseItem = {
    id: 'cas_2',
    case_code: 'KB-SCH2-02',
    school_id: 'sch_2',
    reporter_anon_code: 'KB-ANON2',
    is_witness: false,
    category: 'physical_assault',
    imminent_danger: true,
    repeated: false,
    sleep_or_school_fear: true,
    lane: 'red',
    status: 'new',
    escalated_to_school: false,
    flagged_unreliable: false,
    created_at: '2026-12-03T08:00:00Z',
    updated_at: '2026-12-03T08:00:00Z',
};

beforeEach(() => {
    const savedPreferences = new Map<string, string>();
    vi.stubGlobal('localStorage', {
        getItem: (key: string) => savedPreferences.get(key) ?? null,
        setItem: savedPreferences.set.bind(savedPreferences),
    });
    window.sessionStorage.clear();
    apiClient.clearToken();
});

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    window.sessionStorage.clear();
    vi.unstubAllGlobals();
    document.documentElement.removeAttribute('data-theme');
    apiClient.clearToken();
});

describe('App appearance', () => {
    it('follows the system initially and keeps the chosen appearance after remount', async () => {
        const systemScheme = Object.assign(new EventTarget(), { matches: true });
        const reducedMotion = Object.assign(new EventTarget(), { matches: false });
        vi.stubGlobal('matchMedia', (query: string) =>
            query === '(prefers-color-scheme: dark)' ? systemScheme : reducedMotion,
        );

        const login = render(<App />);
        expect(document.documentElement).toHaveAttribute('data-theme', 'dark');
        expect(await screen.findByRole('button', { name: 'Giao diện sáng' })).toBeInTheDocument();

        act(() => {
            systemScheme.matches = false;
            systemScheme.dispatchEvent(new Event('change'));
        });
        expect(document.documentElement).toHaveAttribute('data-theme', 'light');

        fireEvent.click(screen.getByRole('button', { name: 'Giao diện tối' }));
        fireEvent.click(screen.getByRole('button', { name: 'Giao diện sáng' }));
        login.unmount();

        systemScheme.matches = true;
        apiClient.setToken('staff_token');
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            if (input.toString() === '/api/me') return jsonResponse(schoolStaffUser);
            return jsonResponse([]);
        });
        render(<App />);
        const workspaceToggle = await screen.findByRole('button', { name: 'Giao diện tối' });
        expect(document.documentElement).toHaveAttribute('data-theme', 'light');

        fireEvent.click(workspaceToggle);
        expect(document.documentElement).toHaveAttribute('data-theme', 'dark');
    });

    it('mounts AsciiBackdrop backdrop across login and register, marks fallback without WebGL2, and unmounts after login', async () => {
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/auth/login') {
                return jsonResponse({ user: schoolStaffUser, token: 'staff_tok' });
            }
            return jsonResponse([]);
        });

        render(<App />);

        let initialBackdrop: Element | null = null;
        await waitFor(() => {
            initialBackdrop = document.querySelector('.intro-backdrop .ascii-backdrop-container');
            expect(initialBackdrop).toBeInTheDocument();
            expect(initialBackdrop).toHaveAttribute('data-fallback', 'true');
        });

        fireEvent.click(await screen.findByRole('button', { name: /Đăng ký bằng mã mời/ }));
        const backToLoginButton = await screen.findByRole('button', { name: 'Đăng nhập' });
        expect(document.querySelector('.intro-backdrop .ascii-backdrop-container')).toBe(initialBackdrop);

        fireEvent.click(backToLoginButton);
        expect(await screen.findByLabelText('Tên đăng nhập')).toBeInTheDocument();
        expect(document.querySelector('.intro-backdrop .ascii-backdrop-container')).toBe(initialBackdrop);

        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'thay.nam' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'matkhau123' } });
        fireEvent.click(screen.getByRole('button', { name: 'Đăng nhập' }));

        await waitFor(() => {
            expect(document.querySelector('.intro-backdrop')).not.toBeInTheDocument();
        });
    });

    it('does not mount AsciiBackdrop while restoring an existing session', async () => {
        apiClient.setToken('pending_token');
        const meRequest = deferred<Response>();
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return meRequest.promise;
            }
            return jsonResponse([]);
        });

        render(<App />);

        expect(screen.getByRole('status')).toHaveTextContent('Đang tải…');
        expect(document.querySelector('.shield-runner')).toBeInTheDocument();
        expect(document.querySelector('.shield-runner-body')).toBeInTheDocument();
        expect(document.querySelector('.intro-backdrop')).not.toBeInTheDocument();
        expect(document.querySelector('.ascii-backdrop-container')).not.toBeInTheDocument();

        meRequest.resolve(jsonResponse(schoolStaffUser));
        expect(await screen.findByText('Thầy Nam')).toBeInTheDocument();
        expect(document.querySelector('.intro-backdrop')).not.toBeInTheDocument();
    });
});

describe('App session, SSE stability, race safety, and checklist persistence', () => {
    it('renders the student web app on startup me() without calling staff endpoints or SSE', async () => {
        window.sessionStorage.clear();
        apiClient.setToken('tok_student');
        const calledUrls: string[] = [];

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            calledUrls.push(url);
            if (url === '/api/me') {
                return jsonResponse({
                    id: 'usr_student',
                    username: 'student',
                    name: 'Minh An',
                    role: 'student',
                    anon_code: 'HS-42',
                    prefs: { quick_report_label: 'Cần hỗ trợ' },
                    has_passcode: true,
                    status: 'active',
                } satisfies UserProfile);
            }
            if (url === '/api/cases') {
                return jsonResponse([]);
            }
            if (url === '/api/me/passcode/verify') {
                return jsonResponse({ valid: true });
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        expect(await screen.findByRole('heading', { name: 'Báo cáo' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: /Cần hỗ trợ/ })).toBeInTheDocument();
        const sidebar = screen.getByRole('complementary', { name: 'Điều hướng chính' });
        expect(within(sidebar).getByText('Minh An')).toBeInTheDocument();
        expect(within(sidebar).queryByText('HS-42')).not.toBeInTheDocument();
        expect(calledUrls).not.toContain('/api/cases');
        fireEvent.click(screen.getByRole('button', { name: 'Mở khóa hồ sơ' }));
        const dialog = await screen.findByRole('dialog');
        for (const digit of ['1', '2', '3', '4']) fireEvent.click(within(dialog).getByRole('button', { name: digit }));
        await waitFor(() => {
            expect(calledUrls).toContain('/api/cases');
        });
        expect(calledUrls).not.toContain('/api/counselor/cases');
        expect(calledUrls).not.toContain('/api/school/cases');
        expect(calledUrls).not.toContain('/api/counselor/events');
        expect(apiClient.getToken()).toBe('tok_student');
    });

    it('rejects unknown roles from startup me() with immediate logout', async () => {
        window.sessionStorage.clear();
        apiClient.setToken('tok_unknown');
        const calledUrls: string[] = [];

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            calledUrls.push(url);
            if (url === '/api/me') {
                return jsonResponse({
                    id: 'usr_other',
                    username: 'other',
                    role: 'guest' as unknown as UserProfile['role'],
                    prefs: {},
                    status: 'active',
                });
            }
            if (url === '/api/auth/logout') {
                return jsonResponse({ status: 'logged_out' });
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        const alert = await screen.findByRole('alert');
        expect(alert).toHaveTextContent('Tài khoản không hỗ trợ trên web.');
        expect(calledUrls).toEqual(['/api/me', '/api/auth/logout']);
        expect(apiClient.getToken()).toBeNull();
    });

    it('allows admin session to inspect staff views read-only without SSE and create non-admin users', async () => {
        apiClient.setToken('admin_tok');
        const calledUrls: string[] = [];
        const adminUser: UserProfile = {
            id: 'adm_1',
            username: 'admin.web',
            name: 'Tài khoản Admin',
            role: 'admin',
            prefs: {},
            status: 'active',
        };
        const escalatedSch1 = { ...caseSch1, escalated_to_school: true };
        const escalatedSch2 = { ...caseSch2, escalated_to_school: true };
        const detail1: CaseDetail = {
            case: escalatedSch1,
            messages: [],
            attachments: [],
        };
        const adminUsersList = [
            {
                id: 'stf_1',
                username: 'thay.nam',
                name: 'Thầy Nam',
                role: 'school_staff',
                school_id: 'sch_1',
                status: 'active',
                created_at: '2026-12-03T07:00:00Z',
            },
        ];

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            calledUrls.push(`${method} ${url}`);
            if (url === '/api/me') {
                return jsonResponse(adminUser);
            }
            if (url === '/api/admin/schools' && method === 'GET') {
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/admin/schools' && method === 'POST') {
                return jsonResponse(
                    {
                        school: {
                            id: 'sch_3',
                            name: 'THPT Chu Văn An',
                            level: 'thpt',
                            sla_orange_mins: 240,
                            sla_yellow_mins: 1440,
                            created_at: '2026-12-04T07:05:00Z',
                        },
                        invite_code: {
                            code: 'CVA2026',
                            school_id: 'sch_3',
                            max_uses: 100,
                            used_count: 0,
                            expires_at: '2027-03-04T07:05:00Z',
                            created_at: '2026-12-04T07:05:00Z',
                        },
                    },
                    201,
                );
            }
            if (url === '/api/admin/invites' && method === 'GET') {
                return jsonResponse([]);
            }
            if (url === '/api/school/cases') {
                return jsonResponse([escalatedSch1, escalatedSch2]);
            }
            if (url === '/api/school/cases?school_id=sch_2') {
                return jsonResponse([escalatedSch2]);
            }
            if (url === '/api/school/cases/cas_1') {
                return jsonResponse(detail1);
            }
            if (url.startsWith('/api/school/mood-summary')) {
                return jsonResponse({
                    school_id: 'sch_2',
                    days: 30,
                    min_students: 10,
                    sufficient_sample: false,
                    daily: [],
                });
            }
            if (url.startsWith('/api/school/heatmap')) {
                return jsonResponse({
                    school_id: 'sch_2',
                    days: 30,
                    min_reporters: 10,
                    sufficient_sample: false,
                    distinct_reporters: 0,
                    total_cases: 0,
                    by_location: [],
                    by_time_bucket: [],
                    by_category: [],
                });
            }
            if (url === '/api/admin/users' && method === 'GET') {
                return jsonResponse(adminUsersList);
            }
            if (url === '/api/admin/users' && method === 'POST') {
                return jsonResponse(
                    {
                        id: 'usr_new_staff',
                        username: 'doan.sch1',
                        name: 'Cô Hà',
                        role: 'school_staff',
                        school_id: 'sch_1',
                        status: 'active',
                        created_at: '2026-12-04T07:10:00Z',
                    },
                    201,
                );
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        expect(await screen.findByText('KB-SCH1-01')).toBeInTheDocument();
        expect(within(screen.getByRole('banner')).queryByText('Quản trị viên')).not.toBeInTheDocument();
        expect(calledUrls.some((item) => item.includes('/api/counselor/events'))).toBe(false);
        expect(screen.queryByText('Trực tuyến')).not.toBeInTheDocument();

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByText('KB-SCH1-01'));
        expect(await screen.findByText(/chỉ xem, không gửi tin nhắn/i)).toBeInTheDocument();
        expect(screen.queryByLabelText('Nhắn tin cho học sinh')).not.toBeInTheDocument();

        fireEvent.change(screen.getByLabelText('Chọn trường'), {
            target: { value: 'sch_2' },
        });
        await waitFor(() => {
            expect(calledUrls).toContain('GET /api/school/cases?school_id=sch_2');
            expect(screen.getByText('KB-SCH2-02')).toBeInTheDocument();
            expect(screen.queryByText('KB-SCH1-01')).not.toBeInTheDocument();
        });

        fireEvent.click(screen.getByRole('button', { name: 'Thống kê' }));
        await waitFor(() => {
            expect(
                calledUrls.some((item) => item.startsWith('GET /api/school/mood-summary?school_id=sch_2')),
            ).toBe(true);
            expect(
                calledUrls.some((item) => item.startsWith('GET /api/school/heatmap?school_id=sch_2')),
            ).toBe(true);
        });

        fireEvent.click(screen.getByRole('button', { name: /Trường học/ }));
        expect(screen.queryByLabelText('Chọn trường')).not.toBeInTheDocument();

        fireEvent.click(await screen.findByRole('button', { name: 'Thêm trường mới' }));
        const createSchoolPanel = await screen.findByRole('region', { name: 'Thêm trường mới' });
        fireEvent.change(within(createSchoolPanel).getByLabelText('Tên trường học'), {
            target: { value: 'THPT Chu Văn An' },
        });
        fireEvent.click(within(createSchoolPanel).getByRole('button', { name: 'Thêm trường' }));
        await waitFor(() => {
            expect(screen.getByText(/Đã thêm THPT Chu Văn An/)).toBeInTheDocument();
        });

        fireEvent.click(screen.getByRole('button', { name: 'Tài khoản' }));
        fireEvent.click(await screen.findByRole('button', { name: 'Tạo tài khoản mới' }));
        const roleSelect = (await screen.findByLabelText('Loại tài khoản')) as HTMLSelectElement;
        expect(Array.from(roleSelect.options).map((opt) => opt.value)).toEqual([
            'school_staff',
            'counselor',
            'student',
        ]);
        const createPanel = screen.getByRole('region', { name: 'Tạo tài khoản mới' });
        const schoolSelectInUsers = within(createPanel).getByLabelText('Trường học') as HTMLSelectElement;
        expect(Array.from(schoolSelectInUsers.options).map((opt) => opt.value)).toContain('sch_3');

        fireEvent.change(within(createPanel).getByLabelText('Tên đăng nhập'), {
            target: { value: 'doan.sch1' },
        });
        fireEvent.change(within(createPanel).getByLabelText('Họ và tên'), {
            target: { value: 'Cô Hà' },
        });
        fireEvent.change(within(createPanel).getByLabelText('Mật khẩu'), {
            target: { value: 'matkhau123' },
        });
        fireEvent.click(within(createPanel).getByRole('button', { name: 'Tạo tài khoản' }));

        await waitFor(() => {
            expect(screen.getByText(/Đã tạo tài khoản doan\.sch1/)).toBeInTheDocument();
        });
        expect(screen.getByText('doan.sch1')).toBeInTheDocument();
    });

    it('preserves session notice on startup 401 and 403 account disabled failures', async () => {
        apiClient.setToken('expired_tok');
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse({ error: 'unauthorized' }, 401);
            }
            return jsonResponse({}, 404);
        });

        render(<App />);
        expect(await screen.findByRole('alert')).toHaveTextContent(
            'Phiên hết hạn. Đăng nhập lại.',
        );
        expect(apiClient.getToken()).toBeNull();
        cleanup();
        vi.restoreAllMocks();

        apiClient.setToken('disabled_tok');
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse({ error: 'account disabled' }, 403);
            }
            return jsonResponse({}, 404);
        });

        render(<App />);
        expect(await screen.findByRole('alert')).toHaveTextContent('Tài khoản đã bị khóa.');
        expect(apiClient.getToken()).toBeNull();
    });

    it('never opens counselor SSE for school_staff', async () => {
        apiClient.setToken('stf_tok');
        const calledUrls: string[] = [];

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            calledUrls.push(url);
            if (url === '/api/me') {
                return jsonResponse(schoolStaffUser);
            }
            if (url === '/api/school/cases') {
                return jsonResponse([{ ...caseSch1, escalated_to_school: true }]);
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        expect(await screen.findByText('KB-SCH1-01')).toBeInTheDocument();
        expect(within(screen.getByRole('banner')).getByText('THPT Nguyễn Du')).toBeInTheDocument();
        expect(calledUrls.some((url) => url.includes('/api/counselor/events'))).toBe(false);
        expect(calledUrls.some((url) => url.includes('/api/counselor/schools'))).toBe(false);
        expect(screen.queryByText('Trực tuyến')).not.toBeInTheDocument();
    });

    it('keeps one counselor SSE connection across school switches and coalesces pending queue refreshes', async () => {
        apiClient.setToken('cou_tok');
        let sseConnectionCount = 0;
        let sseController: ReturnType<typeof createAbortableSSEStream> | null = null;
        const caseFetchUrls: string[] = [];
        const liveRefresh = deferred<Response>();
        let liveRefreshSignal: AbortSignal | null | undefined;
        let school2Fetches = 0;

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse(counselorUser);
            }
            if (url === '/api/counselor/schools') {
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/counselor/events') {
                sseConnectionCount += 1;
                sseController = createAbortableSSEStream(init?.signal);
                return new Response(sseController.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (url.startsWith('/api/counselor/cases')) {
                caseFetchUrls.push(url);
                if (url === '/api/counselor/cases?school_id=sch_1') {
                    return jsonResponse([caseSch1]);
                }
                if (url === '/api/counselor/cases?school_id=sch_2') {
                    school2Fetches += 1;
                    if (school2Fetches === 2) {
                        liveRefreshSignal = init?.signal;
                        return liveRefresh.promise;
                    }
                    return jsonResponse([caseSch2]);
                }
                return jsonResponse([caseSch1, caseSch2]);
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        expect(await screen.findByText('Trực tuyến')).toBeInTheDocument();
        expect(await screen.findByText('KB-SCH1-01')).toBeInTheDocument();
        expect(sseConnectionCount).toBe(1);

        const schoolSelect = screen.getByLabelText('Chọn trường');
        fireEvent.change(schoolSelect, { target: { value: 'sch_1' } });
        await waitFor(() => {
            expect(caseFetchUrls).toContain('/api/counselor/cases?school_id=sch_1');
        });

        fireEvent.change(schoolSelect, { target: { value: 'sch_2' } });
        await waitFor(() => {
            expect(caseFetchUrls).toContain('/api/counselor/cases?school_id=sch_2');
        });
        expect(screen.queryByText('KB-SCH1-01')).not.toBeInTheDocument();
        expect(screen.getByText('KB-SCH2-02')).toBeInTheDocument();

        expect(sseConnectionCount).toBe(1);

        const messageEvent =
            'event: case_message\ndata: {"type":"case_message","case_id":"cas_1","case_code":"KB-SCH1-01","school_id":"sch_1","lane":"orange","sender_role":"student","created_at":"2026-12-03T09:10:00Z"}\n\n';
        sseController!.pushText(messageEvent);

        await waitFor(() => expect(school2Fetches).toBe(2));
        await act(async () => sseController!.pushText(messageEvent.repeat(19)));
        expect(school2Fetches).toBe(2);
        expect(liveRefreshSignal?.aborted).toBe(false);

        await act(async () => liveRefresh.resolve(jsonResponse([caseSch2])));
        await waitFor(() => expect(school2Fetches).toBe(3));

        expect(sseConnectionCount).toBe(1);

        const alertBanner = screen
            .getAllByRole('status')
            .find((el) => el.textContent?.includes('Tin nhắn mới'))!;
        expect(alertBanner).toHaveClass('alert-info');
        expect(alertBanner).not.toHaveClass('live-red-banner');
    });

    it('aborts and ignores stale responses/errors during rapid school switches', async () => {
        apiClient.setToken('cou_tok');
        const sch1Deferred = deferred<Response>();
        let sch1Signal: AbortSignal | undefined;

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse(counselorUser);
            }
            if (url === '/api/counselor/schools') {
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/counselor/events') {
                const sse = createAbortableSSEStream(init?.signal);
                return new Response(sse.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (url === '/api/counselor/cases') {
                return jsonResponse([caseSch1, caseSch2]);
            }
            if (url === '/api/counselor/cases?school_id=sch_1') {
                sch1Signal = init?.signal ?? undefined;
                return sch1Deferred.promise;
            }
            if (url === '/api/counselor/cases?school_id=sch_2') {
                return jsonResponse([caseSch2]);
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        expect(await screen.findByText('KB-SCH1-01')).toBeInTheDocument();

        const schoolSelect = screen.getByLabelText('Chọn trường');
        fireEvent.change(schoolSelect, { target: { value: 'sch_1' } });
        fireEvent.change(schoolSelect, { target: { value: 'sch_2' } });

        await waitFor(() => {
            expect(screen.getByText('KB-SCH2-02')).toBeInTheDocument();
            expect(screen.queryByText('KB-SCH1-01')).not.toBeInTheDocument();
        });

        expect(sch1Signal?.aborted).toBe(true);

        sch1Deferred.resolve(jsonResponse([caseSch1]));
        await new Promise((resolve) => setTimeout(resolve, 15));

        expect(screen.getByText('KB-SCH2-02')).toBeInTheDocument();
        expect(screen.queryByText('KB-SCH1-01')).not.toBeInTheDocument();
        expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    });

    it('persists restorative checklist ticks across Analytics tab switches and clears them on logout', async () => {
        apiClient.setToken('cou_tok');
        const detail1: CaseDetail = {
            case: caseSch1,
            messages: [],
            attachments: [],
        };

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse(counselorUser);
            }
            if (url === '/api/counselor/schools') {
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/counselor/events') {
                const sse = createAbortableSSEStream(init?.signal);
                return new Response(sse.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (url === '/api/counselor/cases') {
                return jsonResponse([caseSch1]);
            }
            if (url === '/api/counselor/cases/cas_1') {
                return jsonResponse(detail1);
            }
            if (url.startsWith('/api/school/mood-summary')) {
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    min_students: 10,
                    sufficient_sample: false,
                    daily: [],
                });
            }
            if (url === '/api/auth/logout') {
                return jsonResponse({ status: 'logged_out' });
            }
            if (url === '/api/auth/login') {
                return jsonResponse({ user: counselorUser, token: 'cou_tok_2' });
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        const queueList = await screen.findByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByText('KB-SCH1-01'));

        const stepCheckbox = await screen.findByLabelText(/Gặp bạn bị hại/);
        fireEvent.click(stepCheckbox);
        expect(screen.getByText('1/4 bước')).toBeInTheDocument();
        expect(window.sessionStorage.getItem('keben:restorative:cou_1')).toContain('meet_harmed');
        expect(window.localStorage.getItem('keben:restorative:cou_1')).toBeNull();

        fireEvent.click(screen.getByRole('button', { name: 'Thống kê' }));
        expect(
            await screen.findByRole('heading', { name: 'Thống kê' }),
        ).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: /Vụ việc/ }));
        expect(await screen.findByText('1/4 bước')).toBeInTheDocument();
        expect(screen.getByLabelText(/Gặp bạn bị hại/)).toBeChecked();

        fireEvent.click(screen.getByRole('button', { name: 'Đăng xuất' }));
        expect(await screen.findByRole('button', { name: 'Đăng nhập' })).toBeInTheDocument();
        expect(window.sessionStorage.getItem('keben:restorative:cou_1')).toBeNull();

        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'tvv.linh' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'secret123' } });
        fireEvent.click(screen.getByRole('button', { name: 'Đăng nhập' }));

        const queueAfterLogin = await screen.findByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueAfterLogin).getByText('KB-SCH1-01'));
        expect(await screen.findByText('0/4 bước')).toBeInTheDocument();
        expect(screen.getByLabelText(/Gặp bạn bị hại/)).not.toBeChecked();
    });

    it('resyncs queue and open case detail on SSE reconnect and supports offline banner manual refresh', async () => {
        apiClient.setToken('cou_tok');
        let sseAttempt = 0;
        let caseListFetches = 0;
        let detailFetches = 0;
        let firstSSE: ReturnType<typeof createAbortableSSEStream> | null = null;
        let secondSSE: ReturnType<typeof createAbortableSSEStream> | null = null;

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse(counselorUser);
            }
            if (url === '/api/counselor/schools') {
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/counselor/events') {
                sseAttempt += 1;
                const sse = createAbortableSSEStream(init?.signal);
                if (sseAttempt === 1) {
                    firstSSE = sse;
                } else {
                    secondSSE = sse;
                }
                return new Response(sse.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (url === '/api/counselor/cases') {
                caseListFetches += 1;
                if (caseListFetches >= 2) {
                    return jsonResponse([caseSch1, caseSch2]);
                }
                return jsonResponse([caseSch1]);
            }
            if (url === '/api/counselor/cases/cas_1') {
                detailFetches += 1;
                return jsonResponse({
                    case: caseSch1,
                    messages:
                        detailFetches >= 2
                            ? [
                                    {
                                        id: 'msg_missed',
                                        case_id: 'cas_1',
                                        sender_role: 'student',
                                        body: 'Tin nhắn mới khi mất SSE',
                                        created_at: '2026-12-03T09:12:00Z',
                                    },
                                ]
                            : [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        expect(await screen.findByText('Trực tuyến')).toBeInTheDocument();
        const queueList = await screen.findByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByText('KB-SCH1-01'));
        expect(await screen.findByText('Chưa có tin nhắn.')).toBeInTheDocument();
        expect(caseListFetches).toBe(1);
        expect(detailFetches).toBe(1);

        act(() => {
            firstSSE?.close();
        });
        expect(
            await screen.findByText('Đang kết nối lại thông báo tự động…'),
        ).toBeInTheDocument();

        act(() => {
            window.dispatchEvent(new Event('online'));
        });

        await waitFor(() => {
            expect(sseAttempt).toBe(2);
            expect(secondSSE).not.toBeNull();
            expect(screen.getByText('Trực tuyến')).toBeInTheDocument();
        });

        expect(await screen.findByText('KB-SCH2-02')).toBeInTheDocument();
        expect(await screen.findByText('Tin nhắn mới khi mất SSE')).toBeInTheDocument();
        expect(caseListFetches).toBeGreaterThanOrEqual(2);
        expect(detailFetches).toBeGreaterThanOrEqual(2);

        act(() => {
            window.dispatchEvent(new Event('offline'));
        });
        expect(
            await screen.findByText('Mất mạng. Dữ liệu có thể cũ.'),
        ).toBeInTheDocument();

        const refreshButtons = screen.getAllByRole('button', { name: 'Làm mới' });
        const countBeforeManual = caseListFetches;
        fireEvent.click(refreshButtons[0]);
        await waitFor(() => {
            expect(caseListFetches).toBeGreaterThan(countBeforeManual);
        });

        act(() => {
            window.dispatchEvent(new Event('online'));
        });
        await waitFor(() => {
            expect(
                screen.queryByText('Mất mạng. Dữ liệu có thể cũ.'),
            ).not.toBeInTheDocument();
        });
    });

    it('keeps counselor logged in on SSE 403 forbidden alert, whereas SSE 401 logs out', async () => {
        apiClient.setToken('cou_403_tok');

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse(counselorUser);
            }
            if (url === '/api/counselor/schools') {
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/counselor/cases') {
                return jsonResponse([caseSch1]);
            }
            if (url === '/api/counselor/events') {
                return jsonResponse({ error: 'forbidden' }, 403);
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        expect(await screen.findByRole('alert')).toHaveTextContent(
            'Chưa có quyền nhận thông báo tự động',
        );
        expect(screen.getByText('Tắt cập nhật trực tiếp')).toBeInTheDocument();
        expect(screen.getByText('KB-SCH1-01')).toBeInTheDocument();
        expect(apiClient.getToken()).toBe('cou_403_tok');

        cleanup();
        vi.restoreAllMocks();

        apiClient.setToken('cou_401_tok');
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse(counselorUser);
            }
            if (url === '/api/counselor/schools') {
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/counselor/cases') {
                return jsonResponse([caseSch1]);
            }
            if (url === '/api/counselor/events') {
                return jsonResponse({ error: 'unauthorized' }, 401);
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        expect(await screen.findByRole('alert')).toHaveTextContent(
            'Phiên hết hạn. Đăng nhập lại.',
        );
        expect(apiClient.getToken()).toBeNull();
    });

    it('syncs topbar school display on Analytics tab without mutating Cases filter and opens escalated banner target school', async () => {
        apiClient.setToken('cou_tok');
        let sseController: ReturnType<typeof createAbortableSSEStream> | null = null;

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse(counselorUser);
            }
            if (url === '/api/counselor/schools') {
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/counselor/events') {
                sseController = createAbortableSSEStream(init?.signal);
                return new Response(sseController.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (url === '/api/counselor/cases') {
                return jsonResponse([caseSch1, caseSch2]);
            }
            if (url === '/api/counselor/cases?school_id=sch_1') {
                return jsonResponse([caseSch1]);
            }
            if (url === '/api/counselor/cases?school_id=sch_2') {
                return jsonResponse([caseSch2]);
            }
            if (url === '/api/counselor/cases/cas_2') {
                return jsonResponse({
                    case: caseSch2,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url.startsWith('/api/school/mood-summary')) {
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    min_students: 10,
                    sufficient_sample: false,
                    daily: [],
                });
            }
            return jsonResponse({}, 404);
        });

        render(<App />);
        expect(await screen.findByText('Trực tuyến')).toBeInTheDocument();

        const topbarSelect = screen.getByLabelText('Chọn trường') as HTMLSelectElement;
        expect(topbarSelect.value).toBe('');

        fireEvent.click(screen.getByRole('button', { name: 'Thống kê' }));
        await waitFor(() => {
            expect(topbarSelect.value).toBe('sch_1');
        });

        fireEvent.click(screen.getByRole('button', { name: /Vụ việc/ }));
        await waitFor(() => {
            expect(topbarSelect.value).toBe('');
            expect(screen.getByText('KB-SCH1-01')).toBeInTheDocument();
            expect(screen.getByText('KB-SCH2-02')).toBeInTheDocument();
        });

        fireEvent.change(topbarSelect, { target: { value: 'sch_1' } });
        await waitFor(() => {
            expect(screen.queryByText('KB-SCH2-02')).not.toBeInTheDocument();
        });

        act(() => {
            sseController?.pushText(
                'event: red_case_escalated\ndata: {"type":"red_case_escalated","case_id":"cas_2","case_code":"KB-SCH2-02","school_id":"sch_2","lane":"red","created_at":"2026-12-03T09:30:00Z"}\n\n',
            );
        });

        const openBtn = await screen.findByRole('button', { name: 'Xem ngay' });
        fireEvent.click(openBtn);

        await waitFor(() => {
            expect(topbarSelect.value).toBe('sch_2');
            expect(screen.getByRole('heading', { name: 'KB-SCH2-02' })).toBeInTheDocument();
        });

        fireEvent.click(screen.getByRole('button', { name: 'Thống kê' }));
        expect(screen.queryByLabelText('Chọn trường xem thống kê')).not.toBeInTheDocument();
    });

    it('preserves active red emergency alerts across routine events, refreshes open case on batched SSE, and clears state on case_deleted', async () => {
        apiClient.setToken('cou_tok');
        let sseController: ReturnType<typeof createAbortableSSEStream> | null = null;
        let detailFetches = 0;

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse(counselorUser);
            }
            if (url === '/api/counselor/schools') {
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/counselor/events') {
                sseController = createAbortableSSEStream(init?.signal);
                return new Response(sseController.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (url === '/api/counselor/cases') {
                return jsonResponse([caseSch1, caseSch2]);
            }
            if (url === '/api/counselor/cases/cas_1') {
                detailFetches += 1;
                return jsonResponse({
                    case: caseSch1,
                    messages:
                        detailFetches >= 2
                            ? [
                                {
                                    id: 'msg_batch',
                                    case_id: 'cas_1',
                                    sender_role: 'student',
                                    body: 'Tin nhắn trong khung gộp',
                                    created_at: '2026-12-03T09:15:00Z',
                                },
                            ]
                            : [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            return jsonResponse({}, 404);
        });

        render(<App />);
        expect(await screen.findByText('Trực tuyến')).toBeInTheDocument();

        const queueList = await screen.findByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByText('KB-SCH1-01'));
        const stepCheckbox = await screen.findByLabelText(/Gặp bạn bị hại/);
        fireEvent.click(stepCheckbox);
        expect(screen.getByText('1/4 bước')).toBeInTheDocument();

        act(() => {
            sseController?.pushText(
                'event: red_case_created\ndata: {"type":"red_case_created","case_id":"cas_2","case_code":"KB-SCH2-02","school_id":"sch_2","lane":"red","created_at":"2026-12-03T09:14:00Z"}\n\n' +
                    'event: case_message\ndata: {"type":"case_message","case_id":"cas_1","case_code":"KB-SCH1-01","school_id":"sch_1","lane":"orange","sender_role":"student","created_at":"2026-12-03T09:15:00Z"}\n\n' +
                    'event: case_updated\ndata: {"type":"case_updated","case_id":"cas_2","case_code":"KB-SCH2-02","school_id":"sch_2","lane":"red","created_at":"2026-12-03T09:16:00Z"}\n\n',
            );
        });

        expect(await screen.findByText('Tin nhắn trong khung gộp')).toBeInTheDocument();
        expect(screen.getByText('Vụ việc khẩn mới')).toBeInTheDocument();
        expect(screen.queryByText('Vụ việc vừa cập nhật')).not.toBeInTheDocument();

        act(() => {
            sseController?.pushText(
                'event: case_deleted\ndata: {"type":"case_deleted","case_id":"cas_1","case_code":"KB-SCH1-01","school_id":"sch_1","lane":"orange","created_at":"2026-12-03T09:20:00Z"}\n\n',
            );
        });

        await waitFor(() => {
            expect(screen.queryByRole('heading', { name: 'KB-SCH1-01' })).not.toBeInTheDocument();
        });
    });

    it('surfaces admin schools load errors with retry and aborts in-flight school fetches on logout', async () => {
        apiClient.setToken('adm_tok');
        const adminUser: UserProfile = {
            id: 'adm_err',
            username: 'admin.err',
            name: 'Quản trị',
            role: 'admin',
            prefs: {},
            status: 'active',
        };
        let schoolsAttempt = 0;

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse(adminUser);
            }
            if (url === '/api/admin/schools') {
                schoolsAttempt += 1;
                if (schoolsAttempt === 1) {
                    return jsonResponse({ error: 'internal error' }, 500);
                }
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/school/cases' || url === '/api/admin/invites' || url === '/api/admin/users') {
                return jsonResponse([]);
            }
            if (url === '/api/auth/logout' && init?.method === 'POST') {
                return jsonResponse({ status: 'logged_out' });
            }
            return jsonResponse({}, 404);
        });

        render(<App />);
        await screen.findByRole('button', { name: /Trường học/ });
        fireEvent.click(screen.getByRole('button', { name: /Trường học/ }));

        const errorAlert = await screen.findByRole('alert');
        expect(errorAlert).toHaveTextContent('Lỗi máy chủ. Thử lại sau.');
        fireEvent.click(within(errorAlert).getByRole('button', { name: 'Thử lại' }));

        expect(await screen.findByText('THPT Nguyễn Du')).toBeInTheDocument();
    });

    it('skips network fetches on route error paths, shows account-disabled SSE notice, clears stale school state on error, and refreshes active tab from banner', async () => {
        window.history.pushState(null, '', '/khong-ton-tai');
        apiClient.setToken('route_err_tok');
        const routeFetch = vi.spyOn(globalThis, 'fetch').mockResolvedValue(jsonResponse({}));

        try {
            const errView = render(<App />);
            expect(await screen.findByText('404')).toBeInTheDocument();
            expect(routeFetch).not.toHaveBeenCalled();
            errView.unmount();
        } finally {
            window.history.pushState(null, '', '/');
        }
        vi.restoreAllMocks();

        apiClient.setToken('disabled_sse_tok');
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') return jsonResponse(counselorUser);
            if (url === '/api/counselor/schools') return jsonResponse(schoolsFixture);
            if (url === '/api/counselor/cases') return jsonResponse([caseSch1]);
            if (url === '/api/counselor/events') {
                return jsonResponse({ error: 'account disabled' }, 403);
            }
            return jsonResponse({}, 404);
        });
        const disabledView = render(<App />);
        expect(await screen.findByRole('alert')).toHaveTextContent('Tài khoản đã bị khóa.');
        expect(apiClient.getToken()).toBeNull();
        disabledView.unmount();
        vi.restoreAllMocks();

        apiClient.setToken('cou_tab_tok');
        let moodFetches = 0;
        let caseFetches = 0;
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') return jsonResponse(counselorUser);
            if (url === '/api/counselor/schools') return jsonResponse(schoolsFixture);
            if (url === '/api/counselor/events') {
                const sse = createAbortableSSEStream(init?.signal);
                return new Response(sse.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (url === '/api/counselor/cases') {
                caseFetches += 1;
                return jsonResponse([caseSch1]);
            }
            if (url === '/api/counselor/cases?school_id=sch_2') {
                caseFetches += 1;
                return jsonResponse({ error: 'internal error' }, 500);
            }
            if (url === '/api/counselor/cases?school_id=sch_1') {
                caseFetches += 1;
                return jsonResponse([caseSch1]);
            }
            if (url.startsWith('/api/school/mood-summary')) {
                moodFetches += 1;
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    min_students: 10,
                    sufficient_sample: false,
                    daily: [],
                });
            }
            return jsonResponse({}, 404);
        });

        render(<App />);
        expect(await screen.findByText('KB-SCH1-01')).toBeInTheDocument();

        const schoolSelect = screen.getByLabelText('Chọn trường');
        fireEvent.change(schoolSelect, { target: { value: 'sch_2' } });
        expect(await screen.findByRole('alert')).toHaveTextContent('Lỗi máy chủ. Thử lại sau.');
        expect(screen.queryByText('KB-SCH1-01')).not.toBeInTheDocument();

        fireEvent.change(schoolSelect, { target: { value: 'sch_1' } });
        expect(await screen.findByText('KB-SCH1-01')).toBeInTheDocument();
        expect(screen.queryByRole('alert')).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Thống kê' }));
        await waitFor(() => expect(moodFetches).toBe(1));

        act(() => {
            window.dispatchEvent(new Event('offline'));
        });
        const banner = await screen.findByText('Mất mạng. Dữ liệu có thể cũ.');
        const caseFetchesBeforeBanner = caseFetches;
        const moodFetchesBeforeBanner = moodFetches;
        fireEvent.click(within(banner.closest('.live-alert-banner') as HTMLElement).getByRole('button', { name: 'Làm mới' }));

        await waitFor(() => expect(moodFetches).toBe(moodFetchesBeforeBanner + 1));
        expect(caseFetches).toBe(caseFetchesBeforeBanner);
    });

    it('handles counselor SSE resync events by refreshing queue and active detail without rendering an empty live alert', async () => {
        apiClient.setToken('cou_resync_tok');
        let sseController: ReturnType<typeof createAbortableSSEStream> | null = null;
        let caseListFetches = 0;
        let detailFetches = 0;

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse(counselorUser);
            }
            if (url === '/api/counselor/schools') {
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/counselor/events') {
                sseController = createAbortableSSEStream(init?.signal);
                return new Response(sseController.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (url === '/api/counselor/cases') {
                caseListFetches += 1;
                if (caseListFetches >= 2) {
                    return jsonResponse([caseSch1, caseSch2]);
                }
                return jsonResponse([caseSch1]);
            }
            if (url === '/api/counselor/cases/cas_1') {
                detailFetches += 1;
                return jsonResponse({
                    case: caseSch1,
                    messages:
                        detailFetches >= 2
                            ? [
                                {
                                    id: 'msg_resync',
                                    case_id: 'cas_1',
                                    sender_role: 'student',
                                    body: 'Tin nhắn sau sự kiện resync',
                                    created_at: '2026-12-09T07:01:00Z',
                                },
                            ]
                            : [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url.startsWith('/api/school/mood-summary')) {
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    min_students: 10,
                    sufficient_sample: false,
                    daily: [],
                });
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        expect(await screen.findByText('Trực tuyến')).toBeInTheDocument();
        const queueList = await screen.findByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByText('KB-SCH1-01'));
        expect(await screen.findByText('Chưa có tin nhắn.')).toBeInTheDocument();
        expect(caseListFetches).toBe(1);
        expect(detailFetches).toBe(1);

        act(() => {
            sseController?.pushText(
                'id: boot1-7\nevent: resync\ndata: {"type":"resync","created_at":"2026-12-09T07:00:00Z"}\n\n',
            );
        });

        expect(await screen.findByText('KB-SCH2-02')).toBeInTheDocument();
        expect(await screen.findByText('Tin nhắn sau sự kiện resync')).toBeInTheDocument();
        expect(caseListFetches).toBe(2);
        expect(detailFetches).toBe(2);
        expect(document.querySelector('.live-alert-banner')).not.toBeInTheDocument();
        expect(document.querySelector('.live-red-banner')).not.toBeInTheDocument();
        expect(screen.queryByText('Cập nhật mới')).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Thống kê' }));
        expect(await screen.findByRole('heading', { name: 'Thống kê' })).toBeInTheDocument();

        const caseListFetchesBeforeOffTabResync = caseListFetches;
        act(() => {
            sseController?.pushText(
                'id: boot1-8\nevent: resync\ndata: {"type":"resync","created_at":"2026-12-09T07:02:00Z"}\n\n',
            );
        });
        await new Promise((resolve) => setTimeout(resolve, 300));
        expect(caseListFetches).toBe(caseListFetchesBeforeOffTabResync);
        expect(document.querySelector('.live-alert-banner')).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: /Vụ việc/ }));
        await waitFor(() => {
            expect(caseListFetches).toBe(caseListFetchesBeforeOffTabResync + 1);
        });
        expect(document.querySelector('.live-alert-banner')).not.toBeInTheDocument();
    });

    it('isolates staff popstate history across users, ignores logged-out popstate, and blocks admin tab bypass for counselors', async () => {
        const adminUser: UserProfile = {
            id: 'adm_hist',
            username: 'admin.hist',
            name: 'Quản trị',
            role: 'admin',
            prefs: {},
            status: 'active',
        };
        apiClient.setToken('adm_hist_tok');

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') return jsonResponse(adminUser);
            if (url === '/api/admin/schools') return jsonResponse(schoolsFixture);
            if (url === '/api/admin/users') return jsonResponse([]);
            if (url === '/api/school/cases') return jsonResponse([caseSch1]);
            if (url === '/api/auth/logout') return jsonResponse({ status: 'logged_out' });
            if (url === '/api/auth/login') {
                return jsonResponse({ user: counselorUser, token: 'cou_hist_tok' });
            }
            if (url === '/api/counselor/schools') return jsonResponse(schoolsFixture);
            if (url === '/api/counselor/cases') return jsonResponse([caseSch1]);
            if (url === '/api/counselor/events') {
                const sse = createAbortableSSEStream(init?.signal);
                return new Response(sse.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            return jsonResponse({}, 404);
        });

        try {
            render(<App />);

            const usersTab = await screen.findByRole('button', { name: 'Tài khoản' });
            fireEvent.click(usersTab);
            expect(await screen.findByRole('heading', { name: 'Tài khoản' })).toBeInTheDocument();
            expect(window.history.state).toEqual({
                userId: 'adm_hist',
                staffTab: 'users',
                staffCaseId: null,
            });

            fireEvent.click(screen.getByRole('button', { name: 'Đăng xuất' }));
            expect(await screen.findByRole('button', { name: 'Đăng nhập' })).toBeInTheDocument();
            expect(window.history.state).toBeNull();

            act(() => {
                window.dispatchEvent(
                    new PopStateEvent('popstate', {
                        state: {
                            userId: 'adm_hist',
                            staffTab: 'users',
                            staffCaseId: 'cas_1',
                        },
                    }),
                );
            });

            fireEvent.change(screen.getByLabelText('Tên đăng nhập'), {
                target: { value: 'tvv.linh' },
            });
            fireEvent.change(screen.getByLabelText('Mật khẩu'), {
                target: { value: 'secret123' },
            });
            fireEvent.click(screen.getByRole('button', { name: 'Đăng nhập' }));

            expect(await screen.findByRole('list', { name: 'Danh sách vụ việc' })).toBeInTheDocument();
            expect(screen.getByText('KB-SCH1-01')).toBeInTheDocument();

            act(() => {
                window.dispatchEvent(
                    new PopStateEvent('popstate', {
                        state: {
                            userId: 'adm_hist',
                            staffTab: 'users',
                            staffCaseId: 'cas_1',
                        },
                    }),
                );
            });
            expect(screen.getByRole('list', { name: 'Danh sách vụ việc' })).toBeInTheDocument();

            act(() => {
                window.dispatchEvent(
                    new PopStateEvent('popstate', {
                        state: {
                            userId: 'cou_1',
                            staffTab: 'users',
                            staffCaseId: null,
                        },
                    }),
                );
            });
            expect(screen.getByRole('list', { name: 'Danh sách vụ việc' })).toBeInTheDocument();
            expect(screen.queryByRole('heading', { name: 'Tài khoản' })).not.toBeInTheDocument();
            expect(screen.queryByRole('region', { name: 'Tạo tài khoản mới' })).not.toBeInTheDocument();
        } finally {
            window.history.replaceState(null, '', '/');
        }
    });

    it('keeps staff SSE and schools stable on sound mute toggle and ignores stale preference responses after logout', async () => {
        apiClient.setToken('cou_mute_tok');
        let sseConnections = 0;
        let schoolFetches = 0;
        let prefCalls = 0;
        const secondPrefDeferred = deferred<Response>();

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/me') {
                return jsonResponse(counselorUser);
            }
            if (url === '/api/counselor/schools') {
                schoolFetches += 1;
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/counselor/cases') {
                return jsonResponse([caseSch1]);
            }
            if (url === '/api/counselor/events') {
                sseConnections += 1;
                const sse = createAbortableSSEStream(init?.signal);
                return new Response(sse.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (url === '/api/me/preferences' && method === 'PATCH') {
                prefCalls += 1;
                const body = JSON.parse(String(init?.body ?? '{}')) as { notification_sound_off?: boolean };
                if (prefCalls === 1) {
                    return jsonResponse({
                        ...counselorUser,
                        prefs: { ...counselorUser.prefs, notification_sound_off: body.notification_sound_off },
                    });
                }
                return secondPrefDeferred.promise;
            }
            if (url === '/api/auth/logout') {
                return jsonResponse({ status: 'logged_out' });
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        expect(await screen.findByText('Trực tuyến')).toBeInTheDocument();
        expect(sseConnections).toBe(1);
        expect(schoolFetches).toBe(1);

        fireEvent.click(screen.getByRole('button', { name: 'Tắt âm thanh thông báo' }));
        expect(await screen.findByRole('button', { name: 'Bật âm thanh thông báo' })).toBeInTheDocument();
        await new Promise((resolve) => setTimeout(resolve, 30));
        expect(sseConnections).toBe(1);
        expect(schoolFetches).toBe(1);

        fireEvent.click(screen.getByRole('button', { name: 'Bật âm thanh thông báo' }));
        await waitFor(() => expect(prefCalls).toBe(2));

        fireEvent.click(screen.getByRole('button', { name: 'Đăng xuất' }));
        expect(await screen.findByRole('button', { name: 'Đăng nhập' })).toBeInTheDocument();

        await act(async () => {
            secondPrefDeferred.resolve(
                jsonResponse({
                    ...counselorUser,
                    prefs: { ...counselorUser.prefs, notification_sound_off: false },
                }),
            );
            await Promise.resolve();
        });

        expect(screen.getByRole('button', { name: 'Đăng nhập' })).toBeInTheDocument();
        expect(apiClient.getToken()).toBeNull();
    });

    it('routes staff desktop notification clicks through alert handling and ignores stale clicks after logout', async () => {
        apiClient.setToken('cou_desktop_tok');
        let sseController: ReturnType<typeof createAbortableSSEStream> | null = null;
        const desktopClicks: Array<() => void> = [];
        vi.spyOn(webPush, 'showDesktopNotification').mockImplementation((_title, options) => {
            if (options?.onClick) {
                desktopClicks.push(options.onClick);
            }
            return true;
        });

        const originalVisibility = Object.getOwnPropertyDescriptor(document, 'visibilityState');
        Object.defineProperty(document, 'visibilityState', {
            configurable: true,
            get: () => 'hidden',
        });

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') return jsonResponse(counselorUser);
            if (url === '/api/counselor/schools') return jsonResponse(schoolsFixture);
            if (url === '/api/counselor/cases') return jsonResponse([caseSch1, caseSch2]);
            if (url === '/api/counselor/cases?school_id=sch_1') return jsonResponse([caseSch1]);
            if (url === '/api/counselor/cases?school_id=sch_2') return jsonResponse([caseSch2]);
            if (url === '/api/counselor/cases/cas_2') {
                return jsonResponse({
                    case: caseSch2,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/events') {
                sseController = createAbortableSSEStream(init?.signal);
                return new Response(sseController.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (url === '/api/auth/logout') return jsonResponse({ status: 'logged_out' });
            return jsonResponse({}, 404);
        });

        try {
            render(<App />);
            expect(await screen.findByText('Trực tuyến')).toBeInTheDocument();

            const schoolSelect = screen.getByLabelText('Chọn trường') as HTMLSelectElement;
            fireEvent.change(schoolSelect, { target: { value: 'sch_1' } });
            await waitFor(() => expect(schoolSelect.value).toBe('sch_1'));

            act(() => {
                sseController?.pushText(
                    'id: boot-msg-1\nevent: case_message\ndata: {"type":"case_message","case_id":"cas_2","case_code":"KB-SCH2-02","school_id":"sch_2","lane":"yellow","sender_role":"student","created_at":"2026-12-09T07:10:00Z"}\n\n',
                );
            });

            await waitFor(() => expect(desktopClicks.length).toBe(1));

            act(() => {
                desktopClicks[0]();
            });

            await waitFor(() => expect(schoolSelect.value).toBe('sch_2'));
            expect(await screen.findByRole('heading', { name: 'KB-SCH2-02' })).toBeInTheDocument();
            expect(screen.queryByLabelText('Có tin nhắn mới')).not.toBeInTheDocument();

            fireEvent.click(screen.getByRole('button', { name: 'Đăng xuất' }));
            expect(await screen.findByRole('button', { name: 'Đăng nhập' })).toBeInTheDocument();

            act(() => {
                desktopClicks[0]();
            });
            expect(screen.getByRole('button', { name: 'Đăng nhập' })).toBeInTheDocument();
        } finally {
            if (originalVisibility) {
                Object.defineProperty(document, 'visibilityState', originalVisibility);
            } else {
                Reflect.deleteProperty(document, 'visibilityState');
            }
        }
    });

    it('sweeps restorative and sound-muted localStorage on HttpErrorPage logout and skips WebPush sync for admin', async () => {
        const storageBacking = new Map<string, string>([
            ['keben:restorative:cou_old', '{"cas_1":{"step1":true}}'],
            ['keben:sound-muted:cou_old', '1'],
            ['keben:theme', 'dark'],
        ]);
        vi.stubGlobal('localStorage', {
            get length() {
                return storageBacking.size;
            },
            key: (index: number) => Array.from(storageBacking.keys())[index] ?? null,
            getItem: (key: string) => storageBacking.get(key) ?? null,
            setItem: (key: string, value: string) => {
                storageBacking.set(key, value);
            },
            removeItem: (key: string) => {
                storageBacking.delete(key);
            },
        });
        window.sessionStorage.setItem('keben:restorative:cou_sess', '{"cas_2":{"step2":true}}');
        window.sessionStorage.setItem('keben:sound-muted:cou_sess', '1');
        const syncPushSpy = vi.spyOn(webPush, 'syncExistingWebPushSubscription').mockResolvedValue(false);
        const unsubscribeWebPushSpy = vi.spyOn(webPush, 'unsubscribeWebPush').mockResolvedValue(undefined);
        const unsubscribeLocalSpy = vi.spyOn(webPush, 'unsubscribeLocalWebPush').mockResolvedValue(undefined);

        const logoutAuthHeaders: string[] = [];
        apiClient.setToken('err_logout_tok');
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse({ error: 'service unavailable' }, 503);
            }
            if (url === '/api/auth/logout' && init?.method === 'POST') {
                const headers = new Headers(init.headers);
                logoutAuthHeaders.push(headers.get('Authorization') ?? '');
                return jsonResponse({ status: 'ok' });
            }
            return jsonResponse({});
        });

        const errorView = render(<App />);
        const logoutBtn = await screen.findByRole('button', { name: 'Đăng xuất' });
        fireEvent.click(logoutBtn);

        expect(await screen.findByRole('button', { name: 'Đăng nhập' })).toBeInTheDocument();
        await waitFor(() => {
            expect(unsubscribeWebPushSpy).toHaveBeenCalledTimes(1);
            expect(logoutAuthHeaders).toEqual(['Bearer err_logout_tok']);
        });
        expect(storageBacking.has('keben:restorative:cou_old')).toBe(false);
        expect(window.sessionStorage.getItem('keben:restorative:cou_sess')).toBeNull();
        expect(storageBacking.has('keben:sound-muted:cou_old')).toBe(false);
        expect(window.sessionStorage.getItem('keben:sound-muted:cou_sess')).toBeNull();
        expect(storageBacking.get('keben:theme')).toBe('dark');
        expect(unsubscribeLocalSpy).toHaveBeenCalledTimes(1);
        errorView.unmount();

        apiClient.setToken('adm_push_tok');
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse({
                    id: 'adm_push',
                    username: 'admin.push',
                    role: 'admin',
                    prefs: {},
                    status: 'active',
                } satisfies UserProfile);
            }
            return jsonResponse([]);
        });

        render(<App />);
        await screen.findByRole('button', { name: /Trường học/ });
        expect(syncPushSpy).not.toHaveBeenCalled();
    });

    it('gates school_staff polling on SSE connection and ignores out-of-order sound mute responses', async () => {
        apiClient.setToken('stf_sse_gate_tok');
        const firstPref = deferred<Response>();
        const secondPref = deferred<Response>();
        let prefCalls = 0;
        let schoolCaseFetches = 0;

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/me') return jsonResponse(schoolStaffUser);
            if (url === '/api/school/cases') {
                schoolCaseFetches += 1;
                return jsonResponse([{ ...caseSch1, escalated_to_school: true }]);
            }
            if (url === '/api/school/events') {
                const sse = createAbortableSSEStream(init?.signal);
                return new Response(sse.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (url === '/api/me/preferences' && method === 'PATCH') {
                prefCalls += 1;
                return prefCalls === 1 ? firstPref.promise : secondPref.promise;
            }
            return jsonResponse({}, 404);
        });

        render(<App />);
        expect(await screen.findByText('KB-SCH1-01')).toBeInTheDocument();
        await waitFor(() => expect(schoolCaseFetches).toBe(1));

        fireEvent.click(screen.getByRole('button', { name: 'Tắt âm thanh thông báo' }));
        fireEvent.click(screen.getByRole('button', { name: 'Bật âm thanh thông báo' }));
        await waitFor(() => expect(prefCalls).toBe(2));

        await act(async () => {
            secondPref.resolve(
                jsonResponse({
                    ...schoolStaffUser,
                    prefs: { notification_sound_off: false },
                }),
            );
            await Promise.resolve();
        });
        await act(async () => {
            firstPref.resolve(
                jsonResponse({
                    ...schoolStaffUser,
                    prefs: { notification_sound_off: true },
                }),
            );
            await Promise.resolve();
        });

        expect(screen.getByRole('button', { name: 'Tắt âm thanh thông báo' })).toBeInTheDocument();

        vi.useFakeTimers();
        try {
            await act(async () => {
                await vi.advanceTimersByTimeAsync(60_000);
            });
            expect(schoolCaseFetches).toBe(1);
        } finally {
            vi.useRealTimers();
        }
    });

    it('reacts to runtime reduced-motion toggles and releases WebGL2 resources and context on AsciiBackdrop unmount', async () => {
        const { AsciiBackdrop } = await import('./shared/components/AsciiBackdrop');
        const reducedMotionMedia = Object.assign(new EventTarget(), { matches: false });
        vi.stubGlobal('matchMedia', () => reducedMotionMedia);
        vi.stubGlobal('WebGL2RenderingContext', function FakeWebGL2() {});

        const loseContextSpy = vi.fn();
        const deleteProgramSpy = vi.fn();
        const deleteTextureSpy = vi.fn();
        const deleteFramebufferSpy = vi.fn();
        const deleteVaoSpy = vi.fn();

        const fakeGl = {
            VERTEX_SHADER: 1,
            FRAGMENT_SHADER: 2,
            LINK_STATUS: 3,
            ACTIVE_UNIFORMS: 4,
            COLOR_ATTACHMENT0: 5,
            COLOR_ATTACHMENT1: 6,
            LINEAR: 7,
            NEAREST: 8,
            TEXTURE_2D: 9,
            TEXTURE_2D_ARRAY: 10,
            TEXTURE_MIN_FILTER: 11,
            TEXTURE_MAG_FILTER: 12,
            TEXTURE_WRAP_S: 13,
            TEXTURE_WRAP_T: 14,
            CLAMP_TO_EDGE: 15,
            FRAMEBUFFER: 16,
            RGBA8: 17,
            RGBA: 18,
            UNSIGNED_BYTE: 19,
            TEXTURE0: 20,
            TEXTURE1: 21,
            TEXTURE2: 22,
            TEXTURE3: 23,
            TEXTURE4: 24,
            UNPACK_ALIGNMENT: 25,
            UNPACK_PREMULTIPLY_ALPHA_WEBGL: 26,
            R8: 27,
            RED: 28,
            LINEAR_MIPMAP_LINEAR: 29,
            BLEND: 30,
            TRIANGLES: 31,
            getExtension: (name: string) =>
                name === 'WEBGL_lose_context' ? { loseContext: loseContextSpy } : null,
            createShader: () => ({}),
            shaderSource: () => {},
            compileShader: () => {},
            createProgram: () => ({}),
            attachShader: () => {},
            linkProgram: () => {},
            deleteShader: () => {},
            deleteProgram: deleteProgramSpy,
            getProgramParameter: (_program: unknown, param: number) => (param === 3 ? true : 0),
            getActiveUniform: () => null,
            getUniformLocation: () => null,
            createVertexArray: () => ({}),
            deleteVertexArray: deleteVaoSpy,
            createFramebuffer: () => ({}),
            deleteFramebuffer: deleteFramebufferSpy,
            createTexture: () => ({}),
            deleteTexture: deleteTextureSpy,
            bindTexture: () => {},
            texParameteri: () => {},
            bindFramebuffer: () => {},
            texImage2D: () => {},
            texImage3D: () => {},
            framebufferTexture2D: () => {},
            drawBuffers: () => {},
            activeTexture: () => {},
            pixelStorei: () => {},
            generateMipmap: () => {},
            bindVertexArray: () => {},
            disable: () => {},
            viewport: () => {},
            useProgram: () => {},
            uniform1f: () => {},
            uniform1i: () => {},
            uniform2f: () => {},
            uniform2i: () => {},
            uniform3fv: () => {},
            uniform4fv: () => {},
            drawArrays: () => {},
            isContextLost: () => false,
        };

        vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation((contextId: string) => {
            if (contextId === 'webgl2') {
                return fakeGl as unknown as WebGL2RenderingContext;
            }
            return null;
        });

        vi.spyOn(document, 'hasFocus').mockReturnValue(true);
        let rafSeq = 0;
        const cancelRafSpy = vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => {});
        const requestRafSpy = vi.spyOn(window, 'requestAnimationFrame').mockImplementation(() => {
            rafSeq += 1;
            return rafSeq;
        });

        const view = render(<AsciiBackdrop speed={0.5} />);
        expect(requestRafSpy).toHaveBeenCalled();

        const rafCountBeforeReduce = requestRafSpy.mock.calls.length;
        act(() => {
            reducedMotionMedia.matches = true;
            reducedMotionMedia.dispatchEvent(new Event('change'));
        });
        expect(cancelRafSpy).toHaveBeenCalled();
        expect(requestRafSpy.mock.calls.length).toBe(rafCountBeforeReduce);

        act(() => {
            reducedMotionMedia.matches = false;
            reducedMotionMedia.dispatchEvent(new Event('change'));
        });
        expect(requestRafSpy.mock.calls.length).toBeGreaterThan(rafCountBeforeReduce);

        view.unmount();
        await Promise.resolve();
        expect(deleteProgramSpy).toHaveBeenCalledTimes(3);
        expect(deleteFramebufferSpy).toHaveBeenCalledTimes(2);
        expect(deleteVaoSpy).toHaveBeenCalledTimes(1);
        expect(deleteTextureSpy).toHaveBeenCalled();
        expect(loseContextSpy).toHaveBeenCalledTimes(1);
    });

    it('migrates legacy localStorage restorative data into sessionStorage on restore and unsubscribes local push on 401 expiry', async () => {
        const legacyBacking = new Map<string, string>([
            ['keben:restorative:cou_1', '{"cas_1":{"meet_harmed":true}}'],
        ]);
        vi.stubGlobal('localStorage', {
            get length() {
                return legacyBacking.size;
            },
            key: (index: number) => Array.from(legacyBacking.keys())[index] ?? null,
            getItem: (key: string) => legacyBacking.get(key) ?? null,
            setItem: (key: string, value: string) => {
                legacyBacking.set(key, value);
            },
            removeItem: (key: string) => {
                legacyBacking.delete(key);
            },
        });
        const unsubscribeLocalSpy = vi.spyOn(webPush, 'unsubscribeLocalWebPush').mockResolvedValue(undefined);

        apiClient.setToken('cou_migrate_tok');
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') {
                return jsonResponse(counselorUser);
            }
            if (url === '/api/counselor/schools') {
                return jsonResponse(schoolsFixture);
            }
            if (url === '/api/counselor/cases') {
                return jsonResponse([caseSch1]);
            }
            if (url === '/api/counselor/cases/cas_1') {
                return jsonResponse({ case: caseSch1, messages: [], attachments: [] } satisfies CaseDetail);
            }
            if (url === '/api/counselor/events') {
                const sse = createAbortableSSEStream(init?.signal);
                return new Response(sse.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            return jsonResponse({}, 404);
        });

        render(<App />);

        const queueList = await screen.findByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByText('KB-SCH1-01'));
        expect(await screen.findByText('1/4 bước')).toBeInTheDocument();
        expect(legacyBacking.has('keben:restorative:cou_1')).toBe(false);
        expect(window.sessionStorage.getItem('keben:restorative:cou_1')).toContain('meet_harmed');

        act(() => {
            apiClient.expireSession('cou_migrate_tok');
        });
        expect(await screen.findByRole('button', { name: 'Đăng nhập' })).toBeInTheDocument();
        expect(window.sessionStorage.getItem('keben:restorative:cou_1')).toBeNull();
        expect(unsubscribeLocalSpy).toHaveBeenCalledTimes(1);
    });

    it('keeps restoringSession active until async startViewTransition commits user or error without flashing LoginView', async () => {
        const pendingCallbacks: Array<() => void> = [];
        const originalStartViewTransition = (
            document as Document & { startViewTransition?: unknown }
        ).startViewTransition;
        Object.defineProperty(document, 'startViewTransition', {
            configurable: true,
            value: vi.fn((callback: () => void) => {
                pendingCallbacks.push(callback);
                const finished = new Promise<void>((resolve) => {
                    window.setTimeout(resolve, 0);
                });
                return { ready: Promise.resolve(), finished, skipTransition: vi.fn() };
            }),
        });

        try {
            apiClient.setToken('tok_async_vt');
            vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
                const url = typeof input === 'string' ? input : input.toString();
                if (url === '/api/me') {
                    return jsonResponse(schoolStaffUser);
                }
                return jsonResponse([]);
            });

            const first = render(<App />);
            await waitFor(() => {
                expect(pendingCallbacks).toHaveLength(1);
            });
            await Promise.resolve();
            expect(screen.getByRole('status')).toHaveTextContent('Đang tải…');
            expect(document.querySelector('.intro-backdrop')).not.toBeInTheDocument();
            expect(screen.queryByLabelText('Tên đăng nhập')).not.toBeInTheDocument();

            act(() => {
                pendingCallbacks.shift()?.();
            });
            expect(await screen.findByText('Thầy Nam')).toBeInTheDocument();
            first.unmount();

            apiClient.setToken('tok_async_vt_503');
            vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
                const url = typeof input === 'string' ? input : input.toString();
                if (url === '/api/me') {
                    return jsonResponse({ error: 'unavailable' }, 503);
                }
                return jsonResponse([]);
            });

            render(<App />);
            await waitFor(() => {
                expect(pendingCallbacks).toHaveLength(1);
            });
            await Promise.resolve();
            expect(screen.getByRole('status')).toHaveTextContent('Đang tải…');
            expect(document.querySelector('.intro-backdrop')).not.toBeInTheDocument();

            act(() => {
                pendingCallbacks.shift()?.();
            });
            expect(await screen.findByText('503')).toBeInTheDocument();
        } finally {
            if (originalStartViewTransition === undefined) {
                Reflect.deleteProperty(document, 'startViewTransition');
            } else {
                Object.defineProperty(document, 'startViewTransition', {
                    configurable: true,
                    value: originalStartViewTransition,
                });
            }
        }
    });

    it('skips AsciiBackdrop under reduced motion, avoids sound fetches on login click, and cleans up partial ViewTransition mocks', async () => {
        const audioCtor = vi.fn();
        vi.stubGlobal('Audio', audioCtor);
        vi.stubGlobal('matchMedia', (query: string) => ({
            media: query,
            matches: query === '(prefers-reduced-motion: reduce)',
            addEventListener: vi.fn(),
            removeEventListener: vi.fn(),
        }));

        render(<App />);
        expect(await screen.findByLabelText('Tên đăng nhập')).toBeInTheDocument();
        expect(document.querySelector('.intro-backdrop')).toBeInTheDocument();
        expect(document.querySelector('.ascii-backdrop-container')).not.toBeInTheDocument();

        window.dispatchEvent(new Event('pointerdown'));
        expect(audioCtor).not.toHaveBeenCalled();

        vi.stubGlobal('matchMedia', (query: string) => ({
            media: query,
            matches: query === '(prefers-reduced-motion: no-preference)',
            addEventListener: vi.fn(),
            removeEventListener: vi.fn(),
        }));
        const skipTransition = vi.fn();
        const originalStartViewTransition = (
            document as Document & { startViewTransition?: unknown }
        ).startViewTransition;
        Object.defineProperty(document, 'startViewTransition', {
            configurable: true,
            value: vi.fn((callback: () => void) => {
                callback();
                return { skipTransition };
            }),
        });
        try {
            const update = vi.fn();
            expect(runViewTransition('route', update)).toBe(true);
            expect(update).toHaveBeenCalledTimes(1);
            expect(document.documentElement.dataset.transition).toBeUndefined();
            window.dispatchEvent(new Event('pointerdown'));
            expect(skipTransition).not.toHaveBeenCalled();
        } finally {
            if (originalStartViewTransition === undefined) {
                Reflect.deleteProperty(document, 'startViewTransition');
            } else {
                Object.defineProperty(document, 'startViewTransition', {
                    configurable: true,
                    value: originalStartViewTransition,
                });
            }
        }
    });

    it('skips detail refetch on unchanged school_staff poll and preserves CaseWorkbenchView state across cases -> analytics -> cases switches', async () => {
        apiClient.setToken('stf_persist_tok');
        let queueFetches = 0;
        let detailFetches = 0;
        let moodFetches = 0;
        let currentCaseUpdatedAt = caseSch1.updated_at;

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/me') return jsonResponse(schoolStaffUser);
            if (url === '/api/school/cases') {
                queueFetches += 1;
                return jsonResponse([
                    { ...caseSch1, escalated_to_school: true, updated_at: currentCaseUpdatedAt },
                ]);
            }
            if (url === `/api/school/cases/${caseSch1.id}`) {
                detailFetches += 1;
                return jsonResponse({
                    case: { ...caseSch1, escalated_to_school: true, updated_at: currentCaseUpdatedAt },
                    messages: [],
                    attachments: [],
                });
            }
            if (url.startsWith('/api/school/mood-summary')) {
                moodFetches += 1;
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    sufficient_sample: false,
                    min_students: 10,
                    unique_students: 2,
                    daily: [],
                });
            }
            if (url.startsWith('/api/school/heatmap')) {
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    sufficient_sample: false,
                    min_students: 3,
                    total_cases: 0,
                    by_location: [],
                    by_time_bucket: [],
                    by_category: [],
                });
            }
            if (url === '/api/school/events') {
                return new Response(JSON.stringify({ error: 'forbidden' }), {
                    status: 403,
                    headers: { 'Content-Type': 'application/json' },
                });
            }
            return jsonResponse({}, 404);
        });

        render(<App />);
        const caseRow = await screen.findByText('KB-SCH1-01');
        fireEvent.click(caseRow);
        await waitFor(() => expect(detailFetches).toBe(1));

        const searchInput = screen.getByLabelText('Tìm kiếm vụ việc') as HTMLInputElement;
        fireEvent.change(searchInput, { target: { value: 'KB-SCH1' } });
        expect(searchInput.value).toBe('KB-SCH1');

        fireEvent.click(screen.getByRole('button', { name: 'Thống kê' }));
        await waitFor(() => expect(moodFetches).toBe(1));

        fireEvent.click(screen.getByRole('button', { name: /Vụ việc/ }));
        expect((screen.getByLabelText('Tìm kiếm vụ việc') as HTMLInputElement).value).toBe('KB-SCH1');
        expect(detailFetches).toBe(1);

        fireEvent.click(screen.getByRole('button', { name: 'Thống kê' }));
        expect(moodFetches).toBe(1);

        vi.useFakeTimers();
        try {
            fireEvent.click(screen.getByRole('button', { name: /Vụ việc/ }));
            const baselineQueueFetches = queueFetches;
            await act(async () => {
                await vi.advanceTimersByTimeAsync(31_000);
            });
            expect(queueFetches).toBeGreaterThan(baselineQueueFetches);
            expect(detailFetches).toBe(1);

            currentCaseUpdatedAt = '2026-12-03T12:00:00Z';
            await act(async () => {
                await vi.advanceTimersByTimeAsync(31_000);
            });
            expect(detailFetches).toBe(2);
        } finally {
            vi.useRealTimers();
        }
    });

    it('auto-logs out inactive staff portal sessions on shared computers and resets timer on activity', async () => {
        apiClient.setToken('staff_idle_tok');
        let logoutCalled = 0;

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/me') {
                return jsonResponse({
                    id: 'usr_staff_idle',
                    username: 'staff_idle',
                    name: 'Cán bộ Trường',
                    role: 'school_staff',
                    school_id: 'sch_1',
                    school_name: 'THCS Nguyễn Du',
                    prefs: {},
                    status: 'active',
                });
            }
            if (url === '/api/school/cases') {
                return jsonResponse([]);
            }
            if (url === '/api/school/events') {
                return new Response(JSON.stringify({ error: 'forbidden' }), {
                    status: 403,
                    headers: { 'Content-Type': 'application/json' },
                });
            }
            if (url === '/api/auth/logout' && method === 'POST') {
                logoutCalled += 1;
                return jsonResponse({ status: 'ok' });
            }
            return jsonResponse({}, 404);
        });

        render(<App />);
        await screen.findByText('Cán bộ Trường');

        let nowMs = Date.now();
        vi.spyOn(Date, 'now').mockImplementation(() => nowMs);

        nowMs += 10 * 60_000;
        act(() => {
            window.dispatchEvent(new Event('pointerdown'));
        });
        nowMs += 6 * 60_000;
        act(() => {
            window.dispatchEvent(new Event('focus'));
        });
        expect(logoutCalled).toBe(0);

        nowMs += 15 * 60_000 + 500;
        act(() => {
            window.dispatchEvent(new Event('focus'));
        });

        await waitFor(() => {
            expect(logoutCalled).toBe(1);
        });
        expect(
            await screen.findByText(
                'Phiên làm việc đã tự động đăng xuất do không hoạt động để bảo vệ dữ liệu học sinh.',
            ),
        ).toBeInTheDocument();
    });

    it('counts wheel/scroll/input activity, prevents 15s early auto-logout, shows pre-logout warning banner, and invalidates cached AnalyticsView on case updates', async () => {
        apiClient.setToken('staff_w6_11_tok');
        let logoutCalled = 0;
        let analyticsFetches = 0;
        let caseStatus = 'new';

        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/me') {
                return jsonResponse({
                    id: 'usr_staff_w6_11',
                    username: 'staff_w6_11',
                    name: 'Cán bộ Kiểm Thử',
                    role: 'school_staff',
                    school_id: 'sch_1',
                    school_name: 'THCS Nguyễn Du',
                    prefs: {},
                    status: 'active',
                });
            }
            if (url === '/api/school/cases') {
                return jsonResponse([
                    {
                        id: 'cas_w6_11',
                        case_code: 'KB-W611',
                        school_id: 'sch_1',
                        reporter_anon_code: 'HS-11',
                        is_witness: false,
                        category: 'cyberbullying',
                        imminent_danger: false,
                        repeated: false,
                        sleep_or_school_fear: false,
                        lane: 'yellow',
                        status: caseStatus,
                        escalated_to_school: false,
                        flagged_unreliable: false,
                        created_at: '2026-12-09T08:00:00Z',
                        updated_at: '2026-12-09T08:05:00Z',
                    },
                ]);
            }
            if (url === '/api/school/cases/cas_w6_11') {
                return jsonResponse({
                    case: {
                        id: 'cas_w6_11',
                        case_code: 'KB-W611',
                        school_id: 'sch_1',
                        reporter_anon_code: 'HS-11',
                        is_witness: false,
                        category: 'cyberbullying',
                        imminent_danger: false,
                        repeated: false,
                        sleep_or_school_fear: false,
                        lane: 'yellow',
                        status: caseStatus,
                        escalated_to_school: false,
                        flagged_unreliable: false,
                        created_at: '2026-12-09T08:00:00Z',
                        updated_at: '2026-12-09T08:05:00Z',
                    },
                    messages: [],
                    attachments: [],
                });
            }
            if (url.startsWith('/api/school/mood-summary')) {
                analyticsFetches += 1;
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 14,
                    min_students: 10,
                    sufficient_sample: false,
                    daily: [],
                });
            }
            if (url.startsWith('/api/school/heatmap')) {
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    min_reporters: 3,
                    sufficient_sample: false,
                    distinct_reporters: 1,
                    total_cases: 1,
                    by_location: [],
                    by_time_bucket: [],
                    by_category: [],
                });
            }
            if (url === '/api/school/events') {
                return new Response(JSON.stringify({ error: 'forbidden' }), {
                    status: 403,
                    headers: { 'Content-Type': 'application/json' },
                });
            }
            if (url === '/api/auth/logout' && method === 'POST') {
                logoutCalled += 1;
                return jsonResponse({ status: 'ok' });
            }
            return jsonResponse({}, 404);
        });

        let emitSchoolSse: ((event: CaseSSEEvent) => void) | null = null;
        vi.spyOn(sse, 'connectSchoolCaseEvents').mockImplementation((_token, onEvent, onStatus) => {
            emitSchoolSse = onEvent;
            onStatus('connected');
            return () => {};
        });

        render(<App />);
        await screen.findByText('Cán bộ Kiểm Thử');

        fireEvent.click(screen.getByRole('button', { name: 'Thống kê' }));
        await waitFor(() => expect(analyticsFetches).toBe(1));

        fireEvent.click(screen.getByRole('button', { name: /Vụ việc/ }));
        caseStatus = 'closed';
        act(() => {
            emitSchoolSse?.({
                type: 'case_updated',
                case_id: 'cas_w6_11',
                case_code: 'KB-W611',
                school_id: 'sch_1',
                lane: 'yellow',
                created_at: '2026-12-09T09:00:00Z',
            });
        });

        fireEvent.click(screen.getByRole('button', { name: 'Thống kê' }));
        await waitFor(() => expect(analyticsFetches).toBe(2));

        vi.useFakeTimers();
        try {
            act(() => {
                vi.advanceTimersByTime(16_000);
                window.dispatchEvent(new Event('input'));
            });
            act(() => {
                vi.advanceTimersByTime(14_000);
                window.dispatchEvent(new Event('wheel'));
            });
            act(() => {
                vi.advanceTimersByTime(15 * 60_000 - 14_000);
            });
            expect(logoutCalled).toBe(0);
            expect(
                screen.getByText(/Sắp tự đăng xuất sau dưới 1 phút/),
            ).toBeInTheDocument();

            act(() => {
                window.dispatchEvent(new Event('scroll'));
            });
            expect(
                screen.queryByText(/Sắp tự đăng xuất sau dưới 1 phút/),
            ).not.toBeInTheDocument();

            act(() => {
                vi.advanceTimersByTime(14 * 60_000);
            });
            expect(
                screen.getByText(/Sắp tự đăng xuất sau dưới 1 phút/),
            ).toBeInTheDocument();

            fireEvent.click(screen.getByRole('button', { name: 'Tiếp tục làm việc' }));
            expect(
                screen.queryByText(/Sắp tự đăng xuất sau dưới 1 phút/),
            ).not.toBeInTheDocument();
            expect(logoutCalled).toBe(0);
        } finally {
            vi.useRealTimers();
        }
    });
});
