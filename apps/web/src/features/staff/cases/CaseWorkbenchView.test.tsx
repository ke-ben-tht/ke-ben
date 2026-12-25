import '@testing-library/jest-dom/vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { ApiClient, type TokenStorage } from '../../../shared/api/client';
import { formatDateTimeVI, sortCasesByPriority } from '../../../shared/types/api';
import { formatCooldownErrorMessage } from '../useRetryCooldown';
import type {
    CaseDetail,
    CaseItem,
    CaseLane,
    CaseMessage,
    CaseSSEEvent,
    CaseStatus,
    School,
    UserProfile,
} from '../../../shared/types/api';
import { CaseWorkbenchView } from './CaseWorkbenchView';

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

function deferred<T>() {
    let resolve!: (value: T) => void;
    let reject!: (reason?: unknown) => void;
    const promise = new Promise<T>((res, rej) => {
        resolve = res;
        reject = rej;
    });
    return { promise, resolve, reject };
}

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
});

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
];

const sampleRedCase: CaseItem = {
    id: 'cas_red',
    case_code: 'KB-RED001',
    school_id: 'sch_1',
    reporter_anon_code: 'KB-ANON11',
    is_witness: true,
    category: 'sensitive_media',
    imminent_danger: true,
    repeated: true,
    sleep_or_school_fear: true,
    lane: 'red',
    status: 'new',
    escalated_to_school: false,
    flagged_unreliable: false,
    description: 'Em thấy bạn bị đe dọa phát tán ảnh riêng tư trong nhóm lớp.',
    incident_location: 'Hành lang tầng 2',
    occurred_at: '2026-12-03T08:15:00Z',
    sla_due_at: '2026-12-03T08:30:00Z',
    created_at: '2026-12-03T08:15:00Z',
    updated_at: '2026-12-03T08:15:00Z',
};

const sampleOrangeCase: CaseItem = {
    id: 'cas_orange',
    case_code: 'KB-ORG002',
    school_id: 'sch_1',
    reporter_anon_code: 'KB-ANON22',
    is_witness: false,
    category: 'cyberbullying',
    imminent_danger: false,
    repeated: true,
    sleep_or_school_fear: true,
    lane: 'orange',
    status: 'in_progress',
    assigned_to: 'cou_1',
    escalated_to_school: true,
    flagged_unreliable: true,
    description: 'Nhóm chat bêu xấu kéo dài cả tuần.',
    incident_location: 'Nhóm chat lớp 10A',
    occurred_at: '2026-12-02T20:00:00Z',
    sla_due_at: '2026-12-03T12:00:00Z',
    created_at: '2026-12-03T07:00:00Z',
    updated_at: '2026-12-03T08:00:00Z',
};

const sampleClosedCase: CaseItem = {
    id: 'cas_closed',
    case_code: 'KB-CLS003',
    school_id: 'sch_1',
    reporter_anon_code: 'KB-ANON33',
    is_witness: false,
    category: 'isolation',
    imminent_danger: false,
    repeated: false,
    sleep_or_school_fear: false,
    lane: 'green',
    status: 'closed',
    escalated_to_school: false,
    flagged_unreliable: false,
    resolution_note: 'Đã gặp và ổn định tâm lý học sinh.',
    created_at: '2026-12-01T09:00:00Z',
    updated_at: '2026-12-02T10:00:00Z',
    closed_at: '2026-12-02T10:00:00Z',
};

