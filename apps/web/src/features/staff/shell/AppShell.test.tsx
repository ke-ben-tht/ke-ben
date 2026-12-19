import '@testing-library/jest-dom/vitest';
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { CaseSSEEvent, School, UserProfile } from '../../../shared/types/api';
import { AppShell } from './AppShell';

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

const schoolStaffUser: UserProfile = {
    id: 'stf_1',
    username: 'co.mai',
    name: 'Cô Mai',
    role: 'school_staff',
    school_id: 'sch_1',
    school_name: 'THPT Nguyễn Du',
    prefs: {},
    status: 'active',
};

const counselorUser: UserProfile = {
    id: 'cou_1',
    username: 'tvv.linh',
    name: 'Cô Linh',
    role: 'counselor',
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

describe('AppShell', () => {
    it('shows live SSE status pill and disconnect/forbidden banners to school_staff', () => {
        const { rerender } = render(
            <AppShell
                user={schoolStaffUser}
                activeTab="cases"
                onTabChange={vi.fn()}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                onSelectSchool={vi.fn()}
                sseStatus="reconnecting"
                queueCount={3}
                urgentCount={1}
                onLogout={vi.fn()}
            >
                <div>Nội dung</div>
            </AppShell>,
        );

        expect(screen.getByText('Đang kết nối lại…')).toBeInTheDocument();
        expect(screen.getByText('Đang kết nối lại thông báo tự động…')).toBeInTheDocument();

        rerender(
            <AppShell
                user={schoolStaffUser}
                activeTab="cases"
                onTabChange={vi.fn()}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                onSelectSchool={vi.fn()}
                sseStatus="connected"
                queueCount={3}
                urgentCount={1}
                onLogout={vi.fn()}
            >
                <div>Nội dung</div>
            </AppShell>,
        );

        expect(screen.getByText('Trực tuyến')).toBeInTheDocument();
        expect(screen.queryByText('Đang kết nối lại thông báo tự động…')).not.toBeInTheDocument();

        rerender(
            <AppShell
                user={schoolStaffUser}
                activeTab="cases"
                onTabChange={vi.fn()}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                onSelectSchool={vi.fn()}
                sseStatus="forbidden"
                queueCount={3}
                urgentCount={1}
                onLogout={vi.fn()}
            >
                <div>Nội dung</div>
            </AppShell>,
        );

        expect(screen.getByRole('alert')).toHaveTextContent(
            'Chưa có quyền nhận thông báo tự động. Liên hệ quản trị viên hoặc bấm Làm mới.',
        );
    });

    it('keeps a persistent atomic assertive live region for Red alerts without empty alert roles', () => {
        const { rerender } = render(
            <AppShell
                user={counselorUser}
                activeTab="cases"
                onTabChange={vi.fn()}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                onSelectSchool={vi.fn()}
                sseStatus="connected"
                queueCount={2}
                urgentCount={1}
                liveAlert={null}
                onLogout={vi.fn()}
            >
                <div>Nội dung</div>
            </AppShell>,
        );

        const assertiveRegion = screen.getByTestId('live-red-alert-region');
        expect(assertiveRegion).toHaveAttribute('aria-live', 'assertive');
        expect(assertiveRegion).toHaveAttribute('aria-atomic', 'true');
        expect(assertiveRegion).toHaveTextContent('');
        expect(screen.queryByRole('alert')).not.toBeInTheDocument();

        const firstRedAlert: CaseSSEEvent = {
            type: 'red_case_created',
            case_id: 'cas_red_1',
            case_code: 'KB-RED1',
            lane: 'red',
            school_id: 'sch_1',
            created_at: '2026-12-03T10:00:00Z',
        };
        rerender(
            <AppShell
                user={counselorUser}
                activeTab="cases"
                onTabChange={vi.fn()}
                schools={sampleSchools}
                selectedSchoolId="sch_1"
                onSelectSchool={vi.fn()}
                sseStatus="connected"
                queueCount={3}
                urgentCount={2}
                liveAlert={firstRedAlert}
                onLogout={vi.fn()}
            >
                <div>Nội dung</div>
            </AppShell>,
        );

        expect(assertiveRegion).toHaveTextContent('Vụ việc khẩn mới — KB-RED1 — THPT Nguyễn Du');
        expect(screen.getByRole('alert')).toHaveTextContent('KB-RED1');
    });
});
