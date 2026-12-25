import '@testing-library/jest-dom/vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiClient, type TokenStorage } from '../../shared/api/client';
import { AppShell } from '../staff/shell/AppShell';
import { HoldButton } from '../../shared/components/HoldButton';
import { LaneBadge } from '../../shared/components/LaneBadge';
import { LoginView } from './LoginView';
import { StudentRegisterView } from './StudentRegisterView';
import { ThemeToggle, useTheme } from '../../shared/components/ThemeToggle';
import { runViewTransition } from '../../shared/motion';
import type { UserProfile } from '../../shared/types/api';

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

afterEach(() => {
    cleanup();
});

describe('LaneBadge', () => {
    it('renders accessible label and optional SLA hint for each triage lane', () => {
        render(
            <div>
                <LaneBadge lane="red" showSLAHint />
                <LaneBadge lane="orange" />
                <LaneBadge lane="yellow" />
                <LaneBadge lane="green" />
            </div>,
        );

        expect(screen.getByText('Làn Đỏ')).toBeInTheDocument();
        expect(screen.getByText('Khẩn (15 phút)')).toBeInTheDocument();
        expect(screen.getByText('Làn Cam')).toBeInTheDocument();
        expect(screen.getByText('Làn Vàng')).toBeInTheDocument();
        expect(screen.getByText('Làn Xanh')).toBeInTheDocument();
    });
});

