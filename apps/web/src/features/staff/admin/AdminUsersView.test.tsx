import '@testing-library/jest-dom/vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiClient, type TokenStorage } from '../../../shared/api/client';
import type { AdminManagedUser, School, UserProfile } from '../../../shared/types/api';
import { AdminUsersView, generateSecurePassword } from './AdminUsersView';

class MemoryTokenStorage implements TokenStorage {
    private values = new Map<string, string>();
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

function jsonResponse(payload: unknown, status = 200): Response {
    return new Response(JSON.stringify(payload), {
        status,
        headers: { 'Content-Type': 'application/json' },
    });
}

afterEach(() => {
    vi.useRealTimers();
    cleanup();
    vi.restoreAllMocks();
});

const globalAdmin: UserProfile = {
    id: 'adm_1',
    username: 'admin.web',
    name: 'Quản trị',
    role: 'admin',
    prefs: {},
    status: 'active',
};

const sampleSchools: School[] = [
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

describe('AdminUsersView', () => {
    it('only exposes school_staff, counselor, and student roles and provisions accounts cleanly', async () => {
        const storage = new MemoryTokenStorage();
        const initialUsers: AdminManagedUser[] = [
            {
                id: 'usr_existing',
                username: 'thay.nam',
                name: 'Thầy Nam',
                role: 'school_staff',
                school_id: 'sch_1',
                status: 'active',
                created_at: '2026-12-03T07:00:00Z',
            },
        ];
        const storedUsers: AdminManagedUser[] = [...initialUsers];
        const submittedBodies: Array<Record<string, unknown>> = [];
        const getUrls: string[] = [];

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url.startsWith('/api/admin/users') && method === 'GET') {
                getUrls.push(url);
                const parsedUrl = new URL(url, 'http://localhost');
                const roleParam = parsedUrl.searchParams.get('role');
                const filtered = roleParam
                    ? storedUsers.filter((entry) => entry.role === roleParam)
                    : storedUsers;
                return jsonResponse(filtered);
            }
            if (url === '/api/admin/users' && method === 'POST') {
                const parsed = JSON.parse(String(init?.body)) as Record<string, unknown>;
                submittedBodies.push(parsed);
                const created: AdminManagedUser = {
                    id: `usr_${submittedBodies.length}`,
                    username: String(parsed.username),
                    name: typeof parsed.name === 'string' ? parsed.name : undefined,
                    role: parsed.role as AdminManagedUser['role'],
                    school_id: typeof parsed.school_id === 'string' ? parsed.school_id : undefined,
                    school_ids: Array.isArray(parsed.school_ids)
                        ? (parsed.school_ids as string[])
                        : undefined,
                    status: 'active',
                    created_at: '2026-12-04T08:00:00Z',
                };
                storedUsers.unshift(created);
                return jsonResponse(created, 201);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(<AdminUsersView user={globalAdmin} schools={sampleSchools} client={client} />);

        expect(await screen.findByText('thay.nam')).toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'Tạo tài khoản mới' })).not.toBeInTheDocument();

        const openCreateButton = screen.getByRole('button', { name: 'Tạo tài khoản mới' });
        fireEvent.click(openCreateButton);

        const roleSelect = screen.getByLabelText('Loại tài khoản') as HTMLSelectElement;
        expect(roleSelect).toHaveFocus();
        expect(Array.from(roleSelect.options).map((option) => option.value)).toEqual([
            'school_staff',
            'counselor',
            'student',
        ]);

        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'A' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: '123456' } });
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));
        expect(await screen.findByRole('alert')).toHaveTextContent('3–32 ký tự');
        expect(submittedBodies).toHaveLength(0);

        fireEvent.change(roleSelect, { target: { value: 'counselor' } });
        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'tvv.an' } });
        fireEvent.change(screen.getByLabelText('Họ và tên'), { target: { value: 'Cô An' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'secret123' } });
        fireEvent.click(screen.getByLabelText('THPT Nguyễn Du (THPT)'));
        fireEvent.click(screen.getByLabelText('THCS Lê Quý Đôn (THCS)'));
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));

        await waitFor(() => {
            expect(screen.getByText(/Đã tạo tài khoản tvv\.an/)).toBeInTheDocument();
        });
        expect(submittedBodies[0]).toEqual({
            username: 'tvv.an',
            name: 'Cô An',
            password: 'secret123',
            role: 'counselor',
            school_ids: ['sch_1', 'sch_2'],
        });
        expect((screen.getByLabelText('Mật khẩu') as HTMLInputElement).value).toBe('');

        fireEvent.change(roleSelect, { target: { value: 'student' } });
        fireEvent.change(screen.getByLabelText('Trường học'), { target: { value: 'sch_2' } });
        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'hs.binh' } });
        fireEvent.change(screen.getByLabelText('Họ và tên'), { target: { value: 'Bình' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'secret123' } });
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));

        await waitFor(() => {
            expect(screen.getByText(/Đã tạo tài khoản hs\.binh/)).toBeInTheDocument();
        });
        expect(submittedBodies[1]).toEqual({
            username: 'hs.binh',
            name: 'Bình',
            password: 'secret123',
            role: 'student',
            school_id: 'sch_2',
        });

        fireEvent.keyDown(window, { key: 'Escape' });
        expect(screen.queryByRole('region', { name: 'Tạo tài khoản mới' })).not.toBeInTheDocument();
        expect(openCreateButton).toHaveFocus();
        expect(screen.getByText(/Đã tạo tài khoản hs\.binh/)).toBeInTheDocument();

        fireEvent.change(screen.getByLabelText('Tìm kiếm tài khoản'), { target: { value: 'hs.binh' } });
        expect(screen.getByText('hs.binh')).toBeInTheDocument();
        expect(screen.queryByText('tvv.an')).not.toBeInTheDocument();

        fireEvent.change(screen.getByLabelText('Tìm kiếm tài khoản'), {
            target: { value: 'THPT Nguyễn Du' },
        });
        expect(screen.getByText('thay.nam')).toBeInTheDocument();
        expect(screen.queryByText('hs.binh')).not.toBeInTheDocument();

        fireEvent.change(screen.getByLabelText('Tìm kiếm tài khoản'), { target: { value: '' } });
        const roleFilterGroup = screen.getByRole('group', { name: 'Lọc theo vai trò' });
        const studentChip = within(roleFilterGroup).getByRole('button', { name: 'Học sinh' });
        fireEvent.click(studentChip);
        await waitFor(() => {
            expect(getUrls).toEqual(['/api/admin/users']);
            expect(screen.getByText('hs.binh')).toBeInTheDocument();
            expect(screen.queryByText('thay.nam')).not.toBeInTheDocument();
        });
        fireEvent.click(studentChip);
        await waitFor(() => {
            expect(screen.getByText('thay.nam')).toBeInTheDocument();
        });
    });

    it('locks school-scoped admin to assigned school (even when schools list is empty), validates inputs, and maps 409/403/400 errors', async () => {
        const storage = new MemoryTokenStorage();
        const scopedAdmin: UserProfile = {
            id: 'adm_scoped',
            username: 'admin.sch1',
            name: 'Quản trị trường 1',
            role: 'admin',
            school_id: 'sch_1',
            school_name: 'THPT Nguyễn Du',
            prefs: {},
            status: 'active',
        };

        const submittedBodies: Array<Record<string, unknown>> = [];
        let postMode: '409' | '403' | '400' | 'ok' = '409';

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/admin/users' && method === 'GET') {
                return jsonResponse([]);
            }
            if (url === '/api/admin/users' && method === 'POST') {
                const parsed = JSON.parse(String(init?.body)) as Record<string, unknown>;
                submittedBodies.push(parsed);
                if (postMode === '409') {
                    return jsonResponse({ error: 'username already exists' }, 409);
                }
                if (postMode === '403') {
                    return jsonResponse({ error: 'forbidden: outside your school' }, 403);
                }
                if (postMode === '400') {
                    return jsonResponse({ error: 'name too long' }, 400);
                }
                return jsonResponse(
                    {
                        id: 'usr_scoped_1',
                        username: parsed.username,
                        name: parsed.name,
                        role: parsed.role,
                        school_id: parsed.school_id,
                        school_ids: parsed.school_ids,
                        status: 'active',
                        created_at: '2026-12-04T08:30:00Z',
                    },
                    201,
                );
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('scoped_tok');

        render(<AdminUsersView user={scopedAdmin} schools={[]} client={client} />);

        fireEvent.click(await screen.findByRole('button', { name: 'Tạo tài khoản mới' }));
        const schoolSelect = (await screen.findByLabelText('Trường học')) as HTMLSelectElement;
        expect(schoolSelect).toBeDisabled();
        expect(schoolSelect.value).toBe('sch_1');
        expect(schoolSelect).toHaveTextContent('THPT Nguyễn Du');

        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'gv.lan' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), {
            target: { value: 'a'.repeat(73) },
        });
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));
        expect(await screen.findByRole('alert')).toHaveTextContent('6 đến 72 ký tự');

        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'secret123' } });
        fireEvent.change(screen.getByLabelText('Họ và tên'), {
            target: { value: 'A'.repeat(121) },
        });
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));
        expect(await screen.findByRole('alert')).toHaveTextContent('120 ký tự');

        fireEvent.change(screen.getByLabelText('Họ và tên'), { target: { value: 'Cô Lan' } });
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));
        expect(await screen.findByRole('alert')).toHaveTextContent('Tên đăng nhập đã tồn tại');

        postMode = '403';
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));
        expect(await screen.findByRole('alert')).toHaveTextContent(
            'Chỉ thao tác được trong trường của bạn',
        );

        postMode = '400';
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));
        expect(await screen.findByRole('alert')).toHaveTextContent('tối đa 120 ký tự');

        fireEvent.change(screen.getByLabelText('Loại tài khoản'), { target: { value: 'counselor' } });
        const checkboxGroup = screen.getByRole('group', { name: 'Chọn trường phân công' });
        expect(checkboxGroup).toHaveAttribute('data-scroll-contain');
        const scopedCheckbox = within(checkboxGroup).getByRole('checkbox');
        expect(scopedCheckbox).toBeChecked();
        expect(scopedCheckbox).toBeDisabled();

        postMode = 'ok';
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));
        await waitFor(() => {
            expect(screen.getByText(/Đã tạo tài khoản gv\.lan/)).toBeInTheDocument();
        });
        expect(submittedBodies[submittedBodies.length - 1]).toMatchObject({
            role: 'counselor',
            school_ids: ['sch_1'],
        });
    });

    it('supports disabling/enabling accounts, resetting passwords, and updating counselor schools while protecting admin rows', async () => {
        const storage = new MemoryTokenStorage();
        const initialUsers: AdminManagedUser[] = [
            {
                id: 'usr_admin',
                username: 'admin.root',
                name: 'Quản trị gốc',
                role: 'admin',
                status: 'active',
                created_at: '2026-12-01T00:00:00Z',
            },
            {
                id: 'usr_staff',
                username: 'thay.nam',
                name: 'Thầy Nam',
                role: 'school_staff',
                school_id: 'sch_1',
                status: 'active',
                created_at: '2026-12-03T07:00:00Z',
            },
            {
                id: 'usr_coun',
                username: 'tvv.linh',
                name: 'Cô Linh',
                role: 'counselor',
                school_ids: ['sch_1'],
                status: 'active',
                created_at: '2026-12-03T08:00:00Z',
            },
        ];
        const requests: Array<{ method: string; url: string; body?: unknown }> = [];

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            const body = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined;
            requests.push({ method, url, body });

            if (url === '/api/admin/users' && method === 'GET') {
                return jsonResponse(initialUsers);
            }
            if (url === '/api/admin/users/usr_staff/status' && method === 'PATCH') {
                return jsonResponse({ ...initialUsers[1], status: body.status });
            }
            if (url === '/api/admin/users/usr_staff/reset-password' && method === 'POST') {
                return jsonResponse(initialUsers[1]);
            }
            if (url === '/api/admin/users/usr_coun/schools' && method === 'PUT') {
                return jsonResponse({ ...initialUsers[2], school_ids: body.school_ids });
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(<AdminUsersView user={globalAdmin} schools={sampleSchools} client={client} />);

        const table = await screen.findByRole('table', { name: 'Danh sách tài khoản' });
        const rows = Array.from(table.querySelectorAll('tbody'));
        const adminRow = rows[0];
        const staffRow = rows[1];
        const counselorRow = rows[2];

        expect(within(adminRow).queryByRole('button', { name: 'Khóa' })).not.toBeInTheDocument();
        expect(within(adminRow).queryByRole('button', { name: 'Đổi mật khẩu' })).not.toBeInTheDocument();

        fireEvent.click(within(staffRow).getByRole('button', { name: 'Khóa' }));
        expect(requests.filter((item) => item.method === 'PATCH')).toHaveLength(0);
        fireEvent.click(within(staffRow).getByRole('button', { name: 'Xác nhận khóa' }));
        await waitFor(() => {
            expect(screen.getByText(/Đã khóa thay\.nam/)).toBeInTheDocument();
        });
        expect(within(staffRow).getByText('Đã khóa')).toBeInTheDocument();

        fireEvent.click(within(staffRow).getByRole('button', { name: 'Mở khóa' }));
        await waitFor(() => {
            expect(screen.getByText(/Đã mở khóa thay\.nam/)).toBeInTheDocument();
        });

        fireEvent.click(within(staffRow).getByRole('button', { name: 'Đổi mật khẩu' }));
        fireEvent.change(within(staffRow).getByLabelText('Mật khẩu mới cho thay.nam'), {
            target: { value: '123' },
        });
        fireEvent.click(within(staffRow).getByRole('button', { name: 'Lưu mật khẩu' }));
        expect(await within(staffRow).findByRole('alert')).toHaveTextContent('6 đến 72 ký tự');

        fireEvent.change(within(staffRow).getByLabelText('Mật khẩu mới cho thay.nam'), {
            target: { value: 'rotatedpass123' },
        });
        fireEvent.click(within(staffRow).getByRole('button', { name: 'Lưu mật khẩu' }));
        await waitFor(() => {
            expect(screen.getByText(/Đã đổi mật khẩu thay\.nam/)).toBeInTheDocument();
        });
        const originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
        Object.defineProperty(navigator, 'clipboard', { configurable: true, value: undefined });
        try {
            fireEvent.click(screen.getByRole('button', { name: 'Sao chép thông tin' }));
            expect(
                await screen.findByText(/Trình duyệt không hỗ trợ sao chép tự động/),
            ).toBeInTheDocument();
            expect(screen.queryByRole('button', { name: 'Đã sao chép' })).not.toBeInTheDocument();
        } finally {
            if (originalClipboard) {
                Object.defineProperty(navigator, 'clipboard', originalClipboard);
            } else {
                Reflect.deleteProperty(navigator, 'clipboard');
            }
        }

        fireEvent.click(within(counselorRow).getByRole('button', { name: 'Chọn trường' }));
        fireEvent.click(within(counselorRow).getByLabelText('THCS Lê Quý Đôn (THCS)'));
        fireEvent.click(within(counselorRow).getByRole('button', { name: 'Lưu' }));

        await waitFor(() => {
            expect(screen.getByText(/Đã cập nhật trường cho tvv\.linh/)).toBeInTheDocument();
        });
        expect(within(counselorRow).getByText('THPT Nguyễn Du, THCS Lê Quý Đôn')).toBeInTheDocument();
        expect(requests.map((item) => `${item.method} ${item.url}`)).toEqual([
            'GET /api/admin/users',
            'PATCH /api/admin/users/usr_staff/status',
            'PATCH /api/admin/users/usr_staff/status',
            'POST /api/admin/users/usr_staff/reset-password',
            'PUT /api/admin/users/usr_coun/schools',
        ]);
    });

    it('keeps Khóa label intact while resetting password and shows truncation warning at 200 users', async () => {
        const storage = new MemoryTokenStorage();
        let resolveReset!: (response: Response) => void;
        const resetPromise = new Promise<Response>((resolve) => {
            resolveReset = resolve;
        });
        const manyUsers: AdminManagedUser[] = Array.from({ length: 200 }, (_, index) => ({
            id: `usr_${index}`,
            username: `staff_${index}`,
            name: `Nhân sự ${index}`,
            role: 'school_staff',
            school_id: 'sch_1',
            status: 'active',
            created_at: '2026-12-03T07:00:00Z',
        }));

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/admin/users' && method === 'GET') {
                return jsonResponse(manyUsers);
            }
            if (url === '/api/admin/users/usr_0/reset-password' && method === 'POST') {
                return resetPromise;
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(<AdminUsersView user={globalAdmin} schools={sampleSchools} client={client} />);

        expect(await screen.findByText(/tối đa 200 tài khoản gần nhất/)).toBeInTheDocument();
        const firstRow = screen
            .getByRole('table', { name: 'Danh sách tài khoản' })
            .querySelectorAll('tbody')[0];

        fireEvent.click(within(firstRow).getByRole('button', { name: 'Đổi mật khẩu' }));
        fireEvent.change(within(firstRow).getByLabelText('Mật khẩu mới cho staff_0'), {
            target: { value: 'newsecret123' },
        });
        fireEvent.click(within(firstRow).getByRole('button', { name: 'Lưu mật khẩu' }));

        expect(within(firstRow).getByRole('button', { name: 'Đang lưu…' })).toBeDisabled();
        expect(within(firstRow).getByRole('button', { name: 'Khóa' })).toBeDisabled();
        expect(within(firstRow).queryByRole('button', { name: 'Đang khóa…' })).not.toBeInTheDocument();

        resolveReset(jsonResponse(manyUsers[0]));
        await waitFor(() => {
            expect(screen.getByText(/Đã đổi mật khẩu staff_0/)).toBeInTheDocument();
        });
    });

    it('keeps role-filtered list accurate when creating a different role and refreshes schools unconditionally', async () => {
        const storage = new MemoryTokenStorage();
        const onRefreshSchools = vi.fn();
        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url.startsWith('/api/admin/users') && method === 'GET') {
                return jsonResponse([]);
            }
            if (url === '/api/admin/users' && method === 'POST') {
                return jsonResponse(
                    {
                        id: 'usr_coun_new',
                        username: 'tvv.moi',
                        name: 'Tư vấn mới',
                        role: 'counselor',
                        school_ids: ['sch_1'],
                        status: 'active',
                        created_at: '2026-12-05T08:00:00Z',
                    } satisfies AdminManagedUser,
                    201,
                );
            }
            return jsonResponse({}, 404);
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(
            <AdminUsersView
                user={globalAdmin}
                schools={sampleSchools}
                onRefreshSchools={onRefreshSchools}
                client={client}
            />,
        );

        await screen.findByText('Chưa có tài khoản nào.');
        const roleFilterGroup = screen.getByRole('group', { name: 'Lọc theo vai trò' });
        fireEvent.click(within(roleFilterGroup).getByRole('button', { name: 'Học sinh' }));
        await screen.findByText('Không có tài khoản khớp bộ lọc.');

        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản mới' }));
        fireEvent.change(screen.getByLabelText('Loại tài khoản'), { target: { value: 'counselor' } });
        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'tvv.moi' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'secret123' } });
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));

        expect(await screen.findByText(/Đã tạo tài khoản tvv\.moi/)).toBeInTheDocument();
        expect(screen.getByText('0/0 tài khoản')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Làm mới' }));
        expect(onRefreshSchools).toHaveBeenCalledTimes(1);
    });

    it('rejects multi-byte passwords under 6 characters or over 72 UTF-8 bytes on create', async () => {
        const storage = new MemoryTokenStorage();
        const postBodies: unknown[] = [];
        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/admin/users' && method === 'GET') {
                return jsonResponse([]);
            }
            if (url === '/api/admin/users' && method === 'POST') {
                postBodies.push(init?.body);
                return jsonResponse({}, 201);
            }
            return jsonResponse({}, 404);
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(<AdminUsersView user={globalAdmin} schools={sampleSchools} client={client} />);
        await screen.findByText('Chưa có tài khoản nào.');

        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản mới' }));
        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'hs.unicode' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'ệệệ' } });
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));
        expect(await screen.findByRole('alert')).toHaveTextContent('tối đa 72 byte UTF-8');
        expect(postBodies).toHaveLength(0);

        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'ệ'.repeat(25) } });
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));
        expect(await screen.findByRole('alert')).toHaveTextContent('tối đa 72 byte UTF-8');
        expect(postBodies).toHaveLength(0);
    });

    it('uses rejection sampling to eliminate modulo bias in generateSecurePassword and supports Math.random fallback', () => {
        expect(generateSecurePassword(0)).toBe('');

        let callCount = 0;
        const getRandomValuesSpy = vi
            .spyOn(globalThis.crypto, 'getRandomValues')
            .mockImplementation((array) => {
                const view = array as Uint8Array;
                callCount += 1;
                if (callCount === 1) {
                    view.fill(220);
                    view[0] = 255;
                    view[1] = 221;
                } else {
                    const scriptedBytes = [220, 255, 0, 54, 55, 109, 219, 220, 1, 2, 3, 4, 5, 6, 7];
                    for (let index = 0; index < view.length; index += 1) {
                        view[index] = scriptedBytes[index % scriptedBytes.length];
                    }
                }
                return array;
            });

        const generated = generateSecurePassword(12);
        expect(callCount).toBe(2);
        expect(generated).toBe('A9A99BCDEFGH');
        expect(generated).toHaveLength(12);
        getRandomValuesSpy.mockRestore();

        const cryptoDescriptor = Object.getOwnPropertyDescriptor(globalThis, 'crypto');
        const randomSamples = [220 / 256, 255 / 256, 0 / 256, 54 / 256, 219 / 256, 1 / 256];
        let sampleIndex = 0;
        const randomSpy = vi.spyOn(Math, 'random').mockImplementation(() => {
            const nextValue = randomSamples[sampleIndex % randomSamples.length];
            sampleIndex += 1;
            return nextValue;
        });
        Object.defineProperty(globalThis, 'crypto', {
            configurable: true,
            value: undefined,
        });
        try {
            const fallbackPassword = generateSecurePassword(4);
            expect(fallbackPassword).toBe('A99B');
        } finally {
            randomSpy.mockRestore();
            if (cryptoDescriptor) {
                Object.defineProperty(globalThis, 'crypto', cryptoDescriptor);
            }
        }
    });

    it('filters locked accounts and unassigned counselors via the overview strip and resets unassigned filter on non-counselor role selection', async () => {
        const storage = new MemoryTokenStorage();
        const mixedUsers: AdminManagedUser[] = [
            {
                id: 'usr_coun_unassigned',
                username: 'tvv.moi',
                name: 'Cô Mai',
                role: 'counselor',
                school_ids: [],
                status: 'active',
                created_at: '2026-12-03T07:00:00Z',
            },
            {
                id: 'usr_coun_assigned',
                username: 'tvv.linh',
                name: 'Cô Linh',
                role: 'counselor',
                school_ids: ['sch_1'],
                status: 'active',
                created_at: '2026-12-03T08:00:00Z',
            },
            {
                id: 'usr_locked_staff',
                username: 'thay.khoa',
                name: 'Thầy Khoa',
                role: 'school_staff',
                school_id: 'sch_1',
                status: 'disabled',
                created_at: '2026-12-03T09:00:00Z',
            },
        ];

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url.startsWith('/api/admin/users')) {
                const parsedUrl = new URL(url, 'http://localhost');
                const roleParam = parsedUrl.searchParams.get('role');
                const filtered = roleParam
                    ? mixedUsers.filter((entry) => entry.role === roleParam)
                    : mixedUsers;
                return jsonResponse(filtered);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(<AdminUsersView user={globalAdmin} schools={sampleSchools} client={client} />);

        expect(await screen.findByText('tvv.moi')).toBeInTheDocument();
        const overview = screen.getByRole('region', { name: 'Tổng quan tài khoản' });
        const table = screen.getByRole('table', { name: 'Danh sách tài khoản' });

        fireEvent.click(within(overview).getByRole('button', { name: /TVV chưa gắn trường/ }));
        expect(within(table).getByText('tvv.moi')).toBeInTheDocument();
        expect(within(table).queryByText('tvv.linh')).not.toBeInTheDocument();
        expect(within(table).queryByText('thay.khoa')).not.toBeInTheDocument();

        const roleFilterGroup = screen.getByRole('group', { name: 'Lọc theo vai trò' });
        fireEvent.click(within(roleFilterGroup).getByRole('button', { name: 'Nhà trường' }));
        await waitFor(() => {
            expect(within(table).getByText('thay.khoa')).toBeInTheDocument();
        });

        fireEvent.click(within(roleFilterGroup).getByRole('button', { name: 'Tất cả' }));
        await waitFor(() => {
            expect(within(table).getByText('tvv.linh')).toBeInTheDocument();
        });

        fireEvent.click(within(overview).getByRole('button', { name: /Đã khóa/ }));
        expect(within(table).getByText('thay.khoa')).toBeInTheDocument();
        expect(within(table).queryByText('tvv.linh')).not.toBeInTheDocument();
    });

    it('fetches server filters when truncated at 200 users, hides stale KPIs while pending/error, and ignores stale GETs after row mutations', async () => {
        const storage = new MemoryTokenStorage();
        const manyUsers: AdminManagedUser[] = Array.from({ length: 200 }, (_, index) => ({
            id: `usr_trunc_${index}`,
            username: `staff_${index}`,
            name: `Nhân sự ${index}`,
            role: 'school_staff',
            school_id: 'sch_1',
            status: 'active',
        }));
        const getUrls: string[] = [];
        let resolveStudentFilter: ((value: Response) => void) | null = null;
        let resolveSlowRefresh: ((value: Response) => void) | null = null;
        let refreshCount = 0;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/admin/users' && method === 'GET') {
                getUrls.push(url);
                refreshCount += 1;
                if (refreshCount === 1) {
                    return jsonResponse(manyUsers);
                }
                return new Promise<Response>((resolve) => {
                    resolveSlowRefresh = resolve;
                });
            }
            if (url === '/api/admin/users?role=student' && method === 'GET') {
                getUrls.push(url);
                return new Promise<Response>((resolve) => {
                    resolveStudentFilter = resolve;
                });
            }
            if (url === '/api/admin/users/usr_trunc_0/status' && method === 'PATCH') {
                return jsonResponse({ ...manyUsers[0], status: 'disabled' });
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(<AdminUsersView user={globalAdmin} schools={sampleSchools} client={client} />);

        expect(await screen.findByText('staff_0')).toBeInTheDocument();
        expect(screen.getByRole('region', { name: 'Tổng quan tài khoản' })).toBeInTheDocument();

        const roleFilterGroup = screen.getByRole('group', { name: 'Lọc theo vai trò' });
        fireEvent.click(within(roleFilterGroup).getByRole('button', { name: 'Học sinh' }));

        await waitFor(() => expect(getUrls).toContain('/api/admin/users?role=student'));
        expect(screen.queryByRole('region', { name: 'Tổng quan tài khoản' })).not.toBeInTheDocument();
        expect(screen.queryByText('staff_0')).not.toBeInTheDocument();

        await act(async () => {
            resolveStudentFilter!(jsonResponse({ error: 'server error' }, 500));
            await Promise.resolve();
        });
        expect(await screen.findByRole('alert')).toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'Tổng quan tài khoản' })).not.toBeInTheDocument();

        fireEvent.click(within(roleFilterGroup).getByRole('button', { name: 'Tất cả' }));
        await waitFor(() => expect(resolveSlowRefresh).not.toBeNull());
        await act(async () => {
            resolveSlowRefresh!(jsonResponse(manyUsers));
            await Promise.resolve();
        });
        expect(await screen.findByText('staff_0')).toBeInTheDocument();

        resolveSlowRefresh = null;
        fireEvent.click(screen.getByRole('button', { name: 'Làm mới' }));
        await waitFor(() => expect(resolveSlowRefresh).not.toBeNull());

        const firstGroup = screen
            .getByRole('table', { name: 'Danh sách tài khoản' })
            .querySelectorAll('tbody')[0];
        fireEvent.click(within(firstGroup).getByRole('button', { name: 'Khóa' }));
        fireEvent.click(within(firstGroup).getByRole('button', { name: 'Xác nhận khóa' }));
        await waitFor(() => {
            expect(within(firstGroup).getByText('Đã khóa')).toBeInTheDocument();
        });

        await act(async () => {
            resolveSlowRefresh!(jsonResponse(manyUsers));
            await Promise.resolve();
        });
        expect(within(firstGroup).getByText('Đã khóa')).toBeInTheDocument();
    });

    it('evicts unassigned counselors under schoolFilter, scopes Select All to visible filtered schools, restores focus, and enforces 429 cooldowns', async () => {
        vi.useFakeTimers({ shouldAdvanceTime: true });
        const storage = new MemoryTokenStorage();
        const manySchools: School[] = Array.from({ length: 8 }, (_, index) => ({
            id: `sch_${index + 1}`,
            name: index < 2 ? `THPT Alpha ${index + 1}` : `THCS Beta ${index + 1}`,
            level: index < 2 ? 'thpt' : 'thcs',
            sla_orange_mins: 240,
            sla_yellow_mins: 1440,
            created_at: '2026-12-01T00:00:00Z',
        }));
        const counselor: AdminManagedUser = {
            id: 'usr_cou_scope',
            username: 'tvv.scope',
            name: 'Cô Scope',
            role: 'counselor',
            school_ids: ['sch_1', 'sch_3'],
            status: 'active',
        };
        const submittedSchoolIds: string[][] = [];

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/admin/users' && method === 'GET') {
                return jsonResponse([counselor]);
            }
            if (url === '/api/admin/users/usr_cou_scope/schools' && method === 'PUT') {
                const body = JSON.parse(String(init?.body ?? '{}')) as { school_ids: string[] };
                submittedSchoolIds.push(body.school_ids);
                return jsonResponse({ ...counselor, school_ids: body.school_ids });
            }
            if (url === '/api/admin/users' && method === 'POST') {
                return new Response(JSON.stringify({ error: 'too many requests' }), {
                    status: 429,
                    headers: {
                        'Content-Type': 'application/json',
                        'Retry-After': '10',
                    },
                });
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(<AdminUsersView user={globalAdmin} schools={manySchools} client={client} />);

        expect(await screen.findByText('tvv.scope')).toBeInTheDocument();
        const schoolSelect = screen.getByLabelText('Lọc theo trường');
        fireEvent.change(schoolSelect, { target: { value: 'sch_1' } });
        expect(
            screen.queryByRole('button', { name: /TVV chưa gắn trường/ }),
        ).not.toBeInTheDocument();

        const table = screen.getByRole('table', { name: 'Danh sách tài khoản' });
        const rowGroup = table.querySelectorAll('tbody')[0];
        fireEvent.click(within(rowGroup).getByRole('button', { name: 'Chọn trường' }));

        const pickerSearch = within(rowGroup).getByLabelText('Lọc trường cho tvv.scope');
        fireEvent.change(pickerSearch, { target: { value: 'Alpha' } });
        fireEvent.click(
            within(rowGroup).getByRole('button', { name: 'Chọn 2 trường đang hiện' }),
        );
        expect(within(rowGroup).getByText('3/8 đã chọn')).toBeInTheDocument();

        fireEvent.click(within(rowGroup).getByRole('button', { name: 'Bỏ chọn đang hiện' }));
        expect(within(rowGroup).getByText('1/8 đã chọn')).toBeInTheDocument();

        fireEvent.click(within(rowGroup).getByRole('button', { name: 'Lưu' }));

        await waitFor(() => {
            expect(submittedSchoolIds).toEqual([['sch_3']]);
            expect(screen.queryByText('tvv.scope')).not.toBeInTheDocument();
        });
        expect(screen.getByLabelText('Tìm kiếm tài khoản')).toHaveFocus();

        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản mới' }));
        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), {
            target: { value: 'rate.limit1' },
        });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), {
            target: { value: 'secret123' },
        });
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));

        const cooldownBtn = await screen.findByRole('button', { name: /Chờ \d+s/ });
        expect(cooldownBtn).toBeDisabled();

        await act(async () => {
            vi.advanceTimersByTime(11_000);
        });
        await waitFor(() => {
            expect(screen.getByRole('button', { name: 'Tạo tài khoản' })).toBeEnabled();
        });
    });
});
