import '@testing-library/jest-dom/vitest';
import { StrictMode } from 'react';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiClient, type TokenStorage } from '../../../shared/api/client';
import {
    formatShortDateVI,
    type School,
    type SchoolHeatmap,
    type SchoolMoodSummary,
    type UserProfile,
} from '../../../shared/types/api';
import { AnalyticsView, escapeCsvCell } from './AnalyticsView';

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
    cleanup();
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
    {
        id: 'sch_2',
        name: 'THCS Lê Quý Đôn',
        level: 'thcs',
        sla_orange_mins: 240,
        sla_yellow_mins: 1440,
        created_at: '2026-12-01T00:00:00Z',
    },
];

describe('AnalyticsView', () => {
    it('counselor never calls getSchoolHeatmap and renders < 10 privacy lock card when mood sample is insufficient', async () => {
        const storage = new MemoryTokenStorage();
        const calledUrls: string[] = [];

        const insufficientMood: SchoolMoodSummary = {
            school_id: 'sch_1',
            days: 30,
            min_students: 10,
            sufficient_sample: false,
            daily: [],
        };

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            calledUrls.push(url);
            if (url.startsWith('/api/school/mood-summary')) {
                return jsonResponse(insufficientMood);
            }
            if (url.startsWith('/api/school/heatmap')) {
                return jsonResponse({ error: 'forbidden' }, 403);
            }
            return jsonResponse({ error: 'not found' }, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');
        const heatmapSpy = vi.spyOn(client, 'getSchoolHeatmap');
        const moodSpy = vi.spyOn(client, 'getSchoolMoodSummary');

        render(
            <AnalyticsView
                user={counselorUser}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={client}
            />,
        );

        expect(
            await screen.findByText('Chưa đủ dữ liệu cảm xúc'),
        ).toBeInTheDocument();
        expect(
            screen.getByText(
                'Cần tối thiểu 10 học sinh để hiện biểu đồ.',
            ),
        ).toBeInTheDocument();

        expect(heatmapSpy).not.toHaveBeenCalled();
        expect(moodSpy).toHaveBeenCalledWith({ school_id: 'sch_1', days: 30 }, expect.any(AbortSignal));
        expect(calledUrls).toEqual(['/api/school/mood-summary?school_id=sch_1&days=30']);
        expect(
            screen.queryByRole('heading', { name: 'Thống kê sự việc tại trường' }),
        ).not.toBeInTheDocument();
        expect(
            screen.queryByRole('group', { name: /Biểu đồ xu hướng cảm xúc/ }),
        ).not.toBeInTheDocument();
    });

    it('counselor renders daily mood summary chart when sufficient_sample is true and never calls getSchoolHeatmap across period/school switches', async () => {
        const storage = new MemoryTokenStorage();
        const calledUrls: string[] = [];

        const sufficientMood: SchoolMoodSummary = {
            school_id: 'sch_1',
            days: 30,
            min_students: 10,
            sufficient_sample: true,
            unique_students: 18,
            daily: [
                { date: '2026-12-01', avg_mood: 4.0, checkin_count: 10 },
                { date: '2026-12-02', avg_mood: 3.0, checkin_count: 10 },
            ],
        };

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            calledUrls.push(url);
            if (url.startsWith('/api/school/mood-summary')) {
                const parsedDays = url.includes('days=7') ? 7 : 30;
                return jsonResponse({ ...sufficientMood, days: parsedDays });
            }
            if (url.startsWith('/api/school/heatmap')) {
                return jsonResponse({ error: 'forbidden' }, 403);
            }
            return jsonResponse({ error: 'not found' }, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');
        const heatmapSpy = vi.spyOn(client, 'getSchoolHeatmap');
        const moodSpy = vi.spyOn(client, 'getSchoolMoodSummary');
        const onSelectSchool = vi.fn();

        render(
            <AnalyticsView
                user={counselorUser}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                onSelectSchool={onSelectSchool}
                client={client}
            />,
        );

        const chart = await screen.findByRole('group', {
            name: 'Biểu đồ xu hướng cảm xúc trung bình theo ngày (2 ngày đạt ngưỡng)',
        });
        expect(chart).toBeInTheDocument();

        expect(screen.getByText('18')).toBeInTheDocument();
        expect(screen.getByText('3.5 / 5')).toBeInTheDocument();
        expect(screen.getByText('20')).toBeInTheDocument();

        const dailyTable = screen.getByRole('table', { name: 'Chi tiết mức cảm xúc theo ngày' });
        expect(within(dailyTable).getByText(formatShortDateVI('2026-12-01'))).toBeInTheDocument();
        expect(within(dailyTable).getByText('4.0 / 5')).toBeInTheDocument();
        expect(within(dailyTable).getByText(formatShortDateVI('2026-12-02'))).toBeInTheDocument();
        expect(within(dailyTable).getByText('3.0 / 5')).toBeInTheDocument();
        expect(within(dailyTable).getAllByText('10 lượt')).toHaveLength(2);

        fireEvent.click(screen.getByRole('button', { name: '7 ngày' }));
        await waitFor(() => {
            expect(moodSpy).toHaveBeenCalledWith({ school_id: 'sch_1', days: 7 }, expect.any(AbortSignal));
        });

        fireEvent.change(screen.getByLabelText('Chọn trường xem thống kê'), {
            target: { value: 'sch_2' },
        });
        expect(onSelectSchool).toHaveBeenCalledWith('sch_2');

        expect(heatmapSpy).not.toHaveBeenCalled();
        expect(calledUrls.some((url) => url.includes('/api/school/heatmap'))).toBe(false);
    });

    it('school_staff calls both getSchoolHeatmap and getSchoolMoodSummary and renders < 10 privacy lock cards when sample is insufficient', async () => {
        const storage = new MemoryTokenStorage();
        const calledUrls: string[] = [];

        const insufficientMood: SchoolMoodSummary = {
            school_id: 'sch_1',
            days: 30,
            min_students: 10,
            sufficient_sample: false,
            daily: [],
        };

        const insufficientHeatmap: SchoolHeatmap = {
            school_id: 'sch_1',
            days: 30,
            min_reporters: 10,
            sufficient_sample: false,
            distinct_reporters: 4,
            total_cases: 5,
            by_location: [],
            by_time_bucket: [],
            by_category: [],
        };

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            calledUrls.push(url);
            if (url.startsWith('/api/school/mood-summary')) {
                return jsonResponse(insufficientMood);
            }
            if (url.startsWith('/api/school/heatmap')) {
                return jsonResponse(insufficientHeatmap);
            }
            return jsonResponse({ error: 'not found' }, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('stf_tok');
        const heatmapSpy = vi.spyOn(client, 'getSchoolHeatmap');
        const moodSpy = vi.spyOn(client, 'getSchoolMoodSummary');

        render(<AnalyticsView user={schoolStaffUser} client={client} />);

        expect(
            await screen.findByText('Chưa đủ dữ liệu cảm xúc'),
        ).toBeInTheDocument();
        expect(
            await screen.findByText('Chưa đủ dữ liệu thống kê'),
        ).toBeInTheDocument();

        expect(
            screen.getAllByText(
                'Cần tối thiểu 10 học sinh để hiện biểu đồ.',
            ),
        ).toHaveLength(2);

        expect(moodSpy).toHaveBeenCalledWith({ days: 30 }, expect.any(AbortSignal));
        expect(heatmapSpy).toHaveBeenCalledWith(30, undefined, expect.any(AbortSignal));
        expect(calledUrls).toContain('/api/school/mood-summary?days=30');
        expect(calledUrls).toContain('/api/school/heatmap?days=30');

        expect(
            screen.queryByRole('group', { name: /Biểu đồ xu hướng cảm xúc/ }),
        ).not.toBeInTheDocument();
        expect(screen.queryByText('Theo địa điểm')).not.toBeInTheDocument();
        expect(screen.queryByText('Theo khung giờ')).not.toBeInTheDocument();
        expect(screen.queryByText('Theo loại sự việc')).not.toBeInTheDocument();
    });

    it('school_staff renders location/time/category heatmap buckets and daily mood chart when sufficient_sample is true', async () => {
        const storage = new MemoryTokenStorage();
        const calledUrls: string[] = [];

        const sufficientMood: SchoolMoodSummary = {
            school_id: 'sch_1',
            days: 30,
            min_students: 10,
            sufficient_sample: true,
            unique_students: 24,
            daily: [
                { date: '2026-12-01', avg_mood: 4.2, checkin_count: 14 },
                { date: '2026-12-02', avg_mood: 3.6, checkin_count: 16 },
            ],
        };

        const sufficientHeatmap: SchoolHeatmap = {
            school_id: 'sch_1',
            days: 30,
            min_reporters: 10,
            sufficient_sample: true,
            distinct_reporters: 12,
            total_cases: 15,
            by_location: [
                { key: 'Hành lang tầng 2', count: 6 },
                { key: 'unknown', count: 4 },
            ],
            by_time_bucket: [
                { key: '06-12', count: 9 },
                { key: '12-18', count: 6 },
            ],
            by_category: [
                { key: 'cyberbullying', count: 8 },
                { key: 'physical_assault', count: 5 },
            ],
        };

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            calledUrls.push(url);
            if (url.startsWith('/api/school/mood-summary')) {
                const parsedDays = url.includes('days=14') ? 14 : 30;
                return jsonResponse({ ...sufficientMood, days: parsedDays });
            }
            if (url.startsWith('/api/school/heatmap')) {
                const parsedDays = url.includes('days=14') ? 14 : 30;
                return jsonResponse({ ...sufficientHeatmap, days: parsedDays });
            }
            return jsonResponse({ error: 'not found' }, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('stf_tok');
        const heatmapSpy = vi.spyOn(client, 'getSchoolHeatmap');
        const moodSpy = vi.spyOn(client, 'getSchoolMoodSummary');

        render(<AnalyticsView user={schoolStaffUser} client={client} />);

        expect(
            await screen.findByRole('group', {
                name: 'Biểu đồ xu hướng cảm xúc trung bình theo ngày (2 ngày đạt ngưỡng)',
            }),
        ).toBeInTheDocument();
        expect(screen.getByText('24')).toBeInTheDocument();
        expect(screen.getByText('3.9 / 5')).toBeInTheDocument();

        expect(await screen.findByText('12')).toBeInTheDocument();
        expect(screen.getByText('15')).toBeInTheDocument();
        expect(
            screen.getByText(/Ẩn các nhóm dưới 3 người gửi báo cáo để giữ ẩn danh\./),
        ).toBeInTheDocument();

        const locationCard = screen.getByText('Theo địa điểm').closest('article')!;
        expect(within(locationCard).getByText('Hành lang tầng 2')).toBeInTheDocument();
        expect(within(locationCard).getByText('6 vụ việc (40%)')).toBeInTheDocument();
        expect(within(locationCard).getByText('Chưa ghi địa điểm')).toBeInTheDocument();
        expect(within(locationCard).getByText('4 vụ việc (27%)')).toBeInTheDocument();

        const timeCard = screen.getByText('Theo khung giờ').closest('article')!;
        expect(within(timeCard).getByText('Sáng (06:00–12:00)')).toBeInTheDocument();
        expect(within(timeCard).getByText('9 vụ việc (60%)')).toBeInTheDocument();
        expect(within(timeCard).getByText('Chiều (12:00–18:00)')).toBeInTheDocument();
        expect(within(timeCard).getByText('6 vụ việc (40%)')).toBeInTheDocument();

        const categoryCard = screen.getByText('Theo loại sự việc').closest('article')!;
        expect(within(categoryCard).getByText('Bắt nạt trên mạng')).toBeInTheDocument();
        expect(within(categoryCard).getByText('8 vụ việc (53%)')).toBeInTheDocument();
        expect(within(categoryCard).getByText('Đe dọa / hành hung')).toBeInTheDocument();
        expect(within(categoryCard).getByText('5 vụ việc (33%)')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: '14 ngày' }));
        await waitFor(() => {
            expect(moodSpy).toHaveBeenCalledWith({ days: 14 }, expect.any(AbortSignal));
            expect(heatmapSpy).toHaveBeenCalledWith(14, undefined, expect.any(AbortSignal));
        });
        expect(calledUrls).toContain('/api/school/mood-summary?days=14');
        expect(calledUrls).toContain('/api/school/heatmap?days=14');
    });

    it('allows admin to inspect mood summary and school heatmap for the chosen school', async () => {
        const adminUser: UserProfile = {
            id: 'adm_1',
            username: 'admin.web',
            name: 'Quản trị',
            role: 'admin',
            prefs: {},
            status: 'active',
        };
        const storage = new MemoryTokenStorage();
        const calledUrls: string[] = [];

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            calledUrls.push(url);
            if (url.startsWith('/api/school/mood-summary')) {
                return jsonResponse({
                    school_id: 'sch_2',
                    days: 30,
                    min_students: 10,
                    sufficient_sample: false,
                    daily: [],
                } satisfies SchoolMoodSummary);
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
                } satisfies SchoolHeatmap);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');

        render(
            <AnalyticsView
                user={adminUser}
                schools={sampleSchools}
                selectedSchoolId="sch_2"
                client={client}
            />,
        );

        expect(
            await screen.findByText('Chưa đủ dữ liệu thống kê'),
        ).toBeInTheDocument();
        expect(calledUrls).toContain('/api/school/mood-summary?school_id=sch_2&days=30');
        expect(calledUrls).toContain('/api/school/heatmap?school_id=sch_2&days=30');
    });

    it('aborts in-flight analytics requests on rapid period switches and suppresses AbortError alerts', async () => {
        const storage = new MemoryTokenStorage();
        const signals: AbortSignal[] = [];

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (init?.signal) {
                signals.push(init.signal);
            }
            if (url.includes('days=30')) {
                return new Promise<Response>((_resolve, reject) => {
                    init?.signal?.addEventListener('abort', () => {
                        reject(new DOMException('Aborted', 'AbortError'));
                    });
                });
            }
            return jsonResponse({
                school_id: 'sch_1',
                days: 90,
                min_students: 10,
                sufficient_sample: true,
                unique_students: 12,
                daily: [],
            } satisfies SchoolMoodSummary);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <AnalyticsView
                user={counselorUser}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={client}
            />,
        );

        await waitFor(() => expect(signals).toHaveLength(1));
        expect(signals[0].aborted).toBe(false);

        fireEvent.click(screen.getByRole('button', { name: '90 ngày' }));
        expect(signals[0].aborted).toBe(true);

        expect(
            await screen.findByText(/Đã đủ 10 học sinh, nhưng chưa có ngày nào/),
        ).toBeInTheDocument();
        expect(screen.getByText(/90 ngày gần nhất/)).toBeInTheDocument();
        expect(screen.getByText('12')).toBeInTheDocument();
        expect(screen.getByText('—')).toBeInTheDocument();
        expect(screen.getByText('0')).toBeInTheDocument();
        expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    });

    it('isolates partial errors between mood summary and heatmap for school_staff', async () => {
        const storage = new MemoryTokenStorage();
        let mode: 'mood-fail' | 'heatmap-fail' = 'mood-fail';

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url.startsWith('/api/school/mood-summary')) {
                if (mode === 'mood-fail') {
                    return jsonResponse({ error: 'server failure' }, 500);
                }
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    min_students: 10,
                    sufficient_sample: false,
                    daily: [],
                } satisfies SchoolMoodSummary);
            }
            if (url.startsWith('/api/school/heatmap')) {
                if (mode === 'heatmap-fail') {
                    return jsonResponse({ error: 'server failure' }, 500);
                }
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    min_reporters: 10,
                    sufficient_sample: false,
                    distinct_reporters: 3,
                    total_cases: 4,
                    by_location: [],
                    by_time_bucket: [],
                    by_category: [],
                } satisfies SchoolHeatmap);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('stf_tok');

        render(<AnalyticsView user={schoolStaffUser} client={client} />);

        expect(await screen.findByRole('alert')).toHaveTextContent(
            'Lỗi máy chủ. Thử lại sau.',
        );
        expect(
            screen.getByText('Chưa đủ dữ liệu thống kê'),
        ).toBeInTheDocument();

        mode = 'heatmap-fail';
        fireEvent.click(screen.getByRole('button', { name: 'Làm mới' }));

        await waitFor(() => {
            expect(
                screen.getByText('Chưa đủ dữ liệu cảm xúc'),
            ).toBeInTheDocument();
        });
        expect(screen.getByRole('alert')).toHaveTextContent(
            'Lỗi máy chủ. Thử lại sau.',
        );
    });

    it('shows contact-admin warning with disabled refresh when counselor has no schools and auto-select hint for unscoped admin', () => {
        const client = new ApiClient({
            fetch: vi.fn<typeof fetch>(async () => jsonResponse({})),
            storage: new MemoryTokenStorage(),
        });

        const { rerender } = render(
            <AnalyticsView user={counselorUser} schools={[]} selectedSchoolId="" client={client} />,
        );

        expect(
            screen.getByText(/Chưa gắn trường phụ trách/),
        ).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Làm mới' })).toBeDisabled();

        const adminUser: UserProfile = {
            id: 'adm_1',
            username: 'admin.web',
            name: 'Quản trị',
            role: 'admin',
            prefs: {},
            status: 'active',
        };
        rerender(
            <AnalyticsView user={adminUser} schools={sampleSchools} selectedSchoolId="" client={client} />,
        );

        expect(screen.getByText(/Đang xem trường đầu tiên/)).toBeInTheDocument();

        rerender(
            <AnalyticsView
                user={adminUser}
                schools={sampleSchools}
                selectedSchoolId=""
                schoolSelectorInHeader
                client={client}
            />,
        );

        expect(screen.queryByText(/Đang xem trường đầu tiên/)).not.toBeInTheDocument();
        expect(screen.queryByText('THPT Nguyễn Du (THPT)')).not.toBeInTheDocument();
    });

    it('collapses > 14 daily mood rows with toggle and supports keyboard point readout', async () => {
        const storage = new MemoryTokenStorage();
        const daily = Array.from({ length: 18 }, (_, index) => ({
            date: `2026-11-${String(index + 1).padStart(2, '0')}`,
            avg_mood: index === 0 ? 1.0 : index === 1 ? 1.4 : 3.5,
            checkin_count: 5,
        }));

        const fetchMock = vi.fn<typeof fetch>(async () =>
            jsonResponse({
                school_id: 'sch_1',
                days: 30,
                min_students: 10,
                sufficient_sample: true,
                unique_students: 20,
                daily,
            } satisfies SchoolMoodSummary),
        );

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <AnalyticsView
                user={counselorUser}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={client}
            />,
        );

        const dailyTable = await screen.findByRole('table', {
            name: 'Chi tiết mức cảm xúc theo ngày',
        });
        const dailyBody = dailyTable.querySelector('tbody')!;
        expect(within(dailyBody).getAllByRole('row')).toHaveLength(14);
        expect(screen.getByText('Lượt ghi nhận (ngày đạt ngưỡng)')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Xem tất cả (18 ngày)' }));
        expect(within(dailyBody).getAllByRole('row')).toHaveLength(18);

        const barFills = dailyTable.querySelectorAll<HTMLElement>('.mood-daily-bar-fill');
        expect(barFills[0].style.width).toBe('20%');
        expect(barFills[1].style.width).toBe('28%');

        const firstPoint = screen.getByRole('button', { name: /01\/11\/2026: 1\.0 \/ 5/ });
        fireEvent.focus(firstPoint);
        expect(screen.getByRole('status')).toHaveTextContent('01/11/2026');
        fireEvent.keyDown(firstPoint, { key: 'ArrowRight' });
        const secondPoint = screen.getByRole('button', { name: /02\/11\/2026: 1\.4 \/ 5/ });
        expect(secondPoint).toHaveFocus();
        expect(screen.getByRole('status')).toHaveTextContent('02/11/2026');
        fireEvent.keyDown(secondPoint, { key: 'Home' });
        expect(firstPoint).toHaveFocus();

        fireEvent.mouseEnter(firstPoint);
        fireEvent.click(firstPoint);
        fireEvent.blur(firstPoint);
        fireEvent.mouseLeave(firstPoint);
        expect(screen.getByRole('status')).toHaveTextContent('01/11/2026');
        expect(firstPoint).toHaveAttribute('aria-pressed', 'true');

        fireEvent.click(firstPoint);
        expect(firstPoint).toHaveAttribute('aria-pressed', 'false');
        expect(screen.getByRole('status')).toHaveTextContent('');

        const firstRowButton = within(dailyBody).getAllByRole('button')[0];
        fireEvent.keyDown(firstRowButton, { key: ' ', repeat: true });
        expect(firstRowButton).toHaveAttribute('aria-pressed', 'false');
        fireEvent.click(firstRowButton);
        expect(firstRowButton).toHaveAttribute('aria-pressed', 'true');
        expect(screen.getByRole('status')).toHaveTextContent('01/11/2026');
        fireEvent.keyDown(firstRowButton, { key: 'Escape' });
        expect(firstRowButton).toHaveAttribute('aria-pressed', 'false');

        fireEvent.click(screen.getByRole('button', { name: 'Thu gọn' }));
        expect(within(dailyBody).getAllByRole('row')).toHaveLength(14);
    });

    it('escapes formula-triggering CSV strings while keeping numbers unprefixed and defers blob URL revocation', async () => {
        const storage = new MemoryTokenStorage();
        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url.startsWith('/api/school/mood-summary')) {
                return jsonResponse({
                    school_id: 'sch_formula',
                    days: 30,
                    min_students: 10,
                    sufficient_sample: true,
                    unique_students: 12,
                    daily: [{ date: '2026-12-01', avg_mood: 4.0, checkin_count: 10 }],
                } satisfies SchoolMoodSummary);
            }
            if (url.startsWith('/api/school/heatmap')) {
                return jsonResponse({
                    school_id: 'sch_formula',
                    days: 30,
                    min_reporters: 10,
                    sufficient_sample: true,
                    distinct_reporters: 12,
                    total_cases: 15,
                    by_location: [
                        { key: '=HYPERLINK("https://evil.test","click")', count: 5 },
                        { key: '  +1+1', count: 4 },
                        { key: '-cmd', count: 3 },
                        { key: '@SUM(1,2)', count: 3 },
                    ],
                    by_time_bucket: [],
                    by_category: [],
                } satisfies SchoolHeatmap);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('stf_tok');

        let capturedBlob: Blob | null = null;
        const createObjectURLDescriptor = Object.getOwnPropertyDescriptor(URL, 'createObjectURL');
        const revokeObjectURLDescriptor = Object.getOwnPropertyDescriptor(URL, 'revokeObjectURL');
        const createObjectURLSpy = vi.fn((blob: Blob) => {
            capturedBlob = blob;
            return 'blob:analytics-csv';
        });
        const revokeObjectURLSpy = vi.fn();
        const anchorClickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {});

        Object.defineProperty(URL, 'createObjectURL', {
            configurable: true,
            writable: true,
            value: createObjectURLSpy,
        });
        Object.defineProperty(URL, 'revokeObjectURL', {
            configurable: true,
            writable: true,
            value: revokeObjectURLSpy,
        });

        try {
            render(
                <AnalyticsView
                    user={{ ...schoolStaffUser, school_id: 'sch_formula' }}
                    schools={[
                        {
                            ...sampleSchools[0],
                            id: 'sch_formula',
                            name: '\t=TRƯỜNG',
                        },
                    ]}
                    selectedSchoolId="sch_formula"
                    client={client}
                />,
            );

            const exportButton = await screen.findByRole('button', { name: 'Xuất CSV' });
            await waitFor(() => expect(exportButton).toBeEnabled());

            vi.useFakeTimers();
            fireEvent.click(exportButton);

            expect(createObjectURLSpy).toHaveBeenCalledTimes(1);
            expect(anchorClickSpy).toHaveBeenCalledTimes(1);
            expect(revokeObjectURLSpy).not.toHaveBeenCalled();

            vi.advanceTimersByTime(999);
            expect(revokeObjectURLSpy).not.toHaveBeenCalled();
            vi.advanceTimersByTime(1);
            expect(revokeObjectURLSpy).toHaveBeenCalledWith('blob:analytics-csv');
            vi.useRealTimers();

            expect(capturedBlob).not.toBeNull();
            const csvText = await new Promise<string>((resolve, reject) => {
                const reader = new FileReader();
                reader.onload = () => resolve(String(reader.result ?? ''));
                reader.onerror = () => reject(reader.error);
                reader.readAsText(capturedBlob!);
            });
            expect(csvText).toContain('Trường,"\'\t=TRƯỜNG (THPT)"');
            expect(csvText).toContain('Địa điểm,"\'=HYPERLINK(""https://evil.test"",""click"")",5,33');
            expect(csvText).toContain("Địa điểm,'  +1+1,4,27");
            expect(csvText).toContain("Địa điểm,'-cmd,3,20");
            expect(csvText).toContain('Địa điểm,"\'@SUM(1,2)",3,20');
            expect(csvText).toContain('Học sinh tham gia,12');
        } finally {
            vi.useRealTimers();
            anchorClickSpy.mockRestore();
            if (createObjectURLDescriptor) {
                Object.defineProperty(URL, 'createObjectURL', createObjectURLDescriptor);
            } else {
                Reflect.deleteProperty(URL, 'createObjectURL');
            }
            if (revokeObjectURLDescriptor) {
                Object.defineProperty(URL, 'revokeObjectURL', revokeObjectURLDescriptor);
            } else {
                Reflect.deleteProperty(URL, 'revokeObjectURL');
            }
        }
    });

    it('retries failed analytics requests from the inline alert action button and renders SVG focus rings', async () => {
        const storage = new MemoryTokenStorage();
        let shouldFail = true;

        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url.startsWith('/api/school/mood-summary')) {
                if (shouldFail) {
                    return jsonResponse({ error: 'server failure' }, 500);
                }
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    min_students: 10,
                    sufficient_sample: true,
                    unique_students: 14,
                    daily: [{ date: '2026-12-01', avg_mood: 5.0, checkin_count: 10 }],
                } satisfies SchoolMoodSummary);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');

        render(
            <AnalyticsView
                user={counselorUser}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={client}
            />,
        );

        expect(screen.queryByLabelText('Chọn trường xem thống kê')).not.toBeInTheDocument();

        const alert = await screen.findByRole('alert');
        const retryButton = within(alert).getByRole('button', { name: 'Thử lại' });
        expect(retryButton.closest('.alert-body')).not.toBeNull();

        shouldFail = false;
        fireEvent.click(retryButton);

        const chart = await screen.findByRole('group', {
            name: 'Biểu đồ xu hướng cảm xúc trung bình theo ngày (1 ngày đạt ngưỡng)',
        });
        expect(chart.querySelectorAll('.mood-point-focus-ring')).toHaveLength(1);
    });

    it('pins and unpins mood chart dates cleanly under StrictMode without impure state updaters', async () => {
        const storage = new MemoryTokenStorage();
        const moodData: SchoolMoodSummary = {
            school_id: 'sch_1',
            days: 30,
            min_students: 10,
            sufficient_sample: true,
            unique_students: 18,
            daily: [
                { date: '2026-12-01', avg_mood: 4.0, checkin_count: 10 },
                { date: '2026-12-02', avg_mood: 3.0, checkin_count: 12 },
            ],
        };
        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url.startsWith('/api/school/mood-summary')) {
                return jsonResponse(moodData);
            }
            return jsonResponse({}, 404);
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('cou_tok');
        const consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});

        try {
            render(
                <StrictMode>
                    <AnalyticsView
                        user={counselorUser}
                        schools={sampleSchools}
                        selectedSchoolId="sch_1"
                        client={client}
                    />
                </StrictMode>,
            );

            const dailyTable = await screen.findByRole('table', {
                name: 'Chi tiết mức cảm xúc theo ngày',
            });
            const dayButtons = within(dailyTable).getAllByRole('button');
            const firstDayButton = dayButtons[0];
            const secondDayButton = dayButtons[1];
            const readout = screen.getByRole('status');

            fireEvent.mouseEnter(firstDayButton);
            fireEvent.focus(firstDayButton);
            fireEvent.click(firstDayButton);
            expect(firstDayButton).toHaveAttribute('aria-pressed', 'true');
            expect(readout).toHaveTextContent('4.0 / 5');

            fireEvent.click(firstDayButton);
            expect(firstDayButton).toHaveAttribute('aria-pressed', 'false');
            expect(readout).not.toHaveTextContent('4.0 / 5');

            fireEvent.click(firstDayButton);
            expect(firstDayButton).toHaveAttribute('aria-pressed', 'true');
            fireEvent.click(secondDayButton);
            expect(firstDayButton).toHaveAttribute('aria-pressed', 'false');
            expect(secondDayButton).toHaveAttribute('aria-pressed', 'true');
            expect(readout).toHaveTextContent('3.0 / 5');

            expect(consoleErrorSpy).not.toHaveBeenCalled();
        } finally {
            consoleErrorSpy.mockRestore();
        }
    });

    it('escapes all CSV formula-injection vectors including zero-width prefixes, pipes, tabs, and semicolons', () => {
        expect(escapeCsvCell('=1+1')).toBe("'=1+1");
        expect(escapeCsvCell('+CMD')).toBe("'+CMD");
        expect(escapeCsvCell('-2+3')).toBe("'-2+3");
        expect(escapeCsvCell('@SUM(A1)')).toBe("'@SUM(A1)");
        expect(escapeCsvCell('|=1+1')).toBe("'|=1+1");
        expect(escapeCsvCell('\u200b=1+1')).toBe("'\u200b=1+1");
        expect(escapeCsvCell('\ufeff=1+1')).toBe("'\ufeff=1+1");
        expect(escapeCsvCell('\u0000=1+1')).toBe("'\u0000=1+1");
        expect(escapeCsvCell('ok\t=1+1')).toBe('"ok\t=1+1"');
        expect(escapeCsvCell('ok;=CMD')).toBe('"ok;=CMD"');
        expect(escapeCsvCell(42)).toBe('42');
    });

    it('isolates data by school/period scope during switches, resists check-in flooding in mood mean, filters <3 heatmap buckets, and disables export when daily is empty', async () => {
        const storage = new MemoryTokenStorage();
        let resolveSchool2: ((value: Response) => void) | null = null;
        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url.includes('school_id=sch_1') && url.includes('mood-summary')) {
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    min_students: 10,
                    sufficient_sample: true,
                    unique_students: 22,
                    daily: [
                        { date: '2026-12-01', avg_mood: 4.0, checkin_count: 10 },
                        { date: '2026-12-02', avg_mood: 2.0, checkin_count: 90 },
                    ],
                } satisfies SchoolMoodSummary);
            }
            if (url.includes('school_id=sch_1') && url.includes('heatmap')) {
                return jsonResponse({
                    school_id: 'sch_1',
                    days: 30,
                    min_reporters: 10,
                    sufficient_sample: true,
                    distinct_reporters: 11,
                    total_cases: 12,
                    by_location: [
                        { key: 'Sân trường', count: 5 },
                        { key: 'Lớp 10A2', count: 2 },
                    ],
                    by_time_bucket: [{ key: 'morning', count: 6 }],
                    by_category: [{ key: 'verbal', count: 6 }],
                } satisfies SchoolHeatmap);
            }
            if (url.includes('school_id=sch_2') && url.includes('mood-summary')) {
                return new Promise<Response>((resolve) => {
                    resolveSchool2 = resolve;
                });
            }
            if (url.includes('school_id=sch_2') && url.includes('heatmap')) {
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
                } satisfies SchoolHeatmap);
            }
            return jsonResponse({}, 404);
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        client.setToken('adm_tok');
        const globalAdmin: UserProfile = {
            id: 'adm_global',
            username: 'admin',
            name: 'Quản trị',
            role: 'admin',
            prefs: {},
            status: 'active',
        };

        const { rerender } = render(
            <AnalyticsView
                user={globalAdmin}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                client={client}
            />,
        );

        expect(await screen.findByText('3.0 / 5')).toBeInTheDocument();
        expect(screen.getByText('Sân trường')).toBeInTheDocument();
        expect(screen.queryByText('Lớp 10A2')).not.toBeInTheDocument();

        rerender(
            <AnalyticsView
                user={globalAdmin}
                schools={sampleSchools}
                selectedSchoolId="sch_2"
                client={client}
            />,
        );

        expect(screen.queryByText('Sân trường')).not.toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Xuất CSV' })).toBeDisabled();

        await waitFor(() => expect(resolveSchool2).not.toBeNull());
        resolveSchool2!(
            jsonResponse({
                school_id: 'sch_2',
                days: 30,
                min_students: 10,
                sufficient_sample: true,
                unique_students: 12,
                daily: [],
            } satisfies SchoolMoodSummary),
        );

        expect(
            await screen.findByText(/Đã đủ 10 học sinh, nhưng chưa có ngày nào/),
        ).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Xuất CSV' })).toBeDisabled();
    });
});
