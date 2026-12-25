import '@testing-library/jest-dom/vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiClient, type TokenStorage } from '../../../shared/api/client';
import type { InviteCode, School, UserProfile } from '../../../shared/types/api';
import { AdminSchoolsView } from './AdminSchoolsView';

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
    name: 'Quản trị hệ thống',
    role: 'admin',
    prefs: {},
    status: 'active',
};

const initialSchools: School[] = [
    {
        id: 'sch_1',
        name: 'THPT Nguyễn Du',
        level: 'thpt',
        sla_orange_mins: 240,
        sla_yellow_mins: 1440,
        created_at: '2026-12-01T00:00:00Z',
    },
];

const initialInvites: InviteCode[] = [
    {
        code: 'NGUYENDU1',
        school_id: 'sch_1',
        max_uses: 100,
        used_count: 12,
        expires_at: '2027-03-01T00:00:00Z',
        created_at: '2026-12-01T00:00:00Z',
    },
];

describe('AdminSchoolsView', () => {
    it('lets global admin create schools, edit school SLA, issue extra invites, and filter directory', async () => {
        const storage = new MemoryTokenStorage();
        const submitted: Array<{ method: string; url: string; body?: unknown }> = [];
        const onSchoolCreated = vi.fn();
        const onSchoolUpdated = vi.fn();

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            const body = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined;
            submitted.push({ method, url, body });

            if (url === '/api/admin/invites' && method === 'GET') {
                return jsonResponse(initialInvites);
            }
            if (url === '/api/admin/schools' && method === 'POST') {
                return jsonResponse(
                    {
                        school: {
                            id: 'sch_new',
                            name: body.name,
                            level: body.level,
                            sla_orange_mins: body.sla_orange_mins,
                            sla_yellow_mins: body.sla_yellow_mins,
                            created_at: '2026-12-04T09:00:00Z',
                        },
                        invite_code: {
                            code: body.invite_code || 'AUTO1234',
                            school_id: 'sch_new',
                            max_uses: body.max_uses,
                            used_count: 0,
                            expires_at: '2027-02-02T00:00:00Z',
                            created_at: '2026-12-04T09:00:00Z',
                        },
                    },
                    201,
                );
            }
            if (url === '/api/admin/schools/sch_1' && method === 'PATCH') {
                return jsonResponse({
                    ...initialSchools[0],
                    ...body,
                });
            }
            if (url === '/api/admin/schools/sch_1/invites' && method === 'POST') {
                return jsonResponse(
                    {
                        code: body.code || 'EXTRA999',
                        school_id: 'sch_1',
                        max_uses: body.max_uses,
                        used_count: 0,
                        expires_at: '2027-01-15T00:00:00Z',
                        created_at: '2026-12-04T09:10:00Z',
                    },
                    201,
                );
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(
            <AdminSchoolsView
                user={globalAdmin}
                schools={initialSchools}
                onSchoolCreated={onSchoolCreated}
                onSchoolUpdated={onSchoolUpdated}
                client={client}
            />,
        );

        expect(await screen.findByText('NGUYENDU1')).toBeInTheDocument();
        expect(screen.queryByRole('region', { name: 'Thêm trường mới' })).not.toBeInTheDocument();

        const openCreateButton = screen.getByRole('button', { name: 'Thêm trường mới' });
        fireEvent.click(openCreateButton);

        const createPanel = screen.getByRole('region', { name: 'Thêm trường mới' });
        expect(within(createPanel).getByLabelText('Tên trường học')).toHaveFocus();
        fireEvent.change(within(createPanel).getByLabelText('Tên trường học'), {
            target: { value: 'THCS Chu Văn An' },
        });
        fireEvent.change(within(createPanel).getByLabelText('Mã mời (tùy chọn)'), {
            target: { value: 'BAD CODE' },
        });
        fireEvent.click(within(createPanel).getByRole('button', { name: 'Thêm trường' }));
        expect(await screen.findByRole('alert')).toHaveTextContent('không chứa khoảng trắng');
        expect(submitted.filter((req) => req.method === 'POST')).toHaveLength(0);

        fireEvent.change(within(createPanel).getByLabelText('Cấp học'), { target: { value: 'thcs' } });
        fireEvent.change(within(createPanel).getByLabelText('Hạn phản hồi Cam (phút)'), {
            target: { value: '180' },
        });
        fireEvent.change(within(createPanel).getByLabelText('Hạn phản hồi Vàng (phút)'), {
            target: { value: '720' },
        });
        fireEvent.change(within(createPanel).getByLabelText('Mã mời (tùy chọn)'), {
            target: { value: 'CVA2026' },
        });
        fireEvent.change(within(createPanel).getByLabelText('Số lần dùng tối đa'), {
            target: { value: '50' },
        });
        fireEvent.change(within(createPanel).getByLabelText('Hạn dùng (ngày)'), {
            target: { value: '60' },
        });
        fireEvent.click(within(createPanel).getByRole('button', { name: 'Thêm trường' }));

        await waitFor(() => {
            expect(screen.getByText(/Đã thêm THCS Chu Văn An/)).toBeInTheDocument();
        });
        expect(onSchoolCreated).toHaveBeenCalledWith(
            expect.objectContaining({
                id: 'sch_new',
                name: 'THCS Chu Văn An',
                level: 'thcs',
                sla_orange_mins: 180,
                sla_yellow_mins: 720,
            }),
        );

        fireEvent.keyDown(window, { key: 'Escape' });
        expect(screen.queryByRole('region', { name: 'Thêm trường mới' })).not.toBeInTheDocument();
        expect(openCreateButton).toHaveFocus();
        expect(screen.getByText(/Đã thêm THCS Chu Văn An/)).toBeInTheDocument();
        expect(screen.getByText('CVA2026')).toBeInTheDocument();

        const schoolList = screen.getByRole('list', { name: 'Danh sách trường học' });
        fireEvent.click(within(schoolList).getByRole('button', { name: 'Sửa' }));
        fireEvent.change(within(schoolList).getByLabelText('Tên trường'), {
            target: { value: 'THPT Nguyễn Du (Cơ sở 1)' },
        });
        fireEvent.change(within(schoolList).getByLabelText('Hạn phản hồi Cam (phút)'), {
            target: { value: '120' },
        });
        fireEvent.click(within(schoolList).getByRole('button', { name: 'Lưu thay đổi' }));

        await waitFor(() => {
            expect(onSchoolUpdated).toHaveBeenCalledWith(
                expect.objectContaining({
                    id: 'sch_1',
                    name: 'THPT Nguyễn Du (Cơ sở 1)',
                    sla_orange_mins: 120,
                }),
            );
        });

        fireEvent.click(within(schoolList).getByRole('button', { name: 'Tạo mã mời' }));
        fireEvent.change(within(schoolList).getByLabelText('Mã mời (tùy chọn)'), {
            target: { value: 'ND-KHOI10' },
        });
        fireEvent.click(within(schoolList).getByRole('button', { name: 'Tạo mã' }));

        await waitFor(() => {
            expect(within(schoolList).getByText('ND-KHOI10')).toBeInTheDocument();
        });

        fireEvent.change(screen.getByLabelText('Tìm kiếm trường học'), {
            target: { value: 'ND-KHOI10' },
        });
        expect(within(schoolList).getByText('THPT Nguyễn Du')).toBeInTheDocument();
        fireEvent.change(screen.getByLabelText('Tìm kiếm trường học'), {
            target: { value: 'KHONG-TON-TAI' },
        });
        expect(screen.getByText('Không tìm thấy trường khớp bộ lọc.')).toBeInTheDocument();
    });

    it('scopes school-level admin to issuing invite codes only (no create or edit school controls)', async () => {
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

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/admin/invites' && method === 'GET') {
                return jsonResponse(initialInvites);
            }
            if (url === '/api/admin/schools/sch_1/invites' && method === 'POST') {
                return jsonResponse(
                    {
                        code: 'SCOPED01',
                        school_id: 'sch_1',
                        max_uses: 30,
                        used_count: 0,
                        expires_at: '2027-01-01T00:00:00Z',
                        created_at: '2026-12-04T09:20:00Z',
                    },
                    201,
                );
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('scoped_tok');

        render(
            <AdminSchoolsView
                user={scopedAdmin}
                schools={initialSchools}
                onSchoolCreated={() => {}}
                onSchoolUpdated={() => {}}
                client={client}
            />,
        );

        expect(await screen.findByText('NGUYENDU1')).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Thêm trường mới' })).not.toBeInTheDocument();
        expect(screen.queryByRole('heading', { name: 'Thêm trường mới' })).not.toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Sửa' })).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Tạo mã mời học sinh' }));
        const invitePanel = screen.getByRole('region', { name: 'Tạo mã mời học sinh' });
        fireEvent.change(within(invitePanel).getByLabelText('Mã mời (tùy chọn)'), {
            target: { value: 'SCOPED01' },
        });
        fireEvent.change(within(invitePanel).getByLabelText('Số lần dùng tối đa'), {
            target: { value: '30' },
        });
        fireEvent.click(within(invitePanel).getByRole('button', { name: 'Tạo mã mời' }));

        await waitFor(() => {
            expect(screen.getByText(/Đã tạo mã mời/)).toBeInTheDocument();
        });
        expect(screen.getAllByText('SCOPED01').length).toBeGreaterThanOrEqual(1);
    });

    it('isolates clipboard copy errors from invitesError, dismisses inline drawers on Escape, and surfaces schoolsError retry', async () => {
        const storage = new MemoryTokenStorage();
        const onRefreshSchools = vi.fn();
        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/admin/invites') {
                return jsonResponse(initialInvites);
            }
            return jsonResponse({}, 404);
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        Object.defineProperty(navigator, 'clipboard', {
            configurable: true,
            value: undefined,
        });

        render(
            <AdminSchoolsView
                user={globalAdmin}
                schools={initialSchools}
                schoolsError="Không tải được danh sách trường."
                onSchoolCreated={() => {}}
                onSchoolUpdated={() => {}}
                onRefreshSchools={onRefreshSchools}
                client={client}
            />,
        );

        expect(await screen.findByText('NGUYENDU1')).toBeInTheDocument();
        expect(screen.getByRole('alert')).toHaveTextContent('Không tải được danh sách trường.');
        fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
        expect(onRefreshSchools).toHaveBeenCalledTimes(1);

        fireEvent.click(screen.getByRole('button', { name: 'Sao chép mã mời NGUYENDU1' }));
        expect(await screen.findByRole('status')).toHaveTextContent('không hỗ trợ sao chép');
        expect(screen.getByRole('alert')).toHaveTextContent('Không tải được danh sách trường.');

        const editButton = screen.getByRole('button', { name: 'Sửa' });
        fireEvent.click(editButton);
        expect(screen.getByLabelText('Tên trường')).toBeInTheDocument();
        fireEvent.keyDown(window, { key: 'Escape' });
        expect(screen.queryByLabelText('Tên trường')).not.toBeInTheDocument();
    });

    it('validates slaOrange <= slaYellow client-side, shows directory notice on inline edit, and closes active drawer when filtered out', async () => {
        const storage = new MemoryTokenStorage();
        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/admin/invites' && method === 'GET') {
                return jsonResponse(initialInvites);
            }
            if (url === '/api/admin/schools/sch_1' && method === 'PATCH') {
                const body = JSON.parse(String(init?.body));
                return jsonResponse({ ...initialSchools[0], ...body });
            }
            return jsonResponse({}, 404);
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(
            <AdminSchoolsView
                user={globalAdmin}
                schools={initialSchools}
                onSchoolCreated={vi.fn()}
                onSchoolUpdated={vi.fn()}
                client={client}
            />,
        );

        expect(await screen.findByText('NGUYENDU1')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Thêm trường mới' }));
        const createPanel = screen.getByRole('region', { name: 'Thêm trường mới' });
        fireEvent.change(within(createPanel).getByLabelText('Tên trường học'), {
            target: { value: 'THPT A' },
        });
        fireEvent.change(within(createPanel).getByLabelText('Hạn phản hồi Cam (phút)'), {
            target: { value: '2000' },
        });
        fireEvent.change(within(createPanel).getByLabelText('Hạn phản hồi Vàng (phút)'), {
            target: { value: '1000' },
        });
        fireEvent.click(within(createPanel).getByRole('button', { name: 'Thêm trường' }));
        expect(await within(createPanel).findByRole('alert')).toHaveTextContent(
            'Hạn phản hồi Cam không được lớn hơn hạn phản hồi Vàng.',
        );

        const directoryPanel = screen.getByRole('region', { name: 'Danh sách trường học' });
        fireEvent.click(within(directoryPanel).getByRole('button', { name: 'Sửa' }));
        expect(within(directoryPanel).getByLabelText('Tên trường')).toBeInTheDocument();

        fireEvent.change(within(directoryPanel).getByLabelText('Tìm kiếm trường học'), {
            target: { value: 'KHONG-KHOP' },
        });
        expect(within(directoryPanel).queryByLabelText('Tên trường')).not.toBeInTheDocument();

        fireEvent.change(within(directoryPanel).getByLabelText('Tìm kiếm trường học'), {
            target: { value: '' },
        });
        fireEvent.click(within(directoryPanel).getByRole('button', { name: 'Sửa' }));
        fireEvent.click(within(directoryPanel).getByRole('button', { name: 'Lưu thay đổi' }));
        expect(await within(directoryPanel).findByRole('status')).toHaveTextContent(
            'Đã lưu THPT Nguyễn Du.',
        );
    });

    it('delivers onSchoolCreated and onSchoolUpdated callbacks to parent when unmounted before mutations resolve', async () => {
        const storage = new MemoryTokenStorage();
        let resolveCreate!: (value: Response) => void;
        let resolveUpdate!: (value: Response) => void;
        const createPromise = new Promise<Response>((resolve) => {
            resolveCreate = resolve;
        });
        const updatePromise = new Promise<Response>((resolve) => {
            resolveUpdate = resolve;
        });
        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/admin/invites' && method === 'GET') {
                return jsonResponse(initialInvites);
            }
            if (url === '/api/admin/schools' && method === 'POST') {
                return createPromise;
            }
            if (url === '/api/admin/schools/sch_1' && method === 'PATCH') {
                return updatePromise;
            }
            return jsonResponse({}, 404);
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');
        const onSchoolCreated = vi.fn();
        const onSchoolUpdated = vi.fn();

        const { unmount } = render(
            <AdminSchoolsView
                user={globalAdmin}
                schools={initialSchools}
                onSchoolCreated={onSchoolCreated}
                onSchoolUpdated={onSchoolUpdated}
                client={client}
            />,
        );

        expect(await screen.findByText('NGUYENDU1')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Thêm trường mới' }));
        const createPanel = screen.getByRole('region', { name: 'Thêm trường mới' });
        fireEvent.change(within(createPanel).getByLabelText('Tên trường học'), {
            target: { value: 'THPT Mới' },
        });
        fireEvent.click(within(createPanel).getByRole('button', { name: 'Thêm trường' }));

        const directoryPanel = screen.getByRole('region', { name: 'Danh sách trường học' });
        fireEvent.click(within(directoryPanel).getByRole('button', { name: 'Sửa' }));
        fireEvent.click(within(directoryPanel).getByRole('button', { name: 'Lưu thay đổi' }));

        await waitFor(() => {
            expect(fetchMock).toHaveBeenCalledWith(
                '/api/admin/schools',
                expect.objectContaining({ method: 'POST' }),
            );
            expect(fetchMock).toHaveBeenCalledWith(
                '/api/admin/schools/sch_1',
                expect.objectContaining({ method: 'PATCH' }),
            );
        });

        unmount();

        const createdSchool: School = {
            id: 'sch_new',
            name: 'THPT Mới',
            level: 'thpt',
            sla_orange_mins: 240,
            sla_yellow_mins: 1440,
            created_at: '2026-12-09T00:00:00Z',
        };
        const updatedSchool: School = { ...initialSchools[0], name: 'THPT Đã Sửa' };

        resolveCreate(
            jsonResponse(
                {
                    school: createdSchool,
                    invite_code: {
                        code: 'NEWCODE1',
                        school_id: 'sch_new',
                        max_uses: 100,
                        used_count: 0,
                        expires_at: '2027-01-01T00:00:00Z',
                        created_at: '2026-12-09T00:00:00Z',
                    },
                },
                201,
            ),
        );
        resolveUpdate(jsonResponse(updatedSchool));

        await waitFor(() => {
            expect(onSchoolCreated).toHaveBeenCalledWith(createdSchool);
            expect(onSchoolUpdated).toHaveBeenCalledWith(updatedSchool);
        });
    });

    it('separates level filter group from hide-inactive toggle and collapses invite lists over 3 codes', async () => {
        const storage = new MemoryTokenStorage();
        const fiveInvites: InviteCode[] = Array.from({ length: 5 }, (_, index) => ({
            code: `CODE0${index + 1}`,
            school_id: 'sch_1',
            max_uses: 100,
            used_count: index,
            expires_at: '2027-03-01T00:00:00Z',
            created_at: '2026-12-01T00:00:00Z',
        }));

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/admin/invites') {
                return jsonResponse(fiveInvites);
            }
            return jsonResponse({}, 404);
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(
            <AdminSchoolsView
                user={globalAdmin}
                schools={initialSchools}
                onSchoolCreated={vi.fn()}
                onSchoolUpdated={vi.fn()}
                client={client}
            />,
        );

        expect(await screen.findByText('CODE01')).toBeInTheDocument();

        const levelGroup = screen.getByRole('group', { name: 'Lọc theo cấp học' });
        expect(within(levelGroup).queryByRole('button', { name: 'Ẩn mã hết hạn / hết lượt' })).not.toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Ẩn mã hết hạn / hết lượt' })).toHaveAttribute('aria-pressed', 'false');

        expect(screen.getByText('CODE03')).toBeInTheDocument();
        expect(screen.queryByText('CODE04')).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Xem thêm 2 mã' }));
        expect(screen.getByText('CODE04')).toBeInTheDocument();
        expect(screen.getByText('CODE05')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Thu gọn' }));
        expect(screen.queryByText('CODE05')).not.toBeInTheDocument();

        fireEvent.change(screen.getByLabelText('Tìm kiếm trường học'), {
            target: { value: 'CODE05' },
        });
        expect(screen.getByText('CODE05')).toBeInTheDocument();
    });

    it('filters scoped-admin invite codes strictly by code even when query matches school name or level, and registers a single Escape listener for the create panel', async () => {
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
        const scopedInvites: InviteCode[] = [
            {
                code: 'THPT2026',
                school_id: 'sch_1',
                max_uses: 100,
                used_count: 2,
                expires_at: '2027-03-01T00:00:00Z',
                created_at: '2026-12-01T00:00:00Z',
            },
            {
                code: 'KHOI12AB',
                school_id: 'sch_1',
                max_uses: 100,
                used_count: 5,
                expires_at: '2027-03-01T00:00:00Z',
                created_at: '2026-12-02T00:00:00Z',
            },
        ];

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/admin/invites') {
                return jsonResponse(scopedInvites);
            }
            return jsonResponse({}, 404);
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('scoped_tok');

        const addEventListenerSpy = vi.spyOn(window, 'addEventListener');
        render(
            <AdminSchoolsView
                user={scopedAdmin}
                schools={initialSchools}
                onSchoolCreated={vi.fn()}
                onSchoolUpdated={vi.fn()}
                client={client}
            />,
        );

        expect(await screen.findByText('THPT2026')).toBeInTheDocument();
        expect(screen.getByText('KHOI12AB')).toBeInTheDocument();

        const searchInput = screen.getByLabelText('Tìm kiếm trường học');
        fireEvent.change(searchInput, { target: { value: 'thpt' } });
        expect(screen.getByText('THPT2026')).toBeInTheDocument();
        expect(screen.queryByText('KHOI12AB')).not.toBeInTheDocument();

        fireEvent.change(searchInput, { target: { value: 'Nguyễn Du' } });
        expect(screen.getByText('Không tìm thấy mã mời khớp bộ lọc.')).toBeInTheDocument();
        expect(screen.queryByText('THPT2026')).not.toBeInTheDocument();

        const keydownBeforeOpen = addEventListenerSpy.mock.calls.filter(
            (call) => call[0] === 'keydown',
        ).length;
        fireEvent.click(screen.getByRole('button', { name: 'Tạo mã mời học sinh' }));
        const keydownAfterOpen = addEventListenerSpy.mock.calls.filter(
            (call) => call[0] === 'keydown',
        ).length;
        expect(keydownAfterOpen - keydownBeforeOpen).toBe(1);
    });

    it('renders interactive school and invite overview metrics, flags schools without active codes, and highlights soon-expiring invites', async () => {
        const storage = new MemoryTokenStorage();
        const multiSchools: School[] = [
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
                sla_orange_mins: 180,
                sla_yellow_mins: 720,
                created_at: '2026-12-01T00:00:00Z',
            },
        ];
        const soonIso = new Date(Date.now() + 3 * 86_400_000).toISOString();
        const mixedInvites: InviteCode[] = [
            {
                code: 'SOON01',
                school_id: 'sch_1',
                max_uses: 50,
                used_count: 45,
                expires_at: soonIso,
                created_at: '2026-12-01T00:00:00Z',
            },
            {
                code: 'OLD01',
                school_id: 'sch_1',
                max_uses: 50,
                used_count: 10,
                expires_at: '2020-01-01T00:00:00Z',
                created_at: '2020-01-01T00:00:00Z',
            },
        ];

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/admin/invites') {
                return jsonResponse(mixedInvites);
            }
            return jsonResponse({}, 404);
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(
            <AdminSchoolsView
                user={globalAdmin}
                schools={multiSchools}
                onSchoolCreated={vi.fn()}
                onSchoolUpdated={vi.fn()}
                client={client}
            />,
        );

        expect(await screen.findByText('SOON01')).toBeInTheDocument();
        expect(screen.getByText('OLD01')).toBeInTheDocument();

        const overview = screen.getByRole('region', { name: 'Tổng quan trường học và mã mời' });
        expect(within(overview).getByText('1 trường chưa có mã')).toBeInTheDocument();
        expect(within(overview).getByText(/1 mã sắp hết hạn/)).toBeInTheDocument();

        const schoolList = screen.getByRole('list', { name: 'Danh sách trường học' });
        expect(within(schoolList).getByText('Chưa có mã hoạt động')).toBeInTheDocument();
        expect(within(schoolList).getByText(/Còn [23] ngày/)).toBeInTheDocument();

        const levelGroup = screen.getByRole('group', { name: 'Lọc theo cấp học' });
        fireEvent.click(within(levelGroup).getByRole('button', { name: /THCS/ }));
        expect(within(schoolList).getByText('THCS Lê Quý Đôn')).toBeInTheDocument();
        expect(within(schoolList).queryByText('THPT Nguyễn Du')).not.toBeInTheDocument();

        fireEvent.click(within(levelGroup).getByRole('button', { name: /Tất cả/ }));
        expect(within(schoolList).getByText('THPT Nguyễn Du')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Ẩn mã hết hạn / hết lượt' }));
        expect(screen.getByText('SOON01')).toBeInTheDocument();
        expect(screen.queryByText('OLD01')).not.toBeInTheDocument();
    });

    it('never claims active invites on fetch error, validates fields with aria-invalid/describedby, resets cross-user state, restores focus on clear, and honors 429 cooldowns', async () => {
        vi.useFakeTimers({ shouldAdvanceTime: true });
        const storage = new MemoryTokenStorage();
        let inviteFetchCount = 0;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/admin/invites' && method === 'GET') {
                inviteFetchCount += 1;
                if (inviteFetchCount === 1) {
                    return jsonResponse({ error: 'database unavailable' }, 500);
                }
                return jsonResponse([
                    {
                        code: 'TBL2026',
                        school_id: 'sch_1',
                        max_uses: 50,
                        used_count: 10,
                        expires_at: '2027-03-01T00:00:00Z',
                        created_at: '2026-12-01T00:00:00Z',
                    },
                ] satisfies InviteCode[]);
            }
            if (url === '/api/admin/schools' && method === 'POST') {
                return new Response(JSON.stringify({ error: 'rate limited' }), {
                    status: 429,
                    headers: {
                        'Content-Type': 'application/json',
                        'Retry-After': '12',
                    },
                });
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        const { rerender } = render(
            <AdminSchoolsView
                user={globalAdmin}
                schools={initialSchools}
                onSchoolCreated={vi.fn()}
                onSchoolUpdated={vi.fn()}
                client={client}
            />,
        );

        await waitFor(() => expect(screen.getByRole('alert')).toBeInTheDocument());
        const overview = screen.getByRole('region', { name: 'Tổng quan trường học và mã mời' });
        expect(within(overview).queryByText('Đủ mã mời hoạt động')).not.toBeInTheDocument();
        expect(within(overview).getAllByText('Không tải được mã mời').length).toBeGreaterThan(0);

        fireEvent.click(screen.getByRole('button', { name: 'Thêm trường mới' }));
        const createPanel = screen.getByRole('region', { name: 'Thêm trường mới' });
        fireEvent.click(within(createPanel).getByRole('button', { name: 'Thêm trường' }));
        const nameInput = within(createPanel).getByLabelText('Tên trường học');
        expect(nameInput).toHaveAttribute('aria-invalid', 'true');
        expect(nameInput).toHaveAttribute('aria-describedby', 'create-school-form-error');
        expect(nameInput).toHaveFocus();

        fireEvent.change(nameInput, { target: { value: 'THPT Rate Limit' } });
        fireEvent.click(within(createPanel).getByRole('button', { name: 'Thêm trường' }));

        const cooldownSubmit = await within(createPanel).findByRole('button', {
            name: /Chờ \d+s/,
        });
        expect(cooldownSubmit).toBeDisabled();

        await act(async () => {
            vi.advanceTimersByTime(13_000);
        });
        await waitFor(() => {
            expect(
                within(createPanel).getByRole('button', { name: 'Thêm trường' }),
            ).toBeEnabled();
        });

        const searchInput = screen.getByLabelText('Tìm kiếm trường học');
        fireEvent.change(searchInput, { target: { value: 'Nguyễn Du' } });
        fireEvent.click(screen.getByRole('button', { name: 'Xóa từ khóa tìm kiếm trường học' }));
        expect(searchInput).toHaveFocus();

        const otherAdmin: UserProfile = {
            ...globalAdmin,
            id: 'adm_2',
            username: 'admin.two',
        };
        rerender(
            <AdminSchoolsView
                user={otherAdmin}
                schools={initialSchools}
                onSchoolCreated={vi.fn()}
                onSchoolUpdated={vi.fn()}
                client={client}
            />,
        );

        expect(screen.queryByRole('region', { name: 'Thêm trường mới' })).not.toBeInTheDocument();
        const inviteTable = await screen.findByRole('table', {
            name: 'Mã mời của THPT Nguyễn Du',
        });
        expect(within(inviteTable).getByText('TBL2026')).toBeInTheDocument();
        expect(within(inviteTable).getByRole('columnheader', { name: 'Mã mời' })).toBeInTheDocument();
    });

    it('preserves newly created inline invite when earlier invites GET resolves late and honors invitesCooldown on Refresh', async () => {
        vi.useFakeTimers({ shouldAdvanceTime: true });
        const storage = new MemoryTokenStorage();
        let resolveStaleInvites!: (response: Response) => void;
        let invitesCalls = 0;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/admin/invites' && method === 'GET') {
                invitesCalls += 1;
                if (invitesCalls === 1) {
                    return new Promise<Response>((resolve) => {
                        resolveStaleInvites = resolve;
                    });
                }
                return new Response(JSON.stringify({ error: 'rate limited' }), {
                    status: 429,
                    headers: { 'Content-Type': 'application/json', 'Retry-After': '9' },
                });
            }
            if (url === '/api/admin/schools/sch_1/invites' && method === 'POST') {
                return jsonResponse({
                    code: 'RACE2026',
                    school_id: 'sch_1',
                    max_uses: 30,
                    used_count: 0,
                    expires_at: '2026-12-31T00:00:00Z',
                    created_at: '2026-12-03T10:00:00Z',
                } satisfies InviteCode);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(
            <AdminSchoolsView
                user={globalAdmin}
                schools={initialSchools}
                onSchoolCreated={vi.fn()}
                onSchoolUpdated={vi.fn()}
                client={client}
            />,
        );

        await waitFor(() => expect(invitesCalls).toBe(1));
        fireEvent.click(screen.getAllByRole('button', { name: 'Tạo mã mời' })[0]);
        const codeInput = await screen.findByLabelText('Mã mời (tùy chọn)');
        fireEvent.change(codeInput, { target: { value: 'RACE2026' } });
        fireEvent.click(screen.getByRole('button', { name: 'Tạo mã' }));

        const inviteTable = await screen.findByRole('table', {
            name: 'Mã mời của THPT Nguyễn Du',
        });
        expect(within(inviteTable).getByText('RACE2026')).toBeInTheDocument();

        await act(async () => {
            resolveStaleInvites(jsonResponse(initialInvites));
            await Promise.resolve();
        });

        expect(within(inviteTable).getByText('RACE2026')).toBeInTheDocument();
        expect(within(inviteTable).getByText('NGUYENDU1')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Làm mới' }));
        const cooldownButtons = await screen.findAllByRole('button', { name: /Chờ \d+s/ });
        expect(cooldownButtons.length).toBeGreaterThanOrEqual(2);
        for (const button of cooldownButtons) {
            expect(button).toBeDisabled();
            fireEvent.click(button);
        }
        expect(invitesCalls).toBe(2);
    });
});