describe('LoginView', () => {
    it('authenticates student role for the student web app and rejects unsupported roles', async () => {
        const storage = new MemoryTokenStorage();
        const calledUrls: string[] = [];
        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            calledUrls.push(url);
            if (url === '/api/auth/login') {
                return new Response(
                    JSON.stringify({
                        user: {
                            id: 'stu_1',
                            username: 'hs_an',
                            role: 'student',
                            prefs: {},
                            status: 'active',
                        },
                        token: 'student_token',
                    }),
                    { status: 200, headers: { 'Content-Type': 'application/json' } },
                );
            }
            return new Response(JSON.stringify({ status: 'logged_out' }), {
                status: 200,
                headers: { 'Content-Type': 'application/json' },
            });
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        const onAuthenticated = vi.fn();
        const onRegisterStudent = vi.fn();

        render(
            <LoginView
                client={client}
                onAuthenticated={onAuthenticated}
                onRegisterStudent={onRegisterStudent}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: /Đăng ký bằng mã mời/ }));
        expect(onRegisterStudent).toHaveBeenCalledTimes(1);

        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'hs_an' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'matkhau123' } });
        fireEvent.click(screen.getByRole('button', { name: 'Đăng nhập' }));

        await waitFor(() => {
            expect(onAuthenticated).toHaveBeenCalledWith(
                expect.objectContaining({ id: 'stu_1', role: 'student' }),
                'student_token',
            );
        });

        expect(calledUrls).toEqual(['/api/auth/login']);
        expect(client.getToken()).toBe('student_token');
    });

    it('moves focus from username to password on Enter without submitting', () => {
        const fetchMock = vi.fn<typeof fetch>();
        const client = new ApiClient({ fetch: fetchMock, storage: new MemoryTokenStorage() });

        render(<LoginView client={client} onAuthenticated={vi.fn()} />);

        const usernameInput = screen.getByLabelText('Tên đăng nhập');
        const passwordInput = screen.getByLabelText('Mật khẩu');
        usernameInput.focus();
        fireEvent.change(usernameInput, { target: { value: 'hs_an' } });
        fireEvent.keyDown(usernameInput, { key: 'Enter', code: 'Enter' });

        expect(passwordInput).toHaveFocus();
        expect(screen.queryByRole('alert')).not.toBeInTheDocument();
        expect(fetchMock).not.toHaveBeenCalled();
    });

    it('authenticates counselor users cleanly and surfaces 401/429 errors', async () => {
        const storage = new MemoryTokenStorage();
        let mode: '401' | '429' | 'ok' = '401';

        const fetchMock = vi.fn<typeof fetch>(async () => {
            if (mode === '401') {
                return new Response(JSON.stringify({ error: 'invalid username or password' }), {
                    status: 401,
                    headers: { 'Content-Type': 'application/json' },
                });
            }
            if (mode === '429') {
                return new Response(JSON.stringify({ error: 'rate limit exceeded' }), {
                    status: 429,
                    headers: { 'Content-Type': 'application/json' },
                });
            }
            return new Response(
                JSON.stringify({
                    user: {
                        id: 'cou_1',
                        username: 'tvv.linh',
                        name: 'Cô Linh',
                        role: 'counselor',
                        prefs: {},
                        status: 'active',
                    },
                    token: 'cou_tok',
                }),
                { status: 200, headers: { 'Content-Type': 'application/json' } },
            );
        });

        const client = new ApiClient({ fetch: fetchMock, storage });
        const onAuthenticated = vi.fn();
        render(<LoginView client={client} onAuthenticated={onAuthenticated} />);

        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'tvv.linh' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'sai' } });
        fireEvent.click(screen.getByRole('button', { name: 'Đăng nhập' }));

        await waitFor(() => {
            expect(screen.getByRole('alert')).toHaveTextContent('Sai tên đăng nhập hoặc mật khẩu.');
        });

        mode = '429';
        fireEvent.click(screen.getByRole('button', { name: 'Đăng nhập' }));
        await waitFor(() => {
            expect(screen.getByRole('alert')).toHaveTextContent('quá nhanh');
        });

        mode = 'ok';
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'dungroi' } });
        fireEvent.click(screen.getByRole('button', { name: 'Đăng nhập' }));
        await waitFor(() => {
            expect(onAuthenticated).toHaveBeenCalledTimes(1);
        });
    });

    it('syncs updated initialNotice props when already mounted', () => {
        const client = new ApiClient({
            fetch: vi.fn<typeof fetch>(),
            storage: new MemoryTokenStorage(),
        });
        const { rerender } = render(
            <LoginView client={client} initialNotice={null} onAuthenticated={vi.fn()} />,
        );
        expect(screen.queryByRole('alert')).not.toBeInTheDocument();

        rerender(
            <LoginView
                client={client}
                initialNotice="Phiên đăng nhập đã hết hạn. Vui lòng đăng nhập lại."
                onAuthenticated={vi.fn()}
            />,
        );
        expect(screen.getByRole('alert')).toHaveTextContent('Phiên đăng nhập đã hết hạn.');
    });

    it('authenticates admin users and forwards session to portal', async () => {
        const storage = new MemoryTokenStorage();
        const fetchMock = vi.fn<typeof fetch>(async () =>
            new Response(
                JSON.stringify({
                    user: {
                        id: 'adm_1',
                        username: 'admin.web',
                        name: 'Quản trị viên',
                        role: 'admin',
                        prefs: {},
                        status: 'active',
                    },
                    token: 'adm_tok',
                }),
                { status: 200, headers: { 'Content-Type': 'application/json' } },
            ),
        );
        const client = new ApiClient({ fetch: fetchMock, storage });
        const onAuthenticated = vi.fn();

        render(<LoginView client={client} onAuthenticated={onAuthenticated} />);

        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'admin.web' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'admin123' } });
        fireEvent.click(screen.getByRole('button', { name: 'Đăng nhập' }));

        await waitFor(() => {
            expect(onAuthenticated).toHaveBeenCalledWith(
                expect.objectContaining({ id: 'adm_1', role: 'admin' }),
                'adm_tok',
            );
        });
    });

    it('keeps unsupported role message even when logout fails', async () => {
        const storage = new MemoryTokenStorage();
        const fetchMock = vi.fn<typeof fetch>(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url.includes('/logout')) {
                return new Response(JSON.stringify({ error: 'boom' }), { status: 500 });
            }
            return new Response(
                JSON.stringify({
                    user: {
                        id: 'ext_1',
                        username: 'external',
                        name: 'Khác',
                        role: 'parent',
                        prefs: {},
                        status: 'active',
                    },
                    token: 'ext_tok',
                }),
                { status: 200, headers: { 'Content-Type': 'application/json' } },
            );
        });
        const client = new ApiClient({ fetch: fetchMock, storage });
        const onAuthenticated = vi.fn();

        render(<LoginView client={client} onAuthenticated={onAuthenticated} />);

        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: 'external' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu'), { target: { value: 'secret123' } });
        fireEvent.click(screen.getByRole('button', { name: 'Đăng nhập' }));

        await waitFor(() => {
            expect(screen.getByRole('alert')).toHaveTextContent('Tài khoản không hỗ trợ trên web.');
        });
        expect(onAuthenticated).not.toHaveBeenCalled();
    });

    it('peeks while typing password, looks away on pause or hover, and closes eyes when revealed', () => {
        const originalMatchMedia = window.matchMedia;
        Object.defineProperty(window, 'matchMedia', {
            configurable: true,
            writable: true,
            value: (query: string) => ({
                matches: query === '(prefers-reduced-motion: no-preference)',
                media: query,
                onchange: null,
                addEventListener: vi.fn(),
                removeEventListener: vi.fn(),
                addListener: vi.fn(),
                removeListener: vi.fn(),
                dispatchEvent: vi.fn(),
            }),
        });

        vi.useFakeTimers();
        const client = new ApiClient({
            fetch: vi.fn<typeof fetch>(),
            storage: new MemoryTokenStorage(),
        });

        try {
            const { container } = render(
                <LoginView
                    client={client}
                    initialNotice="Nhắc nhẹ"
                    onAuthenticated={vi.fn()}
                />,
            );

            const artwork = container.querySelector('.shield-artwork') as HTMLDivElement;
            const eyesMove = container.querySelector('[data-shield-eyes-move]') as SVGGElement;
            const eyesBlink = container.querySelector('[data-shield-eyes-blink]') as SVGGElement;
            const eyesClosed = container.querySelector('[data-shield-eyes-closed]') as SVGGElement;
            const smileScale = container.querySelector('[data-shield-smile-scale]') as SVGGElement;
            expect(artwork).toBeInTheDocument();
            expect(eyesClosed).toBeInTheDocument();

            const parseTranslate = (transform: string) => {
                const match = /translate3d\(\s*([-\d.]+)px,\s*([-\d.]+)px/.exec(transform);
                return match ? { x: Number(match[1]), y: Number(match[2]) } : { x: 0, y: 0 };
            };
            const parseScaleX = (transform: string) => {
                const match = /scale\(\s*([-\d.]+)/.exec(transform);
                return match ? Number(match[1]) : 1;
            };

            vi.spyOn(artwork, 'getBoundingClientRect').mockReturnValue({
                left: 100,
                top: 50,
                right: 216,
                bottom: 166,
                width: 116,
                height: 116,
                x: 100,
                y: 50,
                toJSON: () => ({}),
            });

            const passwordInput = screen.getByLabelText('Mật khẩu') as HTMLInputElement;
            fireEvent.focus(passwordInput);
            fireEvent.change(passwordInput, { target: { value: 'matkhau' } });
            act(() => {
                vi.advanceTimersByTime(420);
            });
            expect(parseTranslate(eyesMove.style.transform).y).toBeCloseTo(36, 0);

            act(() => {
                vi.advanceTimersByTime(650);
            });
            expect(parseTranslate(eyesMove.style.transform).y).toBeLessThan(0);
            expect(parseScaleX(smileScale.style.transform)).toBeLessThan(1);

            fireEvent.change(passwordInput, { target: { value: 'matkhau1' } });
            act(() => {
                vi.advanceTimersByTime(420);
            });
            expect(parseTranslate(eyesMove.style.transform).y).toBeCloseTo(36, 0);

            const dispatchPointer = (clientX: number, clientY: number) => {
                const event = new Event('pointermove', { bubbles: true });
                Object.defineProperties(event, {
                    clientX: { value: clientX },
                    clientY: { value: clientY },
                    pointerType: { value: 'mouse' },
                });
                window.dispatchEvent(event);
            };

            act(() => {
                dispatchPointer(180, 108);
                vi.advanceTimersByTime(450);
            });
            const hoverAwayLeft = parseTranslate(eyesMove.style.transform);
            expect(hoverAwayLeft.x).toBeLessThan(0);
            expect(hoverAwayLeft.y).toBeLessThan(0);

            act(() => {
                vi.advanceTimersByTime(450);
                dispatchPointer(130, 108);
                vi.advanceTimersByTime(450);
            });
            const hoverFlipRight = parseTranslate(eyesMove.style.transform);
            expect(hoverFlipRight.x).toBeGreaterThan(0);
            expect(hoverFlipRight.y).toBeLessThan(0);

            fireEvent.click(screen.getByRole('button', { name: 'Hiện mật khẩu' }));
            act(() => {
                vi.advanceTimersByTime(600);
            });
            const revealedEyeX = parseTranslate(eyesMove.style.transform).x;
            expect(eyesBlink.style.opacity).toBe('0');
            expect(eyesClosed.style.opacity).toBe('1');

            fireEvent.change(passwordInput, { target: { value: 'matkhau1234567890' } });
            act(() => {
                vi.advanceTimersByTime(300);
            });
            expect(parseTranslate(eyesMove.style.transform).x).toBeCloseTo(revealedEyeX, 0);

            fireEvent.click(screen.getByRole('button', { name: 'Ẩn mật khẩu' }));
            act(() => {
                vi.advanceTimersByTime(420);
            });
            expect(eyesBlink.style.opacity).toBe('1');
            expect(eyesClosed.style.opacity).toBe('0');
            expect(parseTranslate(eyesMove.style.transform).y).toBeCloseTo(36, 0);

            fireEvent.blur(passwordInput);
            fireEvent.click(screen.getByRole('button', { name: 'Hiện mật khẩu' }));
            act(() => {
                vi.advanceTimersByTime(500);
            });
            expect(eyesBlink.style.opacity).toBe('0');
            expect(eyesClosed.style.opacity).toBe('1');

            fireEvent.click(screen.getByRole('button', { name: 'Ẩn mật khẩu' }));
            act(() => {
                vi.advanceTimersByTime(500);
            });
            expect(eyesBlink.style.opacity).toBe('1');
            expect(eyesClosed.style.opacity).toBe('0');
        } finally {
            vi.useRealTimers();
            Object.defineProperty(window, 'matchMedia', {
                configurable: true,
                writable: true,
                value: originalMatchMedia,
            });
        }
    });
});