describe('CaseWorkbenchView', () => {
    it('sorts queue by priority, filters by lane/status/search, and loads detail with SHA-256 & under-18 storage warning', async () => {
        const storage = new MemoryTokenStorage();
        const calls: string[] = [];

        const detailRed: CaseDetail = {
            case: sampleRedCase,
            messages: [
                {
                    id: 'msg_1',
                    case_id: 'cas_red',
                    sender_role: 'student',
                    body: 'Bạn em đang rất hoảng sợ.',
                    created_at: '2026-12-03T08:16:00Z',
                },
            ],
            attachments: [
                {
                    id: 'att_1',
                    case_id: 'cas_red',
                    sha256_hash: 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855',
                    file_path: '',
                    mime_type: 'image/png',
                    metadata_note: 'under-18 sensitive media blocked from disk storage',
                    created_at: '2026-12-03T08:15:30Z',
                },
            ],
        };

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            calls.push(url);
            if (url === '/api/counselor/cases/cas_red') {
                return jsonResponse(detailRed);
            }
            return jsonResponse({ error: 'not found' }, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleClosedCase, sampleOrangeCase, sampleRedCase]}
                schools={sampleSchools}
                client={client}
            />,
        );

        expect(calls).toEqual([]);

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        const buttons = within(queueList).getAllByRole('button');
        expect(buttons.map((button) => button.textContent)).toSatisfy((texts: string[]) => {
            return (
                texts[0].includes('KB-RED001') &&
                texts[1].includes('KB-ORG002') &&
                texts[2].includes('KB-CLS003')
            );
        });

        expect(screen.getByText('Báo giúp bạn')).toBeInTheDocument();
        expect(screen.getByText('Đã chuyển về trường')).toBeInTheDocument();
        const overflowPill = screen.getByTitle('Cần xác minh');
        expect(overflowPill).toHaveTextContent('+1');

        const laneFilterGroup = screen.getByRole('group', { name: 'Tổng quan theo mức ưu tiên' });
        const orangeKpiButton = within(laneFilterGroup).getByRole('button', { name: /Làn Cam/ });
        fireEvent.click(orangeKpiButton);
        expect(within(queueList).queryByText('KB-RED001')).not.toBeInTheDocument();
        expect(within(queueList).getByText('KB-ORG002')).toBeInTheDocument();

        fireEvent.click(orangeKpiButton);
        fireEvent.change(screen.getByLabelText('Lọc theo trạng thái'), {
            target: { value: 'closed' },
        });
        expect(within(queueList).getByText('KB-CLS003')).toBeInTheDocument();
        expect(within(queueList).queryByText('KB-RED001')).not.toBeInTheDocument();

        fireEvent.change(screen.getByLabelText('Lọc theo trạng thái'), { target: { value: '' } });
        fireEvent.change(screen.getByLabelText('Tìm kiếm vụ việc'), {
            target: { value: 'Hành lang tầng 2' },
        });
        expect(within(queueList).getByText('KB-RED001')).toBeInTheDocument();
        expect(within(queueList).queryByText('KB-ORG002')).not.toBeInTheDocument();

        fireEvent.click(within(queueList).getByText('KB-RED001'));

        await waitFor(() => {
            expect(calls).toEqual(['/api/counselor/cases/cas_red']);
        });

        expect(await screen.findByText('Ẩn danh tính')).toBeInTheDocument();
        expect(
            screen.getByText('e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855'),
        ).toBeInTheDocument();
        expect(screen.getByText(/Không lưu ảnh\/video trên máy chủ/)).toBeInTheDocument();
        expect(screen.getByText('Bạn em đang rất hoảng sợ.')).toBeInTheDocument();
        expect(screen.getByText('Học sinh')).toBeInTheDocument();
    });

    it('validates resolution_note on close, lane_reason on lane change, sends exact CounselorCasePatch, and handles 2-way chat + SSE refresh', async () => {
        const storage = new MemoryTokenStorage();
        const patchesSent: unknown[] = [];
        const messagesSent: unknown[] = [];
        let currentDetail: CaseDetail = {
            case: { ...sampleRedCase },
            messages: [
                {
                    id: 'msg_1',
                    case_id: 'cas_red',
                    sender_role: 'student',
                    body: 'Em cần được hỗ trợ.',
                    created_at: '2026-12-03T08:16:00Z',
                },
            ],
            attachments: [],
        };

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';

            if (url === '/api/counselor/cases/cas_red' && method === 'GET') {
                return jsonResponse(currentDetail);
            }

            if (url === '/api/counselor/cases/cas_red' && method === 'PATCH') {
                const body = JSON.parse(init?.body as string) as Record<string, unknown>;
                patchesSent.push(body);
                currentDetail = {
                    ...currentDetail,
                    case: {
                        ...currentDetail.case,
                        ...(typeof body.status === 'string' ? { status: body.status as CaseItem['status'] } : {}),
                        ...(typeof body.lane === 'string' ? { lane: body.lane as CaseItem['lane'] } : {}),
                        ...(typeof body.assigned_to === 'string' ? { assigned_to: body.assigned_to } : {}),
                        ...(typeof body.resolution_note === 'string'
                            ? { resolution_note: body.resolution_note }
                            : {}),
                        ...(typeof body.escalated_to_school === 'boolean'
                            ? { escalated_to_school: body.escalated_to_school }
                            : {}),
                        ...(typeof body.flagged_unreliable === 'boolean'
                            ? { flagged_unreliable: body.flagged_unreliable }
                            : {}),
                        updated_at: '2026-12-03T08:25:00Z',
                    },
                };
                return jsonResponse(currentDetail.case);
            }

            if (url === '/api/counselor/cases/cas_red/messages' && method === 'POST') {
                const body = JSON.parse(init?.body as string) as { body: string };
                messagesSent.push(body);
                const newMsg: CaseMessage = {
                    id: 'msg_2',
                    case_id: 'cas_red',
                    sender_role: 'counselor',
                    body: body.body,
                    created_at: '2026-12-03T08:22:00Z',
                };
                currentDetail = {
                    ...currentDetail,
                    messages: [...currentDetail.messages, newMsg],
                };
                return jsonResponse(newMsg, 201);
            }

            return jsonResponse({ error: 'unexpected route' }, 500);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');
        const onCaseUpdated = vi.fn();

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase]}
                schools={sampleSchools}
                selectedCaseId="cas_red"
                onCaseUpdated={onCaseUpdated}
                client={client}
            />,
        );

        const statusSelect = await screen.findByLabelText('Trạng thái');

        const statusOptions = within(statusSelect)
            .getAllByRole('option')
            .map((opt) => (opt as HTMLOptionElement).value);
        expect(statusOptions).toEqual(['new', 'accepted', 'in_progress', 'closed']);

        fireEvent.click(screen.getByRole('button', { name: 'Nhận xử lý' }));
        await waitFor(() => {
            expect(patchesSent).toEqual([{ assigned_to: 'cou_1' }]);
        });
        expect(screen.getByRole('button', { name: 'Đang phụ trách' })).toBeDisabled();

        fireEvent.change(statusSelect, { target: { value: 'closed' } });
        expect(
            screen.getByText('Nhập kết quả xử lý trước khi đóng.'),
        ).toBeInTheDocument();
        const saveButton = screen.getByRole('button', { name: 'Lưu cập nhật' });
        expect(saveButton).toBeDisabled();

        fireEvent.submit(saveButton.closest('form')!);
        expect(patchesSent).toHaveLength(1);

        fireEvent.change(statusSelect, { target: { value: 'new' } });
        fireEvent.change(screen.getByLabelText('Mức ưu tiên'), {
            target: { value: 'orange' },
        });
        expect(screen.getByText(/Không phạt học sinh nếu chọn nhầm mức độ/)).toBeInTheDocument();
        expect(
            screen.getByText('Nhập lý do đổi mức ưu tiên.'),
        ).toBeInTheDocument();
        expect(saveButton).toBeDisabled();

        fireEvent.change(screen.getByLabelText(/Lý do đổi mức ưu tiên/), {
            target: { value: 'Đã xác minh không có nguy cơ tức thời tại chỗ' },
        });
        expect(saveButton).toBeEnabled();
        fireEvent.click(saveButton);

        await waitFor(() => {
            expect(patchesSent).toHaveLength(2);
        });
        expect(patchesSent[1]).toEqual({
            lane: 'orange',
            lane_reason: 'Đã xác minh không có nguy cơ tức thời tại chỗ',
        });

        fireEvent.change(screen.getByLabelText('Trạng thái'), {
            target: { value: 'closed' },
        });
        fireEvent.change(screen.getByLabelText(/Kết quả xử lý/), {
            target: { value: 'Đã hòa giải phục hồi và thông báo gia đình hỗ trợ.' },
        });
        fireEvent.click(screen.getByLabelText('Chuyển về trường cùng xử lý'));
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));

        await waitFor(() => {
            expect(patchesSent).toHaveLength(3);
        });
        expect(patchesSent[2]).toEqual({
            status: 'closed',
            resolution_note: 'Đã hòa giải phục hồi và thông báo gia đình hỗ trợ.',
            escalated_to_school: true,
        });
        expect(onCaseUpdated).toHaveBeenCalled();

        expect(screen.getByLabelText('Nhắn tin cho học sinh')).toBeDisabled();
        expect(screen.getByRole('button', { name: 'Gửi' })).toBeDisabled();

        expect(screen.queryByRole('button', { name: /xử phạt|kỷ luật/i })).not.toBeInTheDocument();
        expect(screen.getByText('0/4 bước')).toBeInTheDocument();
        fireEvent.click(screen.getByLabelText(/Gặp bạn bị hại/));
        expect(screen.getByText('1/4 bước')).toBeInTheDocument();

        currentDetail = {
            case: { ...sampleOrangeCase },
            messages: [],
            attachments: [],
        };
        const secondFetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_orange' && method === 'GET') {
                return jsonResponse(currentDetail);
            }
            if (url === '/api/counselor/cases/cas_orange/messages' && method === 'POST') {
                const body = JSON.parse(init?.body as string) as { body: string };
                messagesSent.push(body);
                const msg: CaseMessage = {
                    id: 'msg_org_1',
                    case_id: 'cas_orange',
                    sender_role: 'counselor',
                    body: body.body,
                    created_at: '2026-12-03T09:00:00Z',
                };
                currentDetail = {
                    ...currentDetail,
                    messages: [...currentDetail.messages, msg],
                };
                return jsonResponse(msg, 201);
            }
            return jsonResponse({}, 404);
        });

        const secondClient = new ApiClient({ fetch: secondFetchMock, storage });
        secondClient.setToken('cou_tok');

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleOrangeCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                client={secondClient}
            />,
        );

        const chatInput = await screen.findByLabelText('Nhắn tin cho học sinh');
        fireEvent.change(chatInput, { target: { value: 'Cô đang lắng nghe em, em yên tâm nhé.' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi' }));

        await waitFor(() => {
            expect(screen.getByText('Cô đang lắng nghe em, em yên tâm nhé.')).toBeInTheDocument();
        });
        expect(screen.getByText('Tư vấn viên')).toBeInTheDocument();

        currentDetail = {
            ...currentDetail,
            messages: [
                ...currentDetail.messages,
                {
                    id: 'msg_org_2',
                    case_id: 'cas_orange',
                    sender_role: 'student',
                    body: 'Dạ em cảm ơn cô.',
                    created_at: '2026-12-03T09:02:00Z',
                },
            ],
        };

        const sseEvent: CaseSSEEvent = {
            type: 'case_message',
            case_id: 'cas_orange',
            case_code: 'KB-ORG002',
            school_id: 'sch_1',
            lane: 'orange',
            sender_role: 'student',
            created_at: '2026-12-03T09:02:00Z',
        };

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleOrangeCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                liveAlert={sseEvent}
                client={secondClient}
            />,
        );

        await waitFor(() => {
            expect(screen.getByText('Dạ em cảm ơn cô.')).toBeInTheDocument();
        });
    });

    it('hides counselor-only controls for school_staff and supports school 2-way chat', async () => {
        const storage = new MemoryTokenStorage();
        const calls: Array<{ method: string; url: string; body?: unknown }> = [];

        const escalatedDetail: CaseDetail = {
            case: { ...sampleOrangeCase, status: 'accepted', escalated_to_school: true },
            messages: [
                {
                    id: 'msg_s1',
                    case_id: 'cas_orange',
                    sender_role: 'counselor',
                    body: 'Tư vấn viên đã xác minh và chuyển trường phối hợp.',
                    created_at: '2026-12-03T08:30:00Z',
                },
            ],
            attachments: [],
        };

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            calls.push({
                method,
                url,
                body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
            });

            if (url === '/api/school/cases/cas_orange' && method === 'GET') {
                return jsonResponse(escalatedDetail);
            }
            if (url === '/api/school/cases/cas_orange/messages' && method === 'POST') {
                const created: CaseMessage = {
                    id: 'msg_s2',
                    case_id: 'cas_orange',
                    sender_role: 'school_staff',
                    body: 'Nhà trường đã sắp xếp buổi gặp hỗ trợ riêng.',
                    created_at: '2026-12-03T09:10:00Z',
                };
                return jsonResponse(created, 201);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('stf_tok');

        render(
            <CaseWorkbenchView
                user={schoolStaffUser}
                cases={[escalatedDetail.case]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                client={client}
            />,
        );

        await waitFor(() => {
            expect(
                screen.getByText('Tư vấn viên đã xác minh và chuyển trường phối hợp.'),
            ).toBeInTheDocument();
        });

        expect(screen.queryByRole('button', { name: /Nhận phụ trách/ })).not.toBeInTheDocument();
        expect(screen.queryByLabelText('Trạng thái')).not.toBeInTheDocument();
        expect(screen.queryByLabelText('Mức ưu tiên')).not.toBeInTheDocument();
        expect(
            screen.queryByLabelText('Chuyển về trường cùng xử lý'),
        ).not.toBeInTheDocument();
        expect(screen.queryByLabelText('Cần xác minh thêm')).not.toBeInTheDocument();

        expect(screen.getByText(/4 bước hỗ trợ/)).toBeInTheDocument();

        fireEvent.change(screen.getByLabelText('Nhắn tin cho học sinh'), {
            target: { value: 'Nhà trường đã sắp xếp buổi gặp hỗ trợ riêng.' },
        });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi' }));

        await waitFor(() => {
            expect(
                screen.getByText('Nhà trường đã sắp xếp buổi gặp hỗ trợ riêng.'),
            ).toBeInTheDocument();
        });
        expect(screen.getByText('Nhà trường')).toBeInTheDocument();
        expect(calls).toEqual([
            { method: 'GET', url: '/api/school/cases/cas_orange', body: undefined },
            {
                method: 'POST',
                url: '/api/school/cases/cas_orange/messages',
                body: { body: 'Nhà trường đã sắp xếp buổi gặp hỗ trợ riêng.' },
            },
        ]);
    });

    it('prevents mid-flight Case A patch/message responses from corrupting Case B after switching', async () => {
        const storage = new MemoryTokenStorage();
        const detailA: CaseDetail = {
            case: { ...sampleRedCase },
            messages: [
                {
                    id: 'msg_a1',
                    case_id: 'cas_red',
                    sender_role: 'student',
                    body: 'Tin nhắn vụ A',
                    created_at: '2026-12-03T08:16:00Z',
                },
            ],
            attachments: [],
        };
        const detailB: CaseDetail = {
            case: { ...sampleOrangeCase },
            messages: [
                {
                    id: 'msg_b1',
                    case_id: 'cas_orange',
                    sender_role: 'student',
                    body: 'Tin nhắn vụ B',
                    created_at: '2026-12-03T08:30:00Z',
                },
            ],
            attachments: [],
        };

        const patchADeferred = deferred<Response>();
        const msgADeferred = deferred<Response>();
        const detailBDeferred = deferred<Response>();

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_red' && method === 'GET') {
                return jsonResponse(detailA);
            }
            if (url === '/api/counselor/cases/cas_red' && method === 'PATCH') {
                return patchADeferred.promise;
            }
            if (url === '/api/counselor/cases/cas_red/messages' && method === 'POST') {
                return msgADeferred.promise;
            }
            if (url === '/api/counselor/cases/cas_orange' && method === 'GET') {
                return detailBDeferred.promise;
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase, sampleOrangeCase]}
                schools={sampleSchools}
                client={client}
            />,
        );

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByText('KB-RED001'));
        expect(await screen.findByText('Tin nhắn vụ A')).toBeInTheDocument();

        fireEvent.change(screen.getByLabelText('Trạng thái'), {
            target: { value: 'accepted' },
        });
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));

        fireEvent.change(screen.getByLabelText('Nhắn tin cho học sinh'), {
            target: { value: 'Phản hồi gửi vụ A' },
        });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi' }));

        fireEvent.click(within(queueList).getByText('KB-ORG002'));

        expect(screen.getByText('Đang tải chi tiết…')).toBeInTheDocument();
        expect(screen.queryByRole('heading', { name: 'KB-RED001' })).not.toBeInTheDocument();

        detailBDeferred.resolve(jsonResponse(detailB));
        expect(await screen.findByText('Tin nhắn vụ B')).toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'KB-ORG002' })).toBeInTheDocument();

        const chatInputB = screen.getByLabelText('Nhắn tin cho học sinh');
        fireEvent.change(chatInputB, { target: { value: 'Đang soạn cho vụ B' } });

        patchADeferred.resolve(
            jsonResponse({
                ...sampleRedCase,
                status: 'accepted',
                updated_at: '2026-12-03T09:15:00Z',
            }),
        );
        msgADeferred.resolve(
            jsonResponse(
                {
                    id: 'msg_a_late',
                    case_id: 'cas_red',
                    sender_role: 'counselor',
                    body: 'Phản hồi gửi vụ A',
                    created_at: '2026-12-03T09:16:00Z',
                },
                201,
            ),
        );

        await waitFor(() => {
            expect(fetchMock).toHaveBeenCalledTimes(4);
        });

        expect(screen.getByRole('heading', { name: 'KB-ORG002' })).toBeInTheDocument();
        expect(screen.queryByText('Phản hồi gửi vụ A')).not.toBeInTheDocument();
        expect(screen.queryByText('Đã lưu cập nhật.')).not.toBeInTheDocument();
        expect(screen.getByLabelText('Nhắn tin cho học sinh')).toHaveValue('Đang soạn cho vụ B');
        expect(screen.getByLabelText('Trạng thái')).toHaveValue('in_progress');
    });

    it('prevents mid-flight Case A rejections from showing errors on Case B', async () => {
        const storage = new MemoryTokenStorage();
        const detailA: CaseDetail = {
            case: { ...sampleRedCase },
            messages: [],
            attachments: [],
        };
        const detailB: CaseDetail = {
            case: { ...sampleOrangeCase },
            messages: [],
            attachments: [],
        };

        const patchAFail = deferred<Response>();
        const msgAFail = deferred<Response>();

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_red' && method === 'GET') {
                return jsonResponse(detailA);
            }
            if (url === '/api/counselor/cases/cas_red' && method === 'PATCH') {
                return patchAFail.promise;
            }
            if (url === '/api/counselor/cases/cas_red/messages' && method === 'POST') {
                return msgAFail.promise;
            }
            if (url === '/api/counselor/cases/cas_orange' && method === 'GET') {
                return jsonResponse(detailB);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase, sampleOrangeCase]}
                schools={sampleSchools}
                client={client}
            />,
        );

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByText('KB-RED001'));
        fireEvent.change(await screen.findByLabelText('Trạng thái'), {
            target: { value: 'accepted' },
        });
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));
        fireEvent.change(screen.getByLabelText('Nhắn tin cho học sinh'), {
            target: { value: 'Tin nhắn lỗi vụ A' },
        });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi' }));

        fireEvent.click(within(queueList).getByText('KB-ORG002'));
        expect(await screen.findByRole('heading', { name: 'KB-ORG002' })).toBeInTheDocument();

        patchAFail.resolve(jsonResponse({ error: 'server error' }, 500));
        msgAFail.resolve(jsonResponse({ error: 'server error' }, 500));

        await waitFor(() => {
            expect(fetchMock).toHaveBeenCalledTimes(4);
        });

        const caseBDetailPanel = screen.getByRole('region', {
            name: 'Chi tiết vụ việc KB-ORG002',
        });
        expect(within(caseBDetailPanel).queryByRole('alert')).not.toBeInTheDocument();
        const workbenchAlert = screen.getByRole('alert');
        expect(workbenchAlert).toHaveTextContent('KB-RED001');
        fireEvent.click(within(workbenchAlert).getByRole('button', { name: 'Mở lại KB-RED001' }));
        expect(await screen.findByRole('heading', { name: 'KB-RED001' })).toBeInTheDocument();
    });

    it('disables both assign and save triage buttons concurrently during either triage mutation', async () => {
        const storage = new MemoryTokenStorage();
        const assignDeferred = deferred<Response>();
        const saveDeferred = deferred<Response>();
        let patchCount = 0;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_red' && method === 'GET') {
                return jsonResponse({
                    case: { ...sampleRedCase },
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_red' && method === 'PATCH') {
                patchCount += 1;
                return patchCount === 1 ? assignDeferred.promise : saveDeferred.promise;
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase]}
                schools={sampleSchools}
                selectedCaseId="cas_red"
                client={client}
            />,
        );

        const statusSelect = await screen.findByLabelText('Trạng thái');
        fireEvent.change(statusSelect, { target: { value: 'accepted' } });

        const assignButton = screen.getByRole('button', { name: 'Nhận xử lý' });
        const saveButton = screen.getByRole('button', { name: 'Lưu cập nhật' });
        expect(assignButton).toBeEnabled();
        expect(saveButton).toBeEnabled();

        fireEvent.click(assignButton);
        expect(screen.getByRole('button', { name: 'Đang nhận…' })).toBeDisabled();
        expect(screen.getByRole('button', { name: 'Lưu cập nhật' })).toBeDisabled();

        assignDeferred.resolve(jsonResponse({ ...sampleRedCase, assigned_to: 'cou_1' }));
        await waitFor(() => {
            expect(screen.getByRole('button', { name: 'Đang phụ trách' })).toBeDisabled();
            expect(screen.getByRole('button', { name: 'Lưu cập nhật' })).toBeEnabled();
        });

        cleanup();
        patchCount = 0;
        const assignDeferred2 = deferred<Response>();
        const saveDeferred2 = deferred<Response>();
        const secondFetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_red' && method === 'GET') {
                return jsonResponse({
                    case: { ...sampleRedCase },
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_red' && method === 'PATCH') {
                patchCount += 1;
                return patchCount === 1 ? saveDeferred2.promise : assignDeferred2.promise;
            }
            return jsonResponse({}, 404);
        });

        const secondClient = new ApiClient({ fetch: secondFetchMock, storage });
        secondClient.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase]}
                schools={sampleSchools}
                selectedCaseId="cas_red"
                client={secondClient}
            />,
        );

        fireEvent.change(await screen.findByLabelText('Trạng thái'), {
            target: { value: 'accepted' },
        });
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));

        expect(screen.getByRole('button', { name: 'Đang lưu…' })).toBeDisabled();
        expect(screen.getByRole('button', { name: 'Nhận xử lý' })).toBeDisabled();

        saveDeferred2.resolve(jsonResponse({ ...sampleRedCase, status: 'accepted' }));
        await waitFor(() => {
            expect(screen.getByRole('button', { name: 'Nhận xử lý' })).toBeEnabled();
        });
    });

    it('handles clipboard unavailability/rejection without false copy success and distinguishes normal hash-only attachments from sensitive_media', async () => {
        const storage = new MemoryTokenStorage();
        const normalCaseWithHashOnly: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_normal',
            case_code: 'KB-NRM004',
            category: 'cyberbullying',
            lane: 'orange',
        };

        const detailNormal: CaseDetail = {
            case: normalCaseWithHashOnly,
            messages: [],
            attachments: [
                {
                    id: 'att_normal',
                    case_id: 'cas_normal',
                    sha256_hash: 'aaaa1111bbbb2222cccc3333dddd4444eeee5555ffff66667777888899990000',
                    file_path: '',
                    mime_type: 'image/jpeg',
                    metadata_note: 'Ảnh chụp màn hình đoạn chat lớp',
                    created_at: '2026-12-03T08:20:00Z',
                },
            ],
        };

        const fetchMock = vi.fn<typeof fetch>(async () => jsonResponse(detailNormal));
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        Object.defineProperty(navigator, 'clipboard', {
            configurable: true,
            value: undefined,
        });

        const { unmount } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[normalCaseWithHashOnly]}
                schools={sampleSchools}
                selectedCaseId="cas_normal"
                client={client}
            />,
        );

        expect(
            await screen.findByText('Chỉ lưu mã SHA-256 và ghi chú (không có tệp gốc)'),
        ).toBeInTheDocument();
        expect(screen.queryByText(/Chặn tệp nhạy cảm dưới 18 tuổi/)).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Chép mã SHA-256' }));
        expect(screen.queryByText('Đã sao chép')).not.toBeInTheDocument();
        expect(
            await screen.findByText(/Không tự sao chép được/),
        ).toBeInTheDocument();

        const writeTextMock = vi.fn(async () => {});
        Object.defineProperty(navigator, 'clipboard', {
            configurable: true,
            value: { writeText: writeTextMock },
        });

        fireEvent.click(screen.getByRole('button', { name: 'Chép mã SHA-256' }));
        await waitFor(() => {
            expect(writeTextMock).toHaveBeenCalledWith(
                'aaaa1111bbbb2222cccc3333dddd4444eeee5555ffff66667777888899990000',
            );
            expect(screen.getByText('Đã sao chép')).toBeInTheDocument();
        });

        unmount();
    });

    it('renders accessible queue loading status, landmark roles, and manages narrow-viewport focus transitions', async () => {
        const storage = new MemoryTokenStorage();
        const detailDeferred = deferred<Response>();
        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/counselor/cases/cas_red') {
                return detailDeferred.promise;
            }
            return jsonResponse({}, 404);
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        vi.stubGlobal(
            'matchMedia',
            vi.fn().mockImplementation((query: string) => ({
                matches: query === '(max-width: 1120px)',
                media: query,
                onchange: null,
                addListener: vi.fn(),
                removeListener: vi.fn(),
                addEventListener: vi.fn(),
                removeEventListener: vi.fn(),
                dispatchEvent: vi.fn(),
            })),
        );

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[]}
                schools={sampleSchools}
                loading
                client={client}
            />,
        );

        expect(screen.getByRole('region', { name: 'Bộ lọc vụ việc' })).toBeInTheDocument();
        expect(screen.getByRole('search')).toBeInTheDocument();
        expect(screen.getByRole('status')).toHaveTextContent('Đang tải vụ việc…');

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase, sampleOrangeCase]}
                schools={sampleSchools}
                loading={false}
                client={client}
            />,
        );

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        const redQueueButton = within(queueList).getByRole('button', { name: /KB-RED001/ });
        fireEvent.click(redQueueButton);

        const backButton = await screen.findByRole('button', { name: 'Quay lại' });
        await waitFor(() => {
            expect(document.activeElement).toBe(backButton);
        });

        detailDeferred.resolve(
            jsonResponse({
                case: sampleRedCase,
                messages: [],
                attachments: [],
            } satisfies CaseDetail),
        );
        expect(await screen.findByText('Ẩn danh tính')).toBeInTheDocument();
        expect(document.activeElement).toBe(
            screen.getByRole('button', { name: 'Quay lại' }),
        );

        fireEvent.click(screen.getByRole('button', { name: 'Quay lại' }));
        await waitFor(() => {
            const updatedQueue = screen.getByRole('list', { name: 'Danh sách vụ việc' });
            const restoredButton = within(updatedQueue).getByRole('button', { name: /KB-RED001/ });
            expect(document.activeElement).toBe(restoredButton);
        });
    });

    it('aborts stale case detail requests and ignores late resolutions after rapid selection switches', async () => {
        const storage = new MemoryTokenStorage();
        const redDeferred = deferred<Response>();
        let redSignal: AbortSignal | undefined;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/counselor/cases/cas_red') {
                redSignal = init?.signal ?? undefined;
                return redDeferred.promise;
            }
            if (url === '/api/counselor/cases/cas_orange') {
                return jsonResponse({
                    case: sampleOrangeCase,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase, sampleOrangeCase]}
                schools={sampleSchools}
                client={client}
            />,
        );

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByRole('button', { name: /KB-RED001/ }));
        fireEvent.click(within(queueList).getByRole('button', { name: /KB-ORG002/ }));

        expect(await screen.findByRole('heading', { name: 'KB-ORG002' })).toBeInTheDocument();
        expect(redSignal?.aborted).toBe(true);

        redDeferred.resolve(
            jsonResponse({
                case: sampleRedCase,
                messages: [],
                attachments: [],
            } satisfies CaseDetail),
        );
        await new Promise((resolve) => setTimeout(resolve, 15));

        expect(screen.getByRole('heading', { name: 'KB-ORG002' })).toBeInTheDocument();
        expect(screen.queryByRole('heading', { name: 'KB-RED001' })).not.toBeInTheDocument();
    });

    it('renders admin case view in read-only mode without anonymous chat composer', async () => {
        const storage = new MemoryTokenStorage();
        const adminUser: UserProfile = {
            id: 'adm_1',
            username: 'admin.web',
            name: 'Quản trị hệ thống',
            role: 'admin',
            prefs: {},
            status: 'active',
        };
        const escalatedCase: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_adm',
            case_code: 'KB-ADM001',
            escalated_to_school: true,
        };
        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/school/cases/cas_adm') {
                return jsonResponse({
                    case: escalatedCase,
                    messages: [
                        {
                            id: 'msg_1',
                            case_id: 'cas_adm',
                            sender_role: 'school_staff',
                            body: 'Đã liên hệ học sinh',
                            created_at: '2026-12-03T08:30:00Z',
                        },
                    ],
                    attachments: [],
                } satisfies CaseDetail);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(
            <CaseWorkbenchView
                user={adminUser}
                cases={[escalatedCase]}
                schools={sampleSchools}
                selectedCaseId="cas_adm"
                client={client}
            />,
        );

        expect(await screen.findByText('Đã liên hệ học sinh')).toBeInTheDocument();
        expect(screen.getByText(/chỉ xem, không gửi tin nhắn/i)).toBeInTheDocument();
        expect(screen.queryByLabelText('Nhắn tin cho học sinh')).not.toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Gửi' })).not.toBeInTheDocument();
    });

    it('toggles lane filter from KPI cards, applies quick filters with reset, and fills quick replies without auto-sending', async () => {
        const storage = new MemoryTokenStorage();
        const futureSoon = new Date(Date.now() + 10 * 60_000).toISOString();
        const futureNormal = new Date(Date.now() + 10 * 60 * 60_000).toISOString();

        const unassignedUrgentCase: CaseItem = {
            ...sampleRedCase,
            id: 'cas_urgent',
            case_code: 'KB-URG001',
            assigned_to: undefined,
            sla_due_at: futureSoon,
        };
        const assignedNormalCase: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_norm',
            case_code: 'KB-NRM002',
            assigned_to: 'cou_1',
            sla_due_at: futureNormal,
        };

        const messagesSent: string[] = [];
        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_urgent' && method === 'GET') {
                return jsonResponse({
                    case: unassignedUrgentCase,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_urgent/messages' && method === 'POST') {
                const body = JSON.parse(init?.body as string) as { body: string };
                messagesSent.push(body.body);
                return jsonResponse({}, 201);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[unassignedUrgentCase, assignedNormalCase]}
                schools={sampleSchools}
                client={client}
            />,
        );

        const kpiStrip = screen.getByLabelText('Tổng quan theo mức ưu tiên');
        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });

        fireEvent.click(within(kpiStrip).getByRole('button', { name: /Làn Cam/ }));
        expect(within(queueList).getByText('KB-NRM002')).toBeInTheDocument();
        expect(within(queueList).queryByText('KB-URG001')).not.toBeInTheDocument();

        fireEvent.click(within(kpiStrip).getByRole('button', { name: /Làn Cam/ }));
        expect(within(queueList).getByText('KB-URG001')).toBeInTheDocument();
        expect(within(queueList).getByText('KB-NRM002')).toBeInTheDocument();

        const quickFilters = screen.getByRole('group', { name: 'Lọc nhanh' });
        fireEvent.click(within(quickFilters).getByRole('button', { name: /Chưa ai nhận/ }));
        expect(within(queueList).getByText('KB-URG001')).toBeInTheDocument();
        expect(within(queueList).queryByText('KB-NRM002')).not.toBeInTheDocument();

        fireEvent.click(within(quickFilters).getByRole('button', { name: /Sắp hết hạn/ }));
        expect(within(queueList).getByText('KB-URG001')).toBeInTheDocument();

        fireEvent.change(screen.getByLabelText('Lọc theo trạng thái'), {
            target: { value: 'closed' },
        });
        expect(screen.getByText('Không có vụ việc khớp bộ lọc.')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Xóa bộ lọc' }));
        expect(within(screen.getByRole('list', { name: 'Danh sách vụ việc' })).getByText('KB-NRM002')).toBeInTheDocument();

        fireEvent.click(within(screen.getByRole('list', { name: 'Danh sách vụ việc' })).getByText('KB-URG001'));
        const chatInput = (await screen.findByLabelText('Nhắn tin cho học sinh')) as HTMLTextAreaElement;
        const quickReplies = screen.getByRole('group', { name: 'Mẫu tin nhắn nhanh' });
        fireEvent.click(within(quickReplies).getByRole('button', { name: 'Xác nhận tiếp nhận' }));

        expect(chatInput.value).toContain('Thầy/cô đã nhận báo cáo và đang xử lý.');
        expect(messagesSent).toEqual([]);
    });

    it('avoids false positives on non-sensitive "18" metadata notes while honoring sensitive_under_18 flag', async () => {
        const storage = new MemoryTokenStorage();
        const normalCase: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_meta_18',
            case_code: 'KB-META18',
            category: 'cyberbullying',
        };
        const detail: CaseDetail = {
            case: normalCase,
            messages: [],
            attachments: [
                {
                    id: 'att_18h',
                    case_id: 'cas_meta_18',
                    sha256_hash: '1111'.repeat(16),
                    file_path: '',
                    mime_type: 'image/png',
                    metadata_note: 'Ảnh lớp 10A lúc 18h30 với nhóm 18 bạn',
                    created_at: '2026-12-03T08:20:00Z',
                },
                {
                    id: 'att_flag_true',
                    case_id: 'cas_meta_18',
                    sha256_hash: '2222'.repeat(16),
                    file_path: '',
                    mime_type: 'image/jpeg',
                    metadata_note: 'Tệp đính kèm do học sinh báo cáo',
                    sensitive_under_18: true,
                    created_at: '2026-12-03T08:21:00Z',
                },
            ],
        };

        const redNoSensitive: CaseItem = {
            ...sampleRedCase,
            id: 'cas_suppressed',
            case_code: 'KB-SUPP',
            category: 'sensitive_media',
        };
        const detailSuppressed: CaseDetail = {
            case: redNoSensitive,
            messages: [],
            attachments: [
                {
                    id: 'att_supp',
                    case_id: 'cas_suppressed',
                    sha256_hash: '3333'.repeat(16),
                    file_path: '',
                    mime_type: 'image/png',
                    metadata_note: 'Ghi chú minh họa',
                    sensitive_under_18: false,
                    created_at: '2026-12-03T08:22:00Z',
                },
            ],
        };

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/counselor/cases/cas_meta_18') {
                return jsonResponse(detail);
            }
            if (url === '/api/counselor/cases/cas_suppressed') {
                return jsonResponse(detailSuppressed);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[normalCase, redNoSensitive]}
                schools={sampleSchools}
                selectedCaseId="cas_meta_18"
                client={client}
            />,
        );

        expect(
            await screen.findByText('Chỉ lưu mã SHA-256 và ghi chú (không có tệp gốc)'),
        ).toBeInTheDocument();
        expect(screen.getAllByText(/Chặn tệp nhạy cảm dưới 18 tuổi/)).toHaveLength(1);

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[normalCase, redNoSensitive]}
                schools={sampleSchools}
                selectedCaseId="cas_suppressed"
                client={client}
            />,
        );

        expect(
            await screen.findByText('Chỉ lưu mã SHA-256 và ghi chú (không có tệp gốc)'),
        ).toBeInTheDocument();
        expect(screen.queryByText(/Chặn tệp nhạy cảm dưới 18 tuổi/)).not.toBeInTheDocument();
    });

    it('clears stale triage drafts across rapid Case A (unsaved edits) -> Case B (loading) -> Case A switches', async () => {
        const storage = new MemoryTokenStorage();
        const detailA: CaseDetail = {
            case: { ...sampleRedCase, status: 'new', resolution_note: '' },
            messages: [],
            attachments: [],
        };
        const detailBDeferred = deferred<Response>();

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/counselor/cases/cas_red') {
                return jsonResponse(detailA);
            }
            if (url === '/api/counselor/cases/cas_orange') {
                return detailBDeferred.promise;
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase, sampleOrangeCase]}
                schools={sampleSchools}
                client={client}
            />,
        );

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByRole('button', { name: /KB-RED001/ }));

        const statusSelectA = (await screen.findByLabelText(
            'Trạng thái',
        )) as HTMLSelectElement;
        fireEvent.change(statusSelectA, { target: { value: 'closed' } });
        fireEvent.change(screen.getByLabelText(/Kết quả xử lý/), {
            target: { value: 'Bản nháp cũ chưa lưu của vụ A' },
        });
        expect(statusSelectA.value).toBe('closed');

        fireEvent.click(within(queueList).getByRole('button', { name: /KB-ORG002/ }));
        expect(screen.getByText('Đang tải chi tiết…')).toBeInTheDocument();

        fireEvent.click(within(queueList).getByRole('button', { name: /KB-RED001/ }));

        const statusSelectAReloaded = (await screen.findByLabelText(
            'Trạng thái',
        )) as HTMLSelectElement;
        expect(statusSelectAReloaded.value).toBe('new');
        expect(
            (screen.getByLabelText(/Kết quả xử lý/) as HTMLTextAreaElement).value,
        ).toBe('');
    });

    it('toggles lane filter chips, sends flagged_unreliable patch, handles 409/429 errors with reload button, isolates chat scroll, and respects reduced motion', async () => {
        const storage = new MemoryTokenStorage();
        const otherAssignedCase: CaseItem = {
            ...sampleRedCase,
            id: 'cas_other',
            case_code: 'KB-OTH001',
            assigned_to: 'cou_other_99',
            assigned_to_name: 'Thầy Minh',
        };
        const patchesSent: unknown[] = [];
        let patchMode: '409' | '429' | 'ok' = '409';
        let detailFetches = 0;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_other' && method === 'GET') {
                detailFetches += 1;
                return jsonResponse({
                    case: otherAssignedCase,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_other' && method === 'PATCH') {
                const body = JSON.parse(init?.body as string);
                patchesSent.push(body);
                if (patchMode === '409') {
                    return jsonResponse({ error: 'conflict' }, 409);
                }
                if (patchMode === '429') {
                    return jsonResponse({ error: 'rate limit' }, 429);
                }
                return jsonResponse({ ...otherAssignedCase, ...body });
            }
            if (url === '/api/counselor/cases/cas_other/messages' && method === 'POST') {
                return jsonResponse({ error: 'rate limit' }, 429);
            }
            return jsonResponse({}, 404);
        });

        vi.stubGlobal(
            'matchMedia',
            vi.fn().mockImplementation((query: string) => ({
                matches: query === '(prefers-reduced-motion: reduce)',
                media: query,
                onchange: null,
                addListener: vi.fn(),
                removeListener: vi.fn(),
                addEventListener: vi.fn(),
                removeEventListener: vi.fn(),
                dispatchEvent: vi.fn(),
            })),
        );
        const scrollIntoViewMock = vi.fn();
        Element.prototype.scrollIntoView = scrollIntoViewMock;

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[otherAssignedCase, sampleOrangeCase]}
                schools={sampleSchools}
                client={client}
            />,
        );

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        const laneGroup = screen.getByRole('group', { name: 'Tổng quan theo mức ưu tiên' });
        const redChip = within(laneGroup).getByRole('button', { name: /Làn Đỏ/ });

        fireEvent.click(redChip);
        expect(within(queueList).queryByText('KB-ORG002')).not.toBeInTheDocument();
        fireEvent.click(redChip);
        expect(within(queueList).getByText('KB-ORG002')).toBeInTheDocument();

        fireEvent.click(within(queueList).getByText('KB-OTH001'));
        expect(await screen.findByText('Thầy Minh')).toBeInTheDocument();

        const chatCol = document.querySelector('.case-detail-chat-col');
        expect(chatCol).toHaveAttribute('data-scroll-contain');

        fireEvent.click(screen.getByRole('button', { name: /^Nhắn tin \(/ }));
        expect(scrollIntoViewMock).toHaveBeenCalledWith({ behavior: 'auto', block: 'start' });

        const unreliableCheckbox = screen.getByLabelText('Cần xác minh thêm');
        fireEvent.click(unreliableCheckbox);
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));

        const conflictAlert = await screen.findByRole('alert');
        expect(conflictAlert).toHaveTextContent('Dữ liệu vừa thay đổi. Tải lại trang.');
        const reloadBtn = within(conflictAlert).getByRole('button', { name: 'Tải lại' });
        fireEvent.click(reloadBtn);
        await waitFor(() => expect(detailFetches).toBe(2));

        expect(screen.queryByText('Dữ liệu vừa thay đổi. Tải lại trang.')).not.toBeInTheDocument();
        expect(screen.getByLabelText('Cần xác minh thêm')).not.toBeChecked();

        fireEvent.click(screen.getByLabelText('Cần xác minh thêm'));
        patchMode = '429';
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));
        expect(await screen.findByRole('alert')).toHaveTextContent('Thao tác quá nhanh');

        fireEvent.click(screen.getByLabelText('Cần xác minh thêm'));
        expect(screen.queryByText(/Thao tác quá nhanh/)).not.toBeInTheDocument();

        fireEvent.click(screen.getByLabelText('Cần xác minh thêm'));
        patchMode = 'ok';
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));
        await waitFor(() => {
            expect(patchesSent[patchesSent.length - 1]).toEqual({ flagged_unreliable: true });
        });

        const chatInput = screen.getByLabelText('Nhắn tin cho học sinh') as HTMLTextAreaElement;
        fireEvent.change(chatInput, { target: { value: 'Tin nhắn cần thử lại' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi' }));
        expect(await screen.findByText(/Thao tác quá nhanh/)).toBeInTheDocument();
        expect(chatInput.value).toBe('Tin nhắn cần thử lại');
    });

    it('syncs untouched status on in-place server refresh without losing unsaved lane edits', async () => {
        const storage = new MemoryTokenStorage();
        const patchesSent: Array<Record<string, unknown>> = [];
        let currentCase: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_sync',
            case_code: 'KB-SYN001',
            status: 'new',
            lane: 'orange',
            assigned_to: undefined,
        };

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_sync' && method === 'GET') {
                return jsonResponse({
                    case: { ...currentCase },
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_sync' && method === 'PATCH') {
                const body = JSON.parse(init?.body as string) as Record<string, unknown>;
                patchesSent.push(body);
                currentCase = {
                    ...currentCase,
                    ...(typeof body.status === 'string' ? { status: body.status as CaseStatus } : {}),
                    ...(typeof body.lane === 'string' ? { lane: body.lane as CaseLane } : {}),
                    updated_at: '2026-12-03T10:05:00Z',
                };
                return jsonResponse(currentCase);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[currentCase]}
                schools={sampleSchools}
                selectedCaseId="cas_sync"
                sseResyncNonce={0}
                client={client}
            />,
        );

        const statusSelect = (await screen.findByLabelText(
            'Trạng thái',
        )) as HTMLSelectElement;
        const laneSelect = screen.getByLabelText('Mức ưu tiên') as HTMLSelectElement;
        expect(statusSelect.value).toBe('new');
        expect(laneSelect.value).toBe('orange');

        fireEvent.change(laneSelect, { target: { value: 'red' } });
        const laneReasonInput = screen.getByLabelText(/Lý do đổi mức ưu tiên/) as HTMLInputElement;
        fireEvent.change(laneReasonInput, { target: { value: 'Nâng làn khẩn cấp' } });

        currentCase = {
            ...currentCase,
            status: 'accepted',
            updated_at: '2026-12-03T10:02:00Z',
        };
        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[currentCase]}
                schools={sampleSchools}
                selectedCaseId="cas_sync"
                sseResyncNonce={1}
                client={client}
            />,
        );

        await waitFor(() => {
            expect(statusSelect.value).toBe('accepted');
        });
        expect(laneSelect.value).toBe('red');
        expect((screen.getByLabelText(/Lý do đổi mức ưu tiên/) as HTMLInputElement).value).toBe(
            'Nâng làn khẩn cấp',
        );

        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));
        await waitFor(() => {
            expect(patchesSent).toHaveLength(1);
        });
        expect(patchesSent[0]).toEqual({
            lane: 'red',
            lane_reason: 'Nâng làn khẩn cấp',
        });
        expect(patchesSent[0].status).toBeUndefined();
    });

    it('clears 409 conflict banner and syncs drafts to reloaded server status on "Tải lại hồ sơ"', async () => {
        const storage = new MemoryTokenStorage();
        let detailFetchCount = 0;
        const serverCaseInitial: CaseItem = {
            ...sampleRedCase,
            id: 'cas_409',
            case_code: 'KB-409RELOAD',
            status: 'new',
            lane: 'red',
        };
        const serverCaseReloaded: CaseItem = {
            ...serverCaseInitial,
            status: 'in_progress',
            updated_at: '2026-12-03T10:15:00Z',
        };

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_409' && method === 'GET') {
                detailFetchCount += 1;
                return jsonResponse({
                    case: detailFetchCount === 1 ? serverCaseInitial : serverCaseReloaded,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_409' && method === 'PATCH') {
                return jsonResponse({ error: 'conflict' }, 409);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[serverCaseInitial]}
                schools={sampleSchools}
                selectedCaseId="cas_409"
                client={client}
            />,
        );

        const statusSelect = (await screen.findByLabelText(
            'Trạng thái',
        )) as HTMLSelectElement;
        fireEvent.change(statusSelect, { target: { value: 'accepted' } });
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));

        const conflictAlert = await screen.findByRole('alert');
        expect(conflictAlert).toHaveTextContent('Dữ liệu vừa thay đổi. Tải lại trang.');

        fireEvent.click(within(conflictAlert).getByRole('button', { name: 'Tải lại' }));

        await waitFor(() => {
            expect(detailFetchCount).toBe(2);
            expect(statusSelect.value).toBe('in_progress');
        });
        expect(
            screen.queryByText('Dữ liệu vừa thay đổi. Tải lại trang.'),
        ).not.toBeInTheDocument();
    });

    it('formats occurred_at ISO and date-only timestamps while preserving legacy text fallback', async () => {
        const storage = new MemoryTokenStorage();
        const isoCase: CaseItem = {
            ...sampleRedCase,
            id: 'cas_occ_iso',
            case_code: 'KB-OCC1',
            occurred_at: '2026-12-04T09:00:00+07:00',
        };
        const dateOnlyCase: CaseItem = {
            ...sampleRedCase,
            id: 'cas_occ_date',
            case_code: 'KB-OCC2',
            occurred_at: '2026-11-15',
        };
        const legacyNoteCase: CaseItem = {
            ...sampleRedCase,
            id: 'cas_occ_legacy',
            case_code: 'KB-OCC3',
            occurred_at: 'Sáng nay giờ ra chơi',
        };
        const detailById = new Map<string, CaseItem>([
            [isoCase.id, isoCase],
            [dateOnlyCase.id, dateOnlyCase],
            [legacyNoteCase.id, legacyNoteCase],
        ]);

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            const id = url.split('/').pop() ?? '';
            const found = detailById.get(id);
            if (!found) {
                return jsonResponse({}, 404);
            }
            return jsonResponse({
                case: found,
                messages: [],
                attachments: [],
            } satisfies CaseDetail);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[isoCase, dateOnlyCase, legacyNoteCase]}
                schools={sampleSchools}
                client={client}
            />,
        );

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByRole('button', { name: /KB-OCC1/ }));

        const occurredTerm = await screen.findByText('Thời gian xảy ra');
        expect(occurredTerm.parentElement).toHaveTextContent(
            formatDateTimeVI('2026-12-04T09:00:00+07:00'),
        );
        expect(occurredTerm.parentElement).not.toHaveTextContent('2026-12-04T09:00:00+07:00');

        fireEvent.click(within(queueList).getByRole('button', { name: /KB-OCC2/ }));
        await waitFor(() => {
            expect(screen.getByText('Thời gian xảy ra').parentElement).toHaveTextContent('15/11/2026');
        });

        fireEvent.click(within(queueList).getByRole('button', { name: /KB-OCC3/ }));
        await waitFor(() => {
            expect(screen.getByText('Thời gian xảy ra').parentElement).toHaveTextContent(
                'Sáng nay giờ ra chơi',
            );
        });
    });

    it('falls back to user.school_name for school_staff when schools list is empty', async () => {
        const storage = new MemoryTokenStorage();
        const staffWithSchoolName: UserProfile = {
            ...schoolStaffUser,
            school_id: 'sch_1',
            school_name: 'THPT Nguyễn Du',
        };
        const escalatedCase: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_staff_school',
            case_code: 'KB-STFSCH',
            school_id: 'sch_1',
            escalated_to_school: true,
        };

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/school/cases/cas_staff_school') {
                return jsonResponse({
                    case: escalatedCase,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('stf_tok');

        render(
            <CaseWorkbenchView
                user={staffWithSchoolName}
                cases={[escalatedCase]}
                schools={[]}
                selectedCaseId={escalatedCase.id}
                client={client}
            />,
        );

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        expect(within(queueList).getByText('THPT Nguyễn Du')).toBeInTheDocument();

        const schoolTerm = await screen.findByText('Trường');
        expect(schoolTerm.parentElement).toHaveTextContent('THPT Nguyễn Du (sch_1)');
    });

    it('enforces >= 44px mobile touch targets on .input, .select, and .textarea under <= 960px media query', () => {
        const cssPath = resolve(process.cwd(), 'src/styles/primitives.css');
        const globalCSS = readFileSync(cssPath, 'utf8');
        const mobileBlockMatch = /@media\s*\(max-width:\s*960px\)\s*\{([\s\S]*?\n\})/.exec(globalCSS);
        expect(mobileBlockMatch).not.toBeNull();
        const mobileBlock = mobileBlockMatch?.[1] ?? '';

        const touchRuleMatch = /([^{}]*)\{\s*min-height:\s*44px;\s*\}/.exec(mobileBlock);
        expect(touchRuleMatch).not.toBeNull();
        const selectors = touchRuleMatch?.[1] ?? '';

        expect(selectors).toContain('.input');
        expect(selectors).toContain('.select');
        expect(selectors).toContain('.textarea');
        expect(selectors).toContain('.btn');
    });

    it('supports top-priority empty-state CTA, inline filter reset, queue keyboard navigation, lifecycle stepper, and Ctrl+Enter chat send', async () => {
        const storage = new MemoryTokenStorage();
        const detailCalls: string[] = [];
        const sentMessages: string[] = [];

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_red' && method === 'GET') {
                detailCalls.push(url);
                return jsonResponse({
                    case: sampleRedCase,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_red/messages' && method === 'POST') {
                const body = JSON.parse(String(init?.body)) as { body: string };
                sentMessages.push(body.body);
                return jsonResponse(
                    {
                        id: 'msg_ctrl_enter',
                        case_id: 'cas_red',
                        sender_role: 'counselor',
                        body: body.body,
                        created_at: '2026-12-03T09:05:00Z',
                    } satisfies CaseMessage,
                    201,
                );
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleOrangeCase, sampleRedCase]}
                schools={sampleSchools}
                client={client}
            />,
        );

        expect(detailCalls).toEqual([]);

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        const queueButtons = within(queueList).getAllByRole('button');
        queueButtons[0].focus();
        fireEvent.keyDown(queueButtons[0], { key: 'ArrowDown' });
        expect(document.activeElement).toBe(queueButtons[1]);
        fireEvent.keyDown(queueButtons[1], { key: 'ArrowUp' });
        expect(document.activeElement).toBe(queueButtons[0]);

        fireEvent.change(screen.getByLabelText('Tìm kiếm vụ việc'), { target: { value: 'KB-RED001' } });
        expect(within(queueList).queryByText('KB-ORG002')).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Đặt lại' }));
        expect(within(queueList).getByText('KB-ORG002')).toBeInTheDocument();

        fireEvent.change(screen.getByLabelText('Tìm kiếm vụ việc'), { target: { value: 'KHONG_KHOP' } });
        expect(screen.queryByRole('button', { name: 'Mở vụ việc ưu tiên nhất' })).not.toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Xóa bộ lọc' }));
        const restoredQueueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        expect(within(restoredQueueList).getByText('KB-ORG002')).toBeInTheDocument();

        expect(formatCooldownErrorMessage('Vui lòng thử lại sau 12 giây.', 12)).toBe(
            'Vui lòng thử lại sau 12 giây.',
        );
        expect(formatCooldownErrorMessage('Vui lòng chờ 15 giây.', 8)).toBe(
            'Vui lòng chờ 8 giây.',
        );

        fireEvent.click(screen.getByRole('button', { name: 'Mở vụ việc ưu tiên nhất' }));
        expect(await screen.findByRole('heading', { name: 'KB-RED001' })).toBeInTheDocument();
        expect(detailCalls).toEqual(['/api/counselor/cases/cas_red']);

        const stepper = screen.getByRole('list', { name: 'Tiến độ xử lý' });
        expect(within(stepper).getByText('Mới')).toBeInTheDocument();
        expect(within(stepper).getByText('Đã đóng')).toBeInTheDocument();

        const chatInput = screen.getByLabelText('Nhắn tin cho học sinh');
        fireEvent.change(chatInput, { target: { value: 'Tin nhắn gửi nhanh bằng phím tắt' } });
        fireEvent.keyDown(chatInput, { key: 'Enter', ctrlKey: true });

        await waitFor(() => {
            expect(sentMessages).toEqual(['Tin nhắn gửi nhanh bằng phím tắt']);
            expect(screen.getByText('Tin nhắn gửi nhanh bằng phím tắt')).toBeInTheDocument();
        });
    });

    it('orders active cases ahead of closed cases even when closed case is red with older SLA', () => {
        const closedRed: CaseItem = {
            ...sampleRedCase,
            id: 'cas_red_closed',
            case_code: 'KB-REDOLD',
            status: 'closed',
            sla_due_at: '2026-12-01T01:00:00Z',
            closed_at: '2026-12-01T02:00:00Z',
        };
        const sorted = sortCasesByPriority([
            closedRed,
            sampleClosedCase,
            sampleOrangeCase,
            sampleRedCase,
        ]);
        expect(sorted.map((item) => item.id)).toEqual([
            'cas_red',
            'cas_orange',
            'cas_red_closed',
            'cas_closed',
        ]);
    });

    it('schedules SLA ticks adaptively and skips timers when no open SLA exists or tab is hidden', () => {
        vi.useFakeTimers();
        const baseNow = Date.parse('2026-12-03T10:00:00Z');
        vi.setSystemTime(baseNow);
        const setTimeoutSpy = vi.spyOn(window, 'setTimeout');

        const originalHidden = Object.getOwnPropertyDescriptor(document, 'hidden');
        let isHidden = false;
        Object.defineProperty(document, 'hidden', {
            configurable: true,
            get: () => isHidden,
        });

        try {
            const { rerender } = render(
                <CaseWorkbenchView
                    user={counselorUser}
                    cases={[sampleClosedCase]}
                    schools={sampleSchools}
                />,
            );
            expect(setTimeoutSpy).not.toHaveBeenCalled();

            const farFutureCase: CaseItem = {
                ...sampleOrangeCase,
                id: 'cas_far',
                sla_due_at: new Date(baseNow + 48 * 60 * 60_000).toISOString(),
            };
            rerender(
                <CaseWorkbenchView
                    user={counselorUser}
                    cases={[farFutureCase]}
                    schools={sampleSchools}
                />,
            );
            expect(setTimeoutSpy).toHaveBeenLastCalledWith(expect.any(Function), 300_000);

            const urgentCase: CaseItem = {
                ...sampleRedCase,
                id: 'cas_soon',
                sla_due_at: new Date(baseNow + 10 * 60_000).toISOString(),
            };
            rerender(
                <CaseWorkbenchView
                    user={counselorUser}
                    cases={[farFutureCase, urgentCase]}
                    schools={sampleSchools}
                />,
            );
            expect(setTimeoutSpy).toHaveBeenLastCalledWith(expect.any(Function), 30_000);

            const callsBeforeHide = setTimeoutSpy.mock.calls.length;
            isHidden = true;
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
                vi.advanceTimersByTime(120_000);
            });
            expect(setTimeoutSpy.mock.calls.length).toBe(callsBeforeHide);

            isHidden = false;
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
            });
            expect(setTimeoutSpy.mock.calls.length).toBe(callsBeforeHide + 1);
        } finally {
            if (originalHidden) {
                Object.defineProperty(document, 'hidden', originalHidden);
            } else {
                Reflect.deleteProperty(document, 'hidden');
            }
        }
    });

    it('clears stale detail on 404 reload, shows friendly closed-case chat error, disables admin restorative steps, and avoids red KPI attention for closed cases', async () => {
        const storage = new MemoryTokenStorage();
        let detailFetches = 0;

        const closedRedCase: CaseItem = {
            ...sampleRedCase,
            id: 'cas_closed_red',
            case_code: 'KB-CLSRD',
            status: 'closed',
            resolution_note: 'Đã xử lý xong',
            closed_at: '2026-12-03T09:00:00Z',
        };

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_orange' && method === 'GET') {
                detailFetches += 1;
                if (detailFetches === 1) {
                    return jsonResponse({
                        case: sampleOrangeCase,
                        messages: [],
                        attachments: [],
                    } satisfies CaseDetail);
                }
                return jsonResponse({ error: 'not found' }, 404);
            }
            if (url === '/api/counselor/cases/cas_orange/messages' && method === 'POST') {
                return jsonResponse({ error: 'invalid status transition' }, 400);
            }
            if (url === '/api/school/cases/cas_orange' && method === 'GET') {
                return jsonResponse({
                    case: sampleOrangeCase,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[closedRedCase, sampleOrangeCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                sseResyncNonce={0}
                client={client}
            />,
        );

        const kpiStrip = screen.getByLabelText('Tổng quan theo mức ưu tiên');
        const redKpiButton = within(kpiStrip).getByRole('button', { name: /Làn Đỏ/ });
        expect(redKpiButton).not.toHaveClass('kpi-stat--attention');

        fireEvent.change(screen.getByLabelText('Tìm kiếm vụ việc'), {
            target: { value: 'Bắt nạt trên mạng' },
        });
        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        expect(within(queueList).getByText('KB-ORG002')).toBeInTheDocument();
        expect(within(queueList).queryByText('KB-CLSRD')).not.toBeInTheDocument();

        const chatInput = await screen.findByLabelText('Nhắn tin cho học sinh');
        fireEvent.change(chatInput, { target: { value: 'Thử gửi sau khi đóng' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi' }));
        expect(
            await screen.findByText('Vụ việc đã đóng, không thể gửi thêm tin nhắn.'),
        ).toBeInTheDocument();

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[closedRedCase, sampleOrangeCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                sseResyncNonce={1}
                client={client}
            />,
        );

        await waitFor(() => {
            expect(screen.queryByRole('heading', { name: 'KB-ORG002' })).not.toBeInTheDocument();
            expect(screen.getByRole('alert')).toHaveTextContent('Không tìm thấy dữ liệu.');
        });

        const adminUser: UserProfile = {
            id: 'adm_1',
            username: 'admin.web',
            name: 'Quản trị',
            role: 'admin',
            prefs: {},
            status: 'active',
        };
        rerender(
            <CaseWorkbenchView
                user={adminUser}
                cases={[sampleOrangeCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                sseResyncNonce={2}
                client={client}
            />,
        );

        expect(await screen.findByText('Chỉ tham khảo')).toBeInTheDocument();
        expect(screen.getByText('Gặp bạn bị hại')).toBeInTheDocument();
        expect(screen.queryByText('0/4 bước')).not.toBeInTheDocument();
        expect(screen.queryByRole('checkbox', { name: /Gặp bạn bị hại/ })).not.toBeInTheDocument();
    });

    it('syncs drafts on remote closure, resets stale drafts on reload with ETag bypass, and ignores repeated Ctrl+Enter chat submits', async () => {
        const storage = new MemoryTokenStorage();
        let detailFetches = 0;
        let sentCount = 0;
        const ifNoneMatches: Array<string | null> = [];
        let currentCase: CaseItem = { ...sampleOrangeCase };

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            const headers = new Headers(init?.headers);
            if (url === '/api/counselor/cases/cas_orange' && method === 'GET') {
                detailFetches += 1;
                ifNoneMatches.push(headers.get('If-None-Match'));
                return new Response(
                    JSON.stringify({
                        case: currentCase,
                        messages: [],
                        attachments: [],
                    } satisfies CaseDetail),
                    {
                        status: 200,
                        headers: {
                            'Content-Type': 'application/json',
                            ETag: '"case-v1"',
                        },
                    },
                );
            }
            if (url === '/api/counselor/cases/cas_orange' && method === 'PATCH') {
                return jsonResponse({ error: 'conflict' }, 409);
            }
            if (url === '/api/counselor/cases/cas_orange/messages' && method === 'POST') {
                sentCount += 1;
                return jsonResponse(
                    {
                        id: `msg_r_${sentCount}`,
                        case_id: 'cas_orange',
                        sender_role: 'counselor',
                        body: 'Tin nhắn',
                        created_at: '2026-12-03T09:30:00Z',
                    } satisfies CaseMessage,
                    201,
                );
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[currentCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                sseResyncNonce={0}
                client={client}
            />,
        );

        const resolutionInput = (await screen.findByLabelText(/Kết quả xử lý/)) as HTMLTextAreaElement;
        fireEvent.change(resolutionInput, { target: { value: 'Nháp chưa lưu' } });
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));

        const alert = await screen.findByRole('alert');
        fireEvent.click(within(alert).getByRole('button', { name: 'Tải lại' }));

        await waitFor(() => {
            expect(detailFetches).toBe(2);
            expect(resolutionInput.value).toBe('');
        });
        expect(ifNoneMatches[1]).toBeNull();

        const chatInput = screen.getByLabelText('Nhắn tin cho học sinh');
        fireEvent.change(chatInput, { target: { value: 'Tin nhắn' } });
        fireEvent.keyDown(chatInput, { key: 'Enter', ctrlKey: true, repeat: true });
        expect(sentCount).toBe(0);

        fireEvent.change(resolutionInput, { target: { value: 'Bản nháp trước khi đóng từ xa' } });
        currentCase = {
            ...currentCase,
            status: 'closed',
            resolution_note: 'Đã đóng bởi tư vấn viên khác',
            updated_at: '2026-12-03T10:30:00Z',
        };
        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[currentCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                sseResyncNonce={1}
                client={client}
            />,
        );

        await waitFor(() => {
            expect(resolutionInput).toBeDisabled();
            expect(resolutionInput.value).toBe('Đã đóng bởi tư vấn viên khác');
        });
    });

    it('paginates additional counselor cases via after_id keyset cursor beyond 200 items', async () => {
        const storage = new MemoryTokenStorage();
        const firstPage: CaseItem[] = Array.from({ length: 200 }, (_, index) => ({
            ...sampleOrangeCase,
            id: `cas_page1_${index}`,
            case_code: `KB-${String(index + 1).padStart(4, '0')}`,
            created_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
            updated_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
        }));
        const secondPageCase: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_page2_0',
            case_code: 'KB-9999',
        };
        const requests: string[] = [];

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            requests.push(url);
            if (url.startsWith('/api/counselor/cases?')) {
                return jsonResponse([secondPageCase]);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={firstPage}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={client}
            />,
        );

        const loadMoreButton = screen.getByText('Tải thêm vụ việc', { selector: 'button' });
        fireEvent.click(loadMoreButton);

        expect(await screen.findByText('KB-9999')).toBeInTheDocument();
        expect(requests).toContain(
            '/api/counselor/cases?school_id=sch_1&limit=200&after_id=cas_page1_199',
        );
        expect(
            screen.queryByText('Tải thêm vụ việc', { selector: 'button' }),
        ).not.toBeInTheDocument();
    }, 15_000);

    it('delivers onCaseUpdated to parent when switching cases or unmounting before assign or triage patches resolve', async () => {
        const storage = new MemoryTokenStorage();
        const unassignedCase: CaseItem = {
            ...sampleOrangeCase,
            assigned_to: undefined,
            assigned_to_name: undefined,
        };
        let resolveAssign!: (value: Response) => void;
        const assignPromise = new Promise<Response>((resolve) => {
            resolveAssign = resolve;
        });
        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_orange' && method === 'GET') {
                return jsonResponse({
                    case: unassignedCase,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_red' && method === 'GET') {
                return jsonResponse({
                    case: sampleRedCase,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_orange' && method === 'PATCH') {
                return assignPromise;
            }
            return jsonResponse({}, 404);
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');
        const onCaseUpdated = vi.fn();

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase, unassignedCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                onCaseUpdated={onCaseUpdated}
                client={client}
            />,
        );

        fireEvent.click(await screen.findByRole('button', { name: 'Nhận xử lý' }));
        await waitFor(() => {
            expect(fetchMock).toHaveBeenCalledWith(
                '/api/counselor/cases/cas_orange',
                expect.objectContaining({ method: 'PATCH' }),
            );
        });

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase, unassignedCase]}
                schools={sampleSchools}
                selectedCaseId="cas_red"
                onCaseUpdated={onCaseUpdated}
                client={client}
            />,
        );
        expect(await screen.findByRole('region', { name: 'Chi tiết vụ việc KB-RED001' })).toBeInTheDocument();

        const assignedCase: CaseItem = {
            ...unassignedCase,
            assigned_to: counselorUser.id,
            assigned_to_name: counselorUser.name,
        };
        resolveAssign(jsonResponse(assignedCase));

        await waitFor(() => {
            expect(onCaseUpdated).toHaveBeenCalledWith(assignedCase);
        });
        expect(screen.getByRole('region', { name: 'Chi tiết vụ việc KB-RED001' })).toBeInTheDocument();
    });

    it('avoids closed tail cursor skipping open cases and preserves page 2+ edits across page-1 refreshes', async () => {
        const storage = new MemoryTokenStorage();
        const firstPage: CaseItem[] = Array.from({ length: 200 }, (_, index) => ({
            ...sampleOrangeCase,
            id: `cas_page1_${index}`,
            case_code: `KB-${String(index + 1).padStart(4, '0')}`,
            assigned_to: undefined,
            assigned_to_name: undefined,
            created_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
            updated_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
        }));
        const secondPageCase: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_page2_0',
            case_code: 'KB-0201',
            assigned_to: undefined,
            assigned_to_name: undefined,
            created_at: '2026-12-03T09:00:00Z',
            updated_at: '2026-12-03T09:00:00Z',
        };
        const requests: string[] = [];
        let currentPage1 = firstPage;
        let closedTailCase: CaseItem = {
            ...firstPage[199],
            status: 'closed',
            resolution_note: 'Đã hỗ trợ xong',
            updated_at: '2026-12-03T10:00:00Z',
        };
        let assignedPage2Case: CaseItem = {
            ...secondPageCase,
            assigned_to: counselorUser.id,
            assigned_to_name: counselorUser.name,
            updated_at: '2026-12-03T10:05:00Z',
        };

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            requests.push(url);
            if (url === '/api/counselor/cases/cas_page1_199' && method === 'GET') {
                return jsonResponse({ case: firstPage[199], messages: [], attachments: [] } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_page1_199' && method === 'PATCH') {
                return jsonResponse(closedTailCase);
            }
            if (url.startsWith('/api/counselor/cases?')) {
                return jsonResponse([secondPageCase]);
            }
            if (url === '/api/counselor/cases/cas_page2_0' && method === 'GET') {
                return jsonResponse({ case: secondPageCase, messages: [], attachments: [] } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_page2_0' && method === 'PATCH') {
                return jsonResponse(assignedPage2Case);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={currentPage1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                selectedCaseId="cas_page1_199"
                onCaseUpdated={(updated) => {
                    const exists = currentPage1.some((item) => item.id === updated.id);
                    currentPage1 = exists
                        ? currentPage1.map((item) => (item.id === updated.id ? updated : item))
                        : [updated, ...currentPage1];
                }}
                client={client}
            />,
        );

        const actionsHeading = await screen.findByText('Xử lý vụ việc');
        const actionsSection = actionsHeading.closest('section') as HTMLElement;

        fireEvent.change(within(actionsSection).getByLabelText('Trạng thái'), {
            target: { value: 'closed' },
        });
        fireEvent.change(within(actionsSection).getByLabelText(/Kết quả xử lý/), {
            target: { value: 'Đã hỗ trợ xong' },
        });
        fireEvent.click(within(actionsSection).getByText('Lưu cập nhật'));
        expect(await screen.findByText('Đã lưu cập nhật.')).toBeInTheDocument();

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={currentPage1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                selectedCaseId={null}
                client={client}
            />,
        );

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        expect(await screen.findByText('KB-0201')).toBeInTheDocument();
        expect(requests).toContain(
            '/api/counselor/cases?school_id=sch_1&limit=200&after_id=cas_page1_198',
        );

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={currentPage1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                selectedCaseId="cas_page2_0"
                client={client}
            />,
        );

        fireEvent.click(await screen.findByText('Nhận xử lý'));
        expect(await screen.findByText('Đã nhận xử lý.')).toBeInTheDocument();

        const refreshedPage1 = firstPage.map((item) => ({ ...item }));
        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={refreshedPage1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                selectedCaseId={null}
                client={client}
            />,
        );

        const page2Row = screen.getByText('KB-0201').closest('button') as HTMLElement;
        expect(within(page2Row).getByText('Của bạn')).toBeInTheDocument();
    }, 15_000);

    it('prunes batched deleted extraCases, re-enables Load More when page-1 tail shifts, resets pagination on queueResetNonce, and avoids SLA timer churn', async () => {
        const storage = new MemoryTokenStorage();
        const firstPage: CaseItem[] = Array.from({ length: 200 }, (_, index) => ({
            ...sampleOrangeCase,
            id: `cas_p1_${index}`,
            case_code: `KB-${String(index + 1).padStart(4, '0')}`,
            sla_due_at: '2026-12-03T10:10:00Z',
            created_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
            updated_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
        }));
        const page2GhostA: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_p2_ghost_a',
            case_code: 'KB-GHOSTA',
            sla_due_at: '2026-12-03T10:10:00Z',
        };
        const page2GhostB: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_p2_ghost_b',
            case_code: 'KB-GHOSTB',
            sla_due_at: '2026-12-03T10:10:00Z',
        };
        const requests: string[] = [];
        let page2Response: CaseItem[] = [page2GhostA, page2GhostB];

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            requests.push(url);
            if (url.startsWith('/api/counselor/cases?')) {
                return jsonResponse(page2Response);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={firstPage}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                deletedCaseEvents={[]}
                queueResetNonce={0}
                client={client}
            />,
        );

        fireEvent.click(screen.getByText('Tải thêm vụ việc', { selector: 'button' }));
        expect(await screen.findByText('KB-GHOSTA')).toBeInTheDocument();
        expect(screen.getByText('KB-GHOSTB')).toBeInTheDocument();
        expect(
            screen.queryByText('Tải thêm vụ việc', { selector: 'button' }),
        ).not.toBeInTheDocument();

        const batchedDeletes = [
            { caseId: 'cas_p2_ghost_a', sequence: 1 },
            { caseId: 'cas_p2_ghost_b', sequence: 2 },
        ];
        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={firstPage}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                deletedCaseEvents={batchedDeletes}
                queueResetNonce={0}
                client={client}
            />,
        );
        expect(screen.queryByText('KB-GHOSTA')).not.toBeInTheDocument();
        expect(screen.queryByText('KB-GHOSTB')).not.toBeInTheDocument();

        const pushedDownPage1: CaseItem[] = [
            {
                ...sampleRedCase,
                id: 'cas_new_top',
                case_code: 'KB-NEWTOP',
                sla_due_at: '2026-12-03T10:05:00Z',
            },
            ...firstPage.slice(0, 199).map((item) => ({ ...item })),
        ];
        page2Response = [{ ...firstPage[199] }];

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={pushedDownPage1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                deletedCaseEvents={batchedDeletes}
                queueResetNonce={0}
                client={client}
            />,
        );
        const reopenedLoadMore = screen.getByText('Tải thêm vụ việc', { selector: 'button' });
        fireEvent.click(reopenedLoadMore);
        expect(await screen.findByText('KB-0200')).toBeInTheDocument();
        expect(requests).toContain(
            '/api/counselor/cases?school_id=sch_1&limit=200&after_id=cas_p1_198',
        );

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={pushedDownPage1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                deletedCaseEvents={batchedDeletes}
                queueResetNonce={1}
                client={client}
            />,
        );
        expect(screen.queryByText('KB-0200')).not.toBeInTheDocument();
        expect(screen.getByText('Tải thêm vụ việc', { selector: 'button' })).toBeInTheDocument();

        cleanup();
        vi.useFakeTimers();
        const baseNow = Date.parse('2026-12-03T10:00:00Z');
        vi.setSystemTime(baseNow);
        const setTimeoutSpy = vi.spyOn(window, 'setTimeout');
        const urgentA: CaseItem = {
            ...sampleRedCase,
            id: 'cas_sla_a',
            sla_due_at: new Date(baseNow + 10 * 60_000).toISOString(),
        };
        const slaView = render(
            <CaseWorkbenchView user={counselorUser} cases={[urgentA]} schools={sampleSchools} />,
        );
        const timerCallsAfterMount = setTimeoutSpy.mock.calls.length;
        expect(timerCallsAfterMount).toBeGreaterThan(0);

        vi.setSystemTime(baseNow + 2_000);
        slaView.rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[{ ...urgentA, updated_at: '2026-12-03T10:00:02Z' }]}
                schools={sampleSchools}
            />,
        );
        expect(setTimeoutSpy.mock.calls.length).toBe(timerCallsAfterMount);
    }, 15_000);

    it('appends message to active detail and preserves newly edited draft when previous CaseChatComposer unmounted mid-send', async () => {
        const storage = new MemoryTokenStorage();
        const sendADeferred = deferred<Response>();
        const detailA: CaseDetail = {
            case: { ...sampleRedCase },
            messages: [],
            attachments: [],
        };
        const detailB: CaseDetail = {
            case: { ...sampleOrangeCase },
            messages: [],
            attachments: [],
        };

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_red' && method === 'GET') {
                return jsonResponse(detailA);
            }
            if (url === '/api/counselor/cases/cas_orange' && method === 'GET') {
                return jsonResponse(detailB);
            }
            if (url === '/api/counselor/cases/cas_red/messages' && method === 'POST') {
                return sendADeferred.promise;
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase, sampleOrangeCase]}
                schools={sampleSchools}
                client={client}
            />,
        );

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        fireEvent.click(within(queueList).getByText('KB-RED001'));
        const chatInputA1 = await screen.findByLabelText('Nhắn tin cho học sinh');
        fireEvent.change(chatInputA1, { target: { value: 'Tin gửi ban đầu' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi' }));

        fireEvent.click(within(queueList).getByText('KB-ORG002'));
        expect(await screen.findByRole('heading', { name: 'KB-ORG002' })).toBeInTheDocument();

        fireEvent.click(within(queueList).getByText('KB-RED001'));
        const chatInputA2 = await screen.findByLabelText('Nhắn tin cho học sinh');
        fireEvent.change(chatInputA2, { target: { value: 'Bản nháp mới đang soạn' } });

        sendADeferred.resolve(
            jsonResponse(
                {
                    id: 'msg_a_delayed',
                    case_id: 'cas_red',
                    sender_role: 'counselor',
                    body: 'Tin gửi ban đầu',
                    created_at: '2026-12-03T09:16:00Z',
                } satisfies CaseMessage,
                201,
            ),
        );

        expect(await screen.findByText('Tin gửi ban đầu')).toBeInTheDocument();

        fireEvent.click(within(queueList).getByText('KB-ORG002'));
        expect(await screen.findByRole('heading', { name: 'KB-ORG002' })).toBeInTheDocument();
        fireEvent.click(within(queueList).getByText('KB-RED001'));
        expect(await screen.findByLabelText('Nhắn tin cho học sinh')).toHaveValue(
            'Bản nháp mới đang soạn',
        );
    });

    it('keeps Load More available on page-1 tail shift when restart page overlaps existing extraCases with trailing items', async () => {
        const storage = new MemoryTokenStorage();
        const makeBatch = (prefix: string, startNumber: number, count: number): CaseItem[] =>
            Array.from({ length: count }, (_, index) => ({
                ...sampleOrangeCase,
                id: `${prefix}_${index}`,
                case_code: `KB-${String(startNumber + index).padStart(4, '0')}`,
                sla_due_at: '2026-12-03T10:10:00Z',
                created_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
                updated_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
            }));

        const page1 = makeBatch('cas_shift_p1', 1, 200);
        const page2 = makeBatch('cas_shift_p2', 201, 200);
        const page3 = makeBatch('cas_shift_p3', 401, 2);
        const page4Case: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_shift_p4_0',
            case_code: 'KB-PAGE4',
            sla_due_at: '2026-12-03T10:10:00Z',
        };
        const requests: string[] = [];

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            requests.push(url);
            if (url.includes('after_id=cas_shift_p1_199')) {
                return jsonResponse(page2);
            }
            if (url.includes('after_id=cas_shift_p2_199')) {
                return jsonResponse(page3);
            }
            if (url.includes('after_id=cas_shift_p2_0')) {
                return jsonResponse([...page2.slice(1), page3[0]]);
            }
            if (url.includes('after_id=cas_shift_p3_1')) {
                return jsonResponse([page4Case]);
            }
            return jsonResponse([], 200);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={page1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={client}
            />,
        );

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        expect(await screen.findByText('KB-0400')).toBeInTheDocument();

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        expect(await screen.findByText('KB-0402')).toBeInTheDocument();
        expect(screen.queryByText('Tải thêm vụ việc')).not.toBeInTheDocument();

        const shiftedPage1: CaseItem[] = [
            ...page1.slice(0, 199).map((item) => ({ ...item })),
            { ...page2[0] },
        ];
        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={shiftedPage1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={client}
            />,
        );

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        await waitFor(() => {
            expect(requests).toContain(
                '/api/counselor/cases?school_id=sch_1&limit=200&after_id=cas_shift_p2_0',
            );
            expect(screen.getByText('Tải thêm vụ việc')).not.toBeDisabled();
        });

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        expect(await screen.findByText('KB-PAGE4')).toBeInTheDocument();
        expect(requests).toContain(
            '/api/counselor/cases?school_id=sch_1&limit=200&after_id=cas_shift_p3_1',
        );
    }, 15_000);

    it('aborts in-flight Load More when page 1 shrinks below page size and resets loading state', async () => {
        const storage = new MemoryTokenStorage();
        const page1: CaseItem[] = Array.from({ length: 200 }, (_, index) => ({
            ...sampleOrangeCase,
            id: `cas_shrink_p1_${index}`,
            case_code: `KB-${String(index + 1).padStart(4, '0')}`,
            sla_due_at: '2026-12-03T10:10:00Z',
            created_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
            updated_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
        }));
        const stalePage2Case: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_stale_p2',
            case_code: 'KB-STALE2',
            sla_due_at: '2026-12-03T10:10:00Z',
        };
        const shrinkDeferred = deferred<Response>();
        let shrinkSignal: AbortSignal | undefined;

        const shrinkFetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            shrinkSignal = init?.signal ?? undefined;
            return shrinkDeferred.promise;
        });

        const shrinkClient = new ApiClient({ fetch: shrinkFetchMock, storage });
        shrinkClient.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={page1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={shrinkClient}
            />,
        );

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        expect(screen.getByText('Đang tải thêm…')).toBeDisabled();
        expect(shrinkSignal?.aborted).toBe(false);

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={page1.slice(0, 199).map((item) => ({ ...item }))}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={shrinkClient}
            />,
        );
        expect(shrinkSignal?.aborted).toBe(true);

        await act(async () => {
            shrinkDeferred.resolve(jsonResponse([stalePage2Case]));
            await Promise.resolve();
        });
        expect(screen.queryByText('KB-STALE2')).not.toBeInTheDocument();

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={page1.map((item) => ({ ...item }))}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={shrinkClient}
            />,
        );
        expect(screen.getByText('Tải thêm vụ việc')).not.toBeDisabled();
    });

    it('deduplicates against latest cases ref and avoids premature exhaustion when page 1 shifts mid-flight', async () => {
        const storage = new MemoryTokenStorage();
        const makeBatch = (prefix: string, startNumber: number, count: number): CaseItem[] =>
            Array.from({ length: count }, (_, index) => ({
                ...sampleOrangeCase,
                id: `${prefix}_${index}`,
                case_code: `KB-${String(startNumber + index).padStart(4, '0')}`,
                sla_due_at: '2026-12-03T10:10:00Z',
                created_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
                updated_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
            }));

        const page1 = makeBatch('cas_race_p1', 1, 200);
        const page2 = makeBatch('cas_race_p2', 201, 200);
        const promotedCase: CaseItem = {
            ...sampleRedCase,
            id: 'cas_promoted',
            case_code: 'KB-PROMO',
            sla_due_at: '2026-12-03T10:05:00Z',
        };
        const replacementTopCase: CaseItem = {
            ...sampleRedCase,
            id: 'cas_replace_top',
            case_code: 'KB-REPL',
            sla_due_at: '2026-12-03T10:04:00Z',
        };
        const page3Deferred = deferred<Response>();
        const raceRequests: string[] = [];

        const raceFetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            raceRequests.push(url);
            if (url.includes('after_id=cas_race_p1_199')) {
                return jsonResponse(page2);
            }
            if (url.includes('after_id=cas_race_p2_199')) {
                return page3Deferred.promise;
            }
            if (url.includes('after_id=cas_race_p1_198')) {
                return jsonResponse([{ ...page1[199] }]);
            }
            return jsonResponse([], 200);
        });

        const raceClient = new ApiClient({ fetch: raceFetchMock, storage });
        raceClient.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={page1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={raceClient}
            />,
        );

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        expect(await screen.findByText('KB-0400')).toBeInTheDocument();

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        expect(screen.getByText('Đang tải thêm…')).toBeDisabled();

        const shiftedWithPromo: CaseItem[] = [
            promotedCase,
            ...page1.slice(0, 199).map((item) => ({ ...item })),
        ];
        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={shiftedWithPromo}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={raceClient}
            />,
        );

        await act(async () => {
            page3Deferred.resolve(jsonResponse([{ ...promotedCase }]));
            await Promise.resolve();
        });

        await waitFor(() => {
            expect(screen.getByText('Tải thêm vụ việc')).not.toBeDisabled();
        });

        const shiftedWithoutPromo: CaseItem[] = [
            replacementTopCase,
            ...page1.slice(0, 199).map((item) => ({ ...item })),
        ];
        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={shiftedWithoutPromo}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={raceClient}
            />,
        );
        expect(screen.queryByText('KB-PROMO')).not.toBeInTheDocument();

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        expect(await screen.findByText('KB-0200')).toBeInTheDocument();
        expect(raceRequests).toContain(
            '/api/counselor/cases?school_id=sch_1&limit=200&after_id=cas_race_p1_198',
        );
    }, 15_000);

    it('preserves restartCursor across first Load More shift and second shift during in-flight restartFromPage1', async () => {
        const storage = new MemoryTokenStorage();
        const page1: CaseItem[] = Array.from({ length: 200 }, (_, index) => ({
            ...sampleOrangeCase,
            id: `cas_mid_p1_${index}`,
            case_code: `KB-${String(index + 1).padStart(4, '0')}`,
            sla_due_at: '2026-12-03T10:10:00Z',
            created_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
            updated_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
        }));
        const tailPageCase: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_mid_tail_0',
            case_code: 'KB-TAIL1',
            sla_due_at: '2026-12-03T10:10:00Z',
        };
        const topCase1: CaseItem = {
            ...sampleRedCase,
            id: 'cas_mid_top_1',
            case_code: 'KB-TOP1',
            sla_due_at: '2026-12-03T10:05:00Z',
        };
        const topCase2: CaseItem = {
            ...sampleRedCase,
            id: 'cas_mid_top_2',
            case_code: 'KB-TOP2',
            sla_due_at: '2026-12-03T10:04:00Z',
        };
        const firstLoadMoreDeferred = deferred<Response>();
        const restartLoadMoreDeferred = deferred<Response>();
        const requests: string[] = [];

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            requests.push(url);
            if (url.includes('after_id=cas_mid_p1_199')) {
                return firstLoadMoreDeferred.promise;
            }
            if (url.includes('after_id=cas_mid_p1_198')) {
                return restartLoadMoreDeferred.promise;
            }
            if (url.includes('after_id=cas_mid_p1_197')) {
                return jsonResponse([{ ...page1[198] }, { ...page1[199] }]);
            }
            return jsonResponse([], 200);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={page1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={client}
            />,
        );

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        expect(screen.getByText('Đang tải thêm…')).toBeDisabled();

        const shiftedAfterFirst: CaseItem[] = [
            topCase1,
            ...page1.slice(0, 199).map((item) => ({ ...item })),
        ];
        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={shiftedAfterFirst}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={client}
            />,
        );

        await act(async () => {
            firstLoadMoreDeferred.resolve(jsonResponse([tailPageCase]));
            await Promise.resolve();
        });

        expect(await screen.findByText('KB-TAIL1')).toBeInTheDocument();
        await waitFor(() => {
            expect(screen.getByText('Tải thêm vụ việc')).not.toBeDisabled();
        });

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        expect(screen.getByText('Đang tải thêm…')).toBeDisabled();

        const shiftedAfterSecond: CaseItem[] = [
            topCase2,
            { ...topCase1 },
            ...page1.slice(0, 198).map((item) => ({ ...item })),
        ];
        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={shiftedAfterSecond}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={client}
            />,
        );

        await act(async () => {
            restartLoadMoreDeferred.resolve(jsonResponse([{ ...page1[199] }]));
            await Promise.resolve();
        });

        expect(await screen.findByText('KB-0200')).toBeInTheDocument();
        await waitFor(() => {
            expect(screen.getByText('Tải thêm vụ việc')).not.toBeDisabled();
        });

        fireEvent.click(screen.getByText('Tải thêm vụ việc'));
        expect(await screen.findByText('KB-0199')).toBeInTheDocument();
        expect(screen.getByText('KB-0200')).toBeInTheDocument();
        expect(screen.getByText('KB-TAIL1')).toBeInTheDocument();
        expect(screen.queryByText('Tải thêm vụ việc')).not.toBeInTheDocument();
        expect(requests).toEqual([
            '/api/counselor/cases?school_id=sch_1&limit=200&after_id=cas_mid_p1_199',
            '/api/counselor/cases?school_id=sch_1&limit=200&after_id=cas_mid_p1_198',
            '/api/counselor/cases?school_id=sch_1&limit=200&after_id=cas_mid_p1_197',
        ]);
    }, 15_000);

    it('recovers from 400 dead keyset cursors, avoids premature exhaustion on full 200-item overlap, and shows 500-case cap for school_staff', async () => {
        const storage = new MemoryTokenStorage();
        const page1: CaseItem[] = Array.from({ length: 200 }, (_, index) => ({
            ...sampleOrangeCase,
            id: `cas_cur_p1_${index}`,
            case_code: `KB-${String(index + 1).padStart(4, '0')}`,
            sla_due_at: '2026-12-03T10:10:00Z',
        }));
        const page2Overlap: CaseItem[] = page1.map((item) => ({ ...item }));
        const onRefresh = vi.fn();
        let mode: 'recover' | 'double400' | 'overlap' = 'overlap';

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (mode === 'overlap' && url.includes('after_id=cas_cur_p1_199')) {
                return jsonResponse(page2Overlap);
            }
            if (mode === 'recover' && url.includes('after_id=cas_cur_p1_198')) {
                return jsonResponse({ error: 'invalid cursor' }, 400);
            }
            if (mode === 'recover' && url.includes('after_id=cas_cur_p1_197')) {
                return jsonResponse([
                    {
                        ...sampleOrangeCase,
                        id: 'cas_cur_recovered',
                        case_code: 'KB-RECOV',
                        sla_due_at: '2026-12-03T10:10:00Z',
                    },
                ]);
            }
            if (mode === 'double400') {
                return jsonResponse({ error: 'invalid cursor' }, 400);
            }
            return jsonResponse([], 200);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={page1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                onRefresh={onRefresh}
                client={client}
            />,
        );

        fireEvent.click(screen.getByText('Tải thêm vụ việc', { selector: 'button' }));
        expect(
            await screen.findByText(/Thứ tự ưu tiên vừa thay đổi/),
        ).toBeInTheDocument();
        expect(screen.getByText('Tải thêm vụ việc', { selector: 'button' })).toBeInTheDocument();

        mode = 'recover';
        fireEvent.click(screen.getByText('Tải thêm vụ việc', { selector: 'button' }));
        expect(await screen.findByText('KB-RECOV')).toBeInTheDocument();
        expect(
            screen.getByText(/đã tự động đồng bộ lại vị trí tải trang/),
        ).toBeInTheDocument();

        mode = 'double400';
        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={page1}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                queueResetNonce={1}
                onRefresh={onRefresh}
                client={client}
            />,
        );
        fireEvent.click(screen.getByText('Tải thêm vụ việc', { selector: 'button' }));
        expect(
            await screen.findByText(/đã đặt lại về trang đầu/),
        ).toBeInTheDocument();
        expect(onRefresh).toHaveBeenCalledTimes(1);

        const school500Cases: CaseItem[] = Array.from({ length: 500 }, (_, index) => ({
            ...sampleOrangeCase,
            id: `cas_sch500_${index}`,
            case_code: `KB-S${index}`,
        }));
        rerender(
            <CaseWorkbenchView
                user={schoolStaffUser}
                cases={school500Cases}
                schools={sampleSchools}
                client={client}
            />,
        );
        expect(screen.getByText(/Hiển thị tối đa 500 vụ việc gần nhất/)).toBeInTheDocument();
    }, 15_000);

    it('prevents stale detail GET from reverting newer triage PATCH and preserves unsaved drafts during header refresh', async () => {
        const storage = new MemoryTokenStorage();
        const reloadDeferred = deferred<Response>();
        let getCount = 0;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_orange' && method === 'GET') {
                getCount += 1;
                if (getCount === 1) {
                    return jsonResponse({
                        case: { ...sampleOrangeCase },
                        messages: [],
                        attachments: [],
                    } satisfies CaseDetail);
                }
                return reloadDeferred.promise;
            }
            if (url === '/api/counselor/cases/cas_orange' && method === 'PATCH') {
                return jsonResponse({
                    ...sampleOrangeCase,
                    status: 'pending_verification',
                    resolution_note: 'Đã xác minh',
                } satisfies CaseItem);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        const { rerender } = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleOrangeCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                sseResyncNonce={0}
                client={client}
            />,
        );

        const noteField = (await screen.findByLabelText(
            /Kết quả xử lý/,
        )) as HTMLTextAreaElement;
        fireEvent.change(noteField, { target: { value: 'Bản nháp chưa lưu' } });

        const saveButton = screen.getByRole('button', { name: 'Lưu cập nhật' });
        noteField.focus();
        fireEvent.click(screen.getByRole('button', { name: 'Làm mới hồ sơ' }));
        expect(saveButton).toBeDisabled();
        expect(noteField).not.toBeDisabled();

        await act(async () => {
            reloadDeferred.resolve(
                jsonResponse({
                    case: { ...sampleOrangeCase },
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail),
            );
            await Promise.resolve();
        });

        await waitFor(() => expect(saveButton).not.toBeDisabled());
        expect(noteField.value).toBe('Bản nháp chưa lưu');

        const staleGetDeferred = deferred<Response>();
        fetchMock.mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_orange' && method === 'GET') {
                return staleGetDeferred.promise;
            }
            if (url === '/api/counselor/cases/cas_orange' && method === 'PATCH') {
                return jsonResponse({
                    ...sampleOrangeCase,
                    status: 'pending_verification',
                    resolution_note: 'Bản nháp chưa lưu',
                } satisfies CaseItem);
            }
            return jsonResponse({}, 404);
        });

        fireEvent.change(screen.getByLabelText('Trạng thái'), {
            target: { value: 'pending_verification' },
        });
        noteField.focus();
        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleOrangeCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                sseResyncNonce={1}
                client={client}
            />,
        );
        await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3));
        expect(noteField).not.toBeDisabled();
        expect(noteField).toHaveFocus();
        await act(async () => {
            staleGetDeferred.resolve(
                jsonResponse({
                    case: { ...sampleOrangeCase, status: 'in_progress' },
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail),
            );
            await Promise.resolve();
        });
        await waitFor(() => expect(noteField).not.toBeDisabled());
        expect(noteField).toHaveFocus();
        expect(noteField.value).toBe('Bản nháp chưa lưu');

        const patchDeferred = deferred<Response>();
        const staleGetAfterSwitch = deferred<Response>();
        let staleGetStarted = false;
        fetchMock.mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_orange' && method === 'GET') {
                staleGetStarted = true;
                return staleGetAfterSwitch.promise;
            }
            if (url === '/api/counselor/cases/cas_red' && method === 'GET') {
                return jsonResponse({
                    case: { ...sampleRedCase },
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_orange' && method === 'PATCH') {
                return patchDeferred.promise;
            }
            return jsonResponse({}, 404);
        });

        fireEvent.change(noteField, { target: { value: 'Đã lưu xong' } });
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase, sampleOrangeCase]}
                schools={sampleSchools}
                selectedCaseId="cas_red"
                sseResyncNonce={1}
                client={client}
            />,
        );
        expect(await screen.findByRole('heading', { name: 'KB-RED001' })).toBeInTheDocument();

        rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleRedCase, sampleOrangeCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                sseResyncNonce={1}
                client={client}
            />,
        );
        await waitFor(() => expect(staleGetStarted).toBe(true));

        await act(async () => {
            patchDeferred.resolve(
                jsonResponse({
                    ...sampleOrangeCase,
                    status: 'pending_verification',
                    resolution_note: 'Đã lưu xong',
                } satisfies CaseItem),
            );
            await Promise.resolve();
        });

        await act(async () => {
            staleGetAfterSwitch.resolve(
                jsonResponse({
                    case: { ...sampleOrangeCase, status: 'in_progress' },
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail),
            );
            await Promise.resolve();
        });

        const queueList = screen.getByRole('list', { name: 'Danh sách vụ việc' });
        const orangeRow = within(queueList).getByText('KB-ORG002').closest('button') as HTMLElement;
        expect(within(orangeRow).getByText('Chờ xác minh')).toBeInTheDocument();
        expect(await screen.findByLabelText('Trạng thái')).toHaveValue('pending_verification');
    });

    it('honors HTTP 429 Retry-After cooldowns on chat and triage submits with countdown feedback', async () => {
        vi.useFakeTimers({ shouldAdvanceTime: true });
        const storage = new MemoryTokenStorage();
        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            const method = init?.method ?? 'GET';
            if (url === '/api/counselor/cases/cas_orange' && method === 'GET') {
                return jsonResponse({
                    case: { ...sampleOrangeCase },
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (
                (url === '/api/counselor/cases/cas_orange/messages' && method === 'POST') ||
                (url === '/api/counselor/cases/cas_orange' && method === 'PATCH')
            ) {
                return new Response(JSON.stringify({ error: 'rate limited' }), {
                    status: 429,
                    headers: {
                        'Content-Type': 'application/json',
                        'Retry-After': '15',
                    },
                });
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[sampleOrangeCase]}
                schools={sampleSchools}
                selectedCaseId="cas_orange"
                client={client}
            />,
        );

        const chatInput = await screen.findByLabelText('Nhắn tin cho học sinh');
        fireEvent.change(chatInput, { target: { value: 'Kiểm tra giới hạn tốc độ' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi' }));

        const chatCooldownButton = await screen.findByRole('button', { name: /Chờ \d+s/ });
        expect(chatCooldownButton).toBeDisabled();

        fireEvent.change(screen.getByLabelText('Trạng thái'), {
            target: { value: 'pending_verification' },
        });
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cập nhật' }));

        await waitFor(() => {
            expect(screen.getAllByRole('button', { name: /Chờ \d+s/ })).toHaveLength(2);
        });

        await act(async () => {
            vi.advanceTimersByTime(16_000);
        });

        await waitFor(() => {
            expect(screen.getByRole('button', { name: 'Gửi' })).toBeEnabled();
            expect(screen.getByRole('button', { name: 'Lưu cập nhật' })).toBeEnabled();
        });
    });

    it('updates leaf SLA countdown badge on timer tick without re-rendering CaseDetailPanel inputs, restores focus on clear, and supports keyboard shortcuts', async () => {
        vi.useFakeTimers({ shouldAdvanceTime: true });
        const baseNow = Date.parse('2026-12-03T10:00:00Z');
        vi.setSystemTime(baseNow);
        const storage = new MemoryTokenStorage();
        const timedCase: CaseItem = {
            ...sampleOrangeCase,
            id: 'cas_timed',
            case_code: 'KB-TIME01',
            sla_due_at: new Date(baseNow + 25 * 60_000).toISOString(),
        };
        const secondCase: CaseItem = {
            ...sampleRedCase,
            id: 'cas_next',
            case_code: 'KB-NEXT02',
            sla_due_at: new Date(baseNow + 12 * 60_000).toISOString(),
        };

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/counselor/cases/cas_next') {
                return jsonResponse({
                    case: secondCase,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            if (url === '/api/counselor/cases/cas_timed') {
                return jsonResponse({
                    case: timedCase,
                    messages: [],
                    attachments: [],
                } satisfies CaseDetail);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={[secondCase, timedCase]}
                schools={sampleSchools}
                client={client}
            />,
        );

        const searchInput = screen.getByLabelText('Tìm kiếm vụ việc');
        fireEvent.keyDown(window, { key: '/' });
        expect(searchInput).toHaveFocus();

        fireEvent.change(searchInput, { target: { value: 'KB-TIME01' } });
        fireEvent.keyDown(searchInput, { key: 'j' });
        expect(screen.queryByRole('heading', { name: 'KB-TIME01' })).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Xóa từ khóa tìm kiếm' }));
        expect(searchInput).toHaveFocus();
        searchInput.blur();

        fireEvent.keyDown(window, { key: 'j' });
        expect(await screen.findByRole('heading', { name: 'KB-NEXT02' })).toBeInTheDocument();
        expect(screen.getAllByText('Còn 12 phút').length).toBeGreaterThan(0);

        fireEvent.keyDown(window, { key: 'j' });
        expect(await screen.findByRole('heading', { name: 'KB-TIME01' })).toBeInTheDocument();
        expect(screen.getAllByText('Còn 25 phút').length).toBeGreaterThan(0);

        await act(async () => {
            vi.advanceTimersByTime(60_000);
        });

        await waitFor(() => {
            expect(screen.getAllByText('Còn 24 phút').length).toBeGreaterThan(0);
        });
    });

    it('preserves 400 cursor reset notice across queueResetNonce refresh and preserves priority-shift retry notice', async () => {
        const storage = new MemoryTokenStorage();
        const firstPage: CaseItem[] = Array.from({ length: 200 }, (_, index) => ({
            ...sampleOrangeCase,
            id: `cas_reset_${index}`,
            case_code: `KB-R${String(index + 1).padStart(3, '0')}`,
            created_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
            updated_at: `2026-12-03T08:${String(index % 60).padStart(2, '0')}:00Z`,
        }));
        let mode: 'reset' | 'overlap' = 'reset';
        let pageCall = 0;

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url.startsWith('/api/counselor/cases?')) {
                pageCall += 1;
                if (mode === 'reset') {
                    return jsonResponse({ error: 'invalid cursor' }, 400);
                }
                if (pageCall === 1) {
                    return jsonResponse({ error: 'invalid cursor' }, 400);
                }
                return jsonResponse(firstPage);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        let currentResetNonce = 0;
        const view = render(
            <CaseWorkbenchView
                user={counselorUser}
                cases={firstPage}
                schools={sampleSchools}
                queueResetNonce={currentResetNonce}
                onRefresh={() => {
                    currentResetNonce += 1;
                    view.rerender(
                        <CaseWorkbenchView
                            user={counselorUser}
                            cases={firstPage}
                            schools={sampleSchools}
                            queueResetNonce={currentResetNonce}
                            client={client}
                        />,
                    );
                }}
                client={client}
            />,
        );

        fireEvent.click(screen.getByText('Tải thêm vụ việc', { selector: 'button' }));
        expect(
            await screen.findByText('Vị trí tải trang trước đã thay đổi, đã đặt lại về trang đầu.'),
        ).toBeInTheDocument();

        mode = 'overlap';
        pageCall = 0;
        view.rerender(
            <CaseWorkbenchView
                user={counselorUser}
                cases={firstPage}
                schools={sampleSchools}
                queueResetNonce={currentResetNonce}
                client={client}
            />,
        );
        fireEvent.click(screen.getByText('Tải thêm vụ việc', { selector: 'button' }));
        expect(
            await screen.findByText('Thứ tự ưu tiên vừa thay đổi. Bấm tải thêm lần nữa để tiếp tục.'),
        ).toBeInTheDocument();
    });
});