describe('StudentRegisterView', () => {
    it('wires aria-describedby on confirm password mismatch and exposes mobile enterKeyHint attributes', () => {
        render(<StudentRegisterView onAuthenticated={vi.fn()} onBackToLogin={vi.fn()} />);

        expect(screen.getByLabelText('Mã mời của trường')).toHaveAttribute('enterkeyhint', 'next');
        expect(screen.getByLabelText('Tên đăng nhập')).toHaveAttribute('enterkeyhint', 'next');
        expect(screen.getByLabelText(/Tên hiển thị/)).toHaveAttribute('enterkeyhint', 'next');
        expect(screen.getByLabelText(/Mật khẩu \(tối thiểu/)).toHaveAttribute('enterkeyhint', 'next');

        const confirmInput = screen.getByLabelText('Nhập lại mật khẩu');
        expect(confirmInput).toHaveAttribute('enterkeyhint', 'done');
        expect(confirmInput).not.toHaveAttribute('aria-describedby');

        fireEvent.change(screen.getByLabelText(/Mật khẩu \(tối thiểu/), {
            target: { value: 'secret123' },
        });
        fireEvent.change(confirmInput, {
            target: { value: 'secret999' },
        });

        expect(confirmInput).toHaveAttribute('aria-invalid', 'true');
        expect(confirmInput).toHaveAttribute('aria-describedby', 'register-confirm-mismatch');
        expect(document.getElementById('register-confirm-mismatch')).toHaveTextContent(
            'Mật khẩu nhập lại không khớp.',
        );
    });
});

describe('AppShell', () => {
    it('renders counselor SSE badge and school switcher, and adapts tab label for school_staff', () => {
        const counselor: UserProfile = {
            id: 'cou_1',
            username: 'tvv.linh',
            name: 'Cô Linh',
            role: 'counselor',
            prefs: {},
            status: 'active',
        };

        const onSelectSchool = vi.fn();
        const { rerender } = render(
            <AppShell
                user={counselor}
                activeTab="cases"
                onTabChange={() => {}}
                schools={[
                    {
                        id: 'sch_1',
                        name: 'THPT Nguyễn Du',
                        level: 'thpt',
                        sla_orange_mins: 240,
                        sla_yellow_mins: 1440,
                        created_at: '2026-12-01T00:00:00Z',
                    },
                ]}
                selectedSchoolId=""
                onSelectSchool={onSelectSchool}
                sseStatus="connected"
                queueCount={4}
                onLogout={() => {}}
            >
                <div>Nội dung thử nghiệm</div>
            </AppShell>,
        );

        expect(screen.getByText('Trực tuyến')).toBeInTheDocument();
        expect(screen.getByText('Vụ việc')).toBeInTheDocument();

        fireEvent.change(screen.getByLabelText('Chọn trường'), {
            target: { value: 'sch_1' },
        });
        expect(onSelectSchool).toHaveBeenCalledWith('sch_1');

        const staff: UserProfile = {
            id: 'stf_1',
            username: 'thay.nam',
            name: 'Thầy Nam',
            role: 'school_staff',
            school_id: 'sch_1',
            prefs: {},
            status: 'active',
        };

        rerender(
            <AppShell
                user={staff}
                activeTab="cases"
                onTabChange={() => {}}
                schools={[]}
                selectedSchoolId=""
                onSelectSchool={() => {}}
                onLogout={() => {}}
            >
                <div>Nội dung trường</div>
            </AppShell>,
        );

        expect(screen.queryByText('Trực tuyến')).not.toBeInTheDocument();
        expect(screen.getByText('Vụ việc')).toBeInTheDocument();
        expect(screen.getByText('Nhà trường')).toBeInTheDocument();
        expect(screen.getByText('Thầy Nam')).toBeInTheDocument();
        expect(document.querySelector('.role-pill')).not.toBeInTheDocument();
    });

    it('uses .live-red-banner only for red alerts and calm .alert-info for non-red case_message alerts', () => {
        const counselor: UserProfile = {
            id: 'cou_1',
            username: 'tvv.linh',
            name: 'Cô Linh',
            role: 'counselor',
            prefs: {},
            status: 'active',
        };

        const { rerender } = render(
            <AppShell
                user={counselor}
                activeTab="cases"
                onTabChange={() => {}}
                schools={[]}
                selectedSchoolId=""
                onSelectSchool={() => {}}
                liveAlert={{
                    type: 'case_message',
                    case_id: 'cas_org',
                    case_code: 'KB-ORG001',
                    school_id: 'sch_1',
                    lane: 'orange',
                    sender_role: 'student',
                    created_at: '2026-12-03T09:00:00Z',
                }}
                onLogout={() => {}}
            >
                <div>Nội dung</div>
            </AppShell>,
        );

        const alertBanner = screen
            .getAllByRole('status')
            .find((el) => el.textContent?.includes('Tin nhắn mới'))!;
        expect(alertBanner).toHaveClass('alert', 'alert-info');
        expect(alertBanner).not.toHaveClass('live-red-banner');

        rerender(
            <AppShell
                user={counselor}
                activeTab="cases"
                onTabChange={() => {}}
                schools={[]}
                selectedSchoolId=""
                onSelectSchool={() => {}}
                liveAlert={{
                    type: 'red_case_escalated',
                    case_id: 'cas_org',
                    case_code: 'KB-ORG001',
                    school_id: 'sch_1',
                    lane: 'orange',
                    created_at: '2026-12-03T09:04:00Z',
                }}
                onLogout={() => {}}
            >
                <div>Nội dung</div>
            </AppShell>,
        );

        const escalatedBanner = screen.getByRole('alert');
        expect(escalatedBanner).toHaveTextContent('Vụ việc lên mức khẩn');
        expect(escalatedBanner).toHaveClass('live-red-banner');
        expect(escalatedBanner).not.toHaveClass('alert-info');

        rerender(
            <AppShell
                user={counselor}
                activeTab="cases"
                onTabChange={() => {}}
                schools={[]}
                selectedSchoolId=""
                onSelectSchool={() => {}}
                liveAlert={{
                    type: 'red_case_created',
                    case_id: 'cas_red',
                    case_code: 'KB-RED001',
                    school_id: 'sch_1',
                    lane: 'red',
                    created_at: '2026-12-03T09:05:00Z',
                }}
                onLogout={() => {}}
            >
                <div>Nội dung</div>
            </AppShell>,
        );

        const redBanner = screen.getByRole('alert');
        expect(redBanner).toHaveTextContent('Vụ việc khẩn mới');
        expect(redBanner).toHaveClass('live-red-banner');
        expect(redBanner).not.toHaveClass('alert-info');
    });

    it('renders admin shell with grouped sidebar tabs, utility controls in sidebar footer, and contextual school selector', () => {
        const adminUser: UserProfile = {
            id: 'adm_1',
            username: 'admin.web',
            name: 'Quản trị viên A',
            role: 'admin',
            prefs: {},
            status: 'active',
        };

        const onSelectSchool = vi.fn();
        const { rerender } = render(
            <AppShell
                user={adminUser}
                activeTab="users"
                onTabChange={() => {}}
                schools={[
                    {
                        id: 'sch_1',
                        name: 'THPT Nguyễn Du',
                        level: 'thpt',
                        sla_orange_mins: 240,
                        sla_yellow_mins: 1440,
                        created_at: '2026-12-01T00:00:00Z',
                    },
                ]}
                selectedSchoolId=""
                onSelectSchool={onSelectSchool}
                onLogout={() => {}}
                themeToggle={<button type="button" aria-label="Giao diện tối">Tối</button>}
            >
                <div>Nội dung quản trị</div>
            </AppShell>,
        );

        const topbar = screen.getByRole('banner');
        const sidebar = screen.getByRole('complementary');

        expect(within(topbar).getByText('Quản trị')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Tài khoản' })).toHaveAttribute(
            'aria-current',
            'page',
        );
        expect(screen.getByRole('button', { name: /Trường học/ })).toBeInTheDocument();
        expect(screen.queryByText('Trực tuyến')).not.toBeInTheDocument();

        expect(within(topbar).queryByRole('button', { name: 'Đăng xuất' })).not.toBeInTheDocument();
        expect(within(topbar).queryByRole('button', { name: 'Giao diện tối' })).not.toBeInTheDocument();
        expect(within(topbar).queryByLabelText('Chọn trường')).not.toBeInTheDocument();

        expect(within(sidebar).getByRole('button', { name: 'Đăng xuất' })).toBeInTheDocument();
        expect(within(sidebar).getByRole('button', { name: 'Giao diện tối' })).toBeInTheDocument();
        expect(within(sidebar).getByText('Quản lý')).toBeInTheDocument();
        expect(within(sidebar).getByText('Quản trị viên A')).toBeInTheDocument();
        expect(within(sidebar).getByText('@admin.web')).toBeInTheDocument();

        rerender(
            <AppShell
                user={adminUser}
                activeTab="cases"
                onTabChange={() => {}}
                schools={[
                    {
                        id: 'sch_1',
                        name: 'THPT Nguyễn Du',
                        level: 'thpt',
                        sla_orange_mins: 240,
                        sla_yellow_mins: 1440,
                        created_at: '2026-12-01T00:00:00Z',
                    },
                ]}
                selectedSchoolId=""
                onSelectSchool={onSelectSchool}
                onLogout={() => {}}
            >
                <div>Nội dung vụ việc</div>
            </AppShell>,
        );

        fireEvent.change(within(topbar).getByLabelText('Chọn trường'), {
            target: { value: 'sch_1' },
        });
        expect(onSelectSchool).toHaveBeenCalledWith('sch_1');

        const navbarImages = Array.from(document.querySelectorAll('.topbar-brand img')).map((img) =>
            img.getAttribute('src'),
        );
        expect(navbarImages).toEqual(['/brand-light.png', '/brand-tinted.png']);
    });

    it('renders accessible offline/SSE recovery and 403 permission banners, handles case_updated, and aligns Analytics school picker', () => {
        const counselor: UserProfile = {
            id: 'cou_1',
            username: 'tvv.linh',
            name: 'Cô Linh',
            role: 'counselor',
            prefs: {},
            status: 'active',
        };
        const schools = [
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
        const onRefreshQueue = vi.fn();

        const { rerender } = render(
            <AppShell
                user={counselor}
                activeTab="analytics"
                onTabChange={() => {}}
                schools={schools}
                selectedSchoolId=""
                onSelectSchool={() => {}}
                sseStatus="disconnected"
                onRefreshQueue={onRefreshQueue}
                liveAlert={{
                    type: 'case_updated',
                    case_id: 'cas_1',
                    case_code: 'KB-UPD1',
                    school_id: 'sch_1',
                    lane: 'orange',
                    created_at: '2026-12-03T10:00:00Z',
                }}
                onLogout={() => {}}
            >
                <div>Nội dung phân tích</div>
            </AppShell>,
        );

        const schoolSelect = screen.getByLabelText('Chọn trường') as HTMLSelectElement;
        expect(schoolSelect.value).toBe('sch_1');
        expect(
            Array.from(schoolSelect.options).some((option) => option.value === ''),
        ).toBe(false);

        const recoveryBanner = screen
            .getAllByRole('status')
            .find((el) => el.textContent?.includes('Mất kết nối. Chưa nhận thông báo tự động.'))!;
        expect(recoveryBanner).toHaveAttribute('aria-live', 'polite');
        expect(screen.getByText('Vụ việc vừa cập nhật')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Làm mới' }));
        expect(onRefreshQueue).toHaveBeenCalledTimes(1);

        rerender(
            <AppShell
                user={counselor}
                activeTab="cases"
                onTabChange={() => {}}
                schools={schools}
                selectedSchoolId=""
                onSelectSchool={() => {}}
                sseStatus="forbidden"
                isOffline
                onRefreshQueue={onRefreshQueue}
                onLogout={() => {}}
            >
                <div>Nội dung vụ việc</div>
            </AppShell>,
        );

        expect(screen.getByRole('alert')).toHaveTextContent(
            'Chưa có quyền nhận thông báo tự động',
        );
        expect(
            screen.getByText('Mất mạng. Dữ liệu có thể cũ.'),
        ).toBeInTheDocument();
        expect(schoolSelect.value).toBe('');
    });
});

describe('ThemeToggle favicon & dark-mode asset sync', () => {
    it('defaults to light favicons and switches to tinted assets when dark mode is enabled', () => {
        try {
            window.localStorage?.removeItem?.('keben_web_theme');
        } catch {
        }
        const svgLink = document.createElement('link');
        svgLink.rel = 'icon';
        svgLink.dataset.themeFavicon = 'svg';
        svgLink.href = '/favicon.svg';
        const icoLink = document.createElement('link');
        icoLink.rel = 'shortcut icon';
        icoLink.dataset.themeFavicon = 'ico';
        icoLink.href = '/favicon.ico';
        const themeMeta = document.createElement('meta');
        themeMeta.name = 'theme-color';
        themeMeta.setAttribute('data-theme-color', '');
        themeMeta.content = '#f9f7f5';
        document.head.append(svgLink, icoLink, themeMeta);

        function Harness() {
            const { isDark, toggleTheme } = useTheme();
            return <ThemeToggle isDark={isDark} onToggle={toggleTheme} />;
        }

        try {
            vi.useFakeTimers();
            render(<Harness />);
            expect(document.documentElement.dataset.theme).toBe('light');
            expect(svgLink.getAttribute('href')).toBe('/favicon.svg');
            expect(icoLink.getAttribute('href')).toBe('/favicon.ico');
            expect(themeMeta.getAttribute('content')).toBe('#f9f7f5');
            expect(document.querySelector('.theme-toggle-icon--enter')).not.toBeInTheDocument();

            fireEvent.click(screen.getByRole('button', { name: 'Giao diện tối' }));
            expect(document.documentElement.dataset.theme).toBe('dark');
            expect(document.documentElement.classList.contains('theme-transition')).toBe(false);
            expect(document.querySelector('.theme-toggle-icon--enter')).toBeInTheDocument();
            expect(svgLink.getAttribute('href')).toBe('/favicon-tinted.svg');
            expect(icoLink.getAttribute('href')).toBe('/favicon-tinted.ico');
            expect(themeMeta.getAttribute('content')).toBe('#121318');
        } finally {
            vi.useRealTimers();
            svgLink.remove();
            icoLink.remove();
            themeMeta.remove();
            document.documentElement.classList.remove('theme-transition');
            try {
                window.localStorage?.removeItem?.('keben_web_theme');
            } catch {
            }
            delete document.documentElement.dataset.theme;
        }
    });

    it('uses circular startViewTransition clip-path reveal when supported by browser', async () => {
        const animateSpy = vi.fn();
        const originalAnimate = document.documentElement.animate;
        Object.defineProperty(document.documentElement, 'animate', {
            configurable: true,
            writable: true,
            value: animateSpy,
        });

        const startViewTransitionSpy = vi.fn((callback: () => void) => {
            callback();
            return {
                ready: Promise.resolve(),
            };
        });
        Object.defineProperty(document, 'startViewTransition', {
            configurable: true,
            writable: true,
            value: startViewTransitionSpy,
        });

        function Harness() {
            const { isDark, toggleTheme } = useTheme();
            return <ThemeToggle isDark={isDark} onToggle={toggleTheme} />;
        }

        try {
            render(<Harness />);
            fireEvent.click(screen.getByRole('button', { name: 'Giao diện tối' }), {
                detail: 1,
                clientX: 480,
                clientY: 24,
            });

            expect(startViewTransitionSpy).toHaveBeenCalledTimes(1);
            expect(document.documentElement.dataset.theme).toBe('dark');

            await Promise.resolve();
            expect(animateSpy).toHaveBeenCalledWith(
                expect.objectContaining({
                    clipPath: [
                        'circle(0px at 480px 24px)',
                        expect.stringMatching(/^circle\(.+px at 480px 24px\)$/),
                    ],
                }),
                expect.objectContaining({
                    duration: 420,
                    pseudoElement: '::view-transition-new(root)',
                }),
            );
        } finally {
            Reflect.deleteProperty(document, 'startViewTransition');
            Object.defineProperty(document.documentElement, 'animate', {
                configurable: true,
                writable: true,
                value: originalAnimate,
            });
            try {
                window.localStorage?.removeItem?.('keben_web_theme');
            } catch {
            }
            delete document.documentElement.dataset.theme;
            delete document.documentElement.dataset.transition;
        }
    });

    it('applies directional workspace-page-stage classes on tab changes and route view transitions', async () => {
        const adminUser: UserProfile = {
            id: 'adm_2',
            username: 'admin.nav',
            name: 'Quản trị',
            role: 'admin',
            prefs: {},
            status: 'active',
        };

        const { rerender } = render(
            <AppShell
                user={adminUser}
                activeTab="cases"
                onTabChange={() => {}}
                schools={[]}
                selectedSchoolId=""
                onSelectSchool={() => {}}
                onLogout={() => {}}
            >
                <div>Trang vụ việc</div>
            </AppShell>,
        );

        const stageInitial = document.querySelector('.workspace-page-stage');
        expect(stageInitial).toHaveClass('workspace-page-stage--initial');

        rerender(
            <AppShell
                user={adminUser}
                activeTab="users"
                onTabChange={() => {}}
                schools={[]}
                selectedSchoolId=""
                onSelectSchool={() => {}}
                onLogout={() => {}}
            >
                <div>Trang tài khoản</div>
            </AppShell>,
        );
        expect(document.querySelector('.workspace-page-stage')).toHaveClass(
            'workspace-page-stage--forward',
        );

        rerender(
            <AppShell
                user={adminUser}
                activeTab="analytics"
                onTabChange={() => {}}
                schools={[]}
                selectedSchoolId=""
                onSelectSchool={() => {}}
                onLogout={() => {}}
            >
                <div>Trang thống kê</div>
            </AppShell>,
        );
        expect(document.querySelector('.workspace-page-stage')).toHaveClass(
            'workspace-page-stage--backward',
        );

        const finishResolve: { fn?: () => void } = {};
        const finishedPromise = new Promise<void>((resolve) => {
            finishResolve.fn = resolve;
        });
        const startViewTransitionSpy = vi.fn((callback: () => void) => {
            callback();
            return {
                ready: Promise.resolve(),
                finished: finishedPromise,
            };
        });
        Object.defineProperty(document, 'startViewTransition', {
            configurable: true,
            writable: true,
            value: startViewTransitionSpy,
        });

        try {
            const updated = vi.fn();
            const started = runViewTransition('route', updated);
            expect(started).toBe(true);
            expect(updated).toHaveBeenCalledTimes(1);
            expect(document.documentElement.dataset.transition).toBe('route');

            finishResolve.fn?.();
            await Promise.resolve();
            await Promise.resolve();
            expect(document.documentElement.dataset.transition).toBeUndefined();
        } finally {
            Reflect.deleteProperty(document, 'startViewTransition');
            delete document.documentElement.dataset.transition;
        }
    });

    it('supports synthetic HoldButton click without double-tap, immediate resetAfter<=0, matching keyUp, and AppShell mobile drawer dialog + trap', () => {
        vi.useFakeTimers();
        const onTap = vi.fn();
        const onHold = vi.fn();
        try {
            const { unmount } = render(
                <HoldButton holdTime={500} resetAfter={0} onTap={onTap} onHold={onHold}>
                    Báo khẩn
                </HoldButton>,
            );
            const holdButton = screen.getByRole('button', { name: /Báo khẩn/ });

            fireEvent.click(holdButton);
            expect(onTap).toHaveBeenCalledTimes(1);

            fireEvent.pointerDown(holdButton, { button: 0, isPrimary: true, pointerId: 1 });
            fireEvent.pointerUp(holdButton, { pointerId: 1 });
            fireEvent.click(holdButton);
            expect(onTap).toHaveBeenCalledTimes(2);

            fireEvent.keyDown(holdButton, { key: ' ' });
            fireEvent.keyUp(holdButton, { key: 'Enter' });
            expect(holdButton).toHaveAttribute('data-phase', 'holding');

            act(() => {
                vi.advanceTimersByTime(650);
            });
            expect(onHold).toHaveBeenCalledTimes(1);
            expect(holdButton).toHaveAttribute('data-phase', 'idle');
            unmount();
        } finally {
            vi.useRealTimers();
        }

        const mobileMedia = Object.assign(new EventTarget(), { matches: true });
        const originalMatchMedia = window.matchMedia;
        Object.defineProperty(window, 'matchMedia', {
            configurable: true,
            writable: true,
            value: (query: string) =>
                query === '(max-width: 960px)'
                    ? mobileMedia
                    : Object.assign(new EventTarget(), { matches: false }),
        });

        const adminUser: UserProfile = {
            id: 'adm_mob',
            username: 'admin.mob',
            name: 'Quản trị',
            role: 'admin',
            prefs: {},
            status: 'active',
        };
        try {
            render(
                <AppShell
                    user={adminUser}
                    activeTab="cases"
                    onTabChange={vi.fn()}
                    schools={[]}
                    selectedSchoolId=""
                    onSelectSchool={vi.fn()}
                    onLogout={vi.fn()}
                >
                    <div>Nội dung</div>
                </AppShell>,
            );

            fireEvent.click(screen.getByRole('button', { name: 'Mở thanh điều hướng' }));
            const drawer = screen.getByRole('dialog', { name: 'Điều hướng chính' });
            expect(drawer).toHaveAttribute('aria-modal', 'true');

            const closeBtn = within(drawer).getByRole('button', { name: 'Đóng menu' });
            const logoutBtn = within(drawer).getByRole('button', { name: 'Đăng xuất' });
            closeBtn.focus();
            fireEvent.keyDown(window, { key: 'Tab', shiftKey: true });
            expect(document.activeElement).toBe(logoutBtn);
            fireEvent.keyDown(window, { key: 'Tab' });
            expect(document.activeElement).toBe(closeBtn);

            act(() => {
                mobileMedia.matches = false;
                mobileMedia.dispatchEvent(new Event('change'));
            });
            expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
        } finally {
            Object.defineProperty(window, 'matchMedia', {
                configurable: true,
                writable: true,
                value: originalMatchMedia,
            });
        }
    });
});

describe('StudentRegisterView', () => {
    it('wires aria-describedby on confirm password mismatch and exposes mobile enterKeyHint attributes', () => {
        render(<StudentRegisterView onAuthenticated={vi.fn()} onBackToLogin={vi.fn()} />);

        expect(screen.getByLabelText('Mã mời của trường')).toHaveAttribute('enterkeyhint', 'next');
        expect(screen.getByLabelText('Tên đăng nhập')).toHaveAttribute('enterkeyhint', 'next');
        expect(screen.getByLabelText(/Tên hiển thị/)).toHaveAttribute('enterkeyhint', 'next');
        expect(screen.getByLabelText(/Mật khẩu \(tối thiểu/)).toHaveAttribute('enterkeyhint', 'next');

        const confirmInput = screen.getByLabelText('Nhập lại mật khẩu');
        expect(confirmInput).toHaveAttribute('enterkeyhint', 'done');
        expect(confirmInput).not.toHaveAttribute('aria-describedby');

        fireEvent.change(screen.getByLabelText(/Mật khẩu \(tối thiểu/), {
            target: { value: 'secret123' },
        });
        fireEvent.change(confirmInput, {
            target: { value: 'secret999' },
        });

        expect(confirmInput).toHaveAttribute('aria-invalid', 'true');
        expect(confirmInput).toHaveAttribute('aria-describedby', 'register-confirm-mismatch');
        expect(document.getElementById('register-confirm-mismatch')).toHaveTextContent(
            'Mật khẩu nhập lại không khớp.',
        );
    });
});
