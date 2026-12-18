import '@testing-library/jest-dom/vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiClient, apiClient, type TokenStorage } from '../../shared/api/client';
import * as passkeys from '../../shared/api/passkeys';
import * as sse from '../../shared/api/sse';
import { HoldButton } from '../../shared/components/HoldButton';
import type { CaseItem, CaseSSEEvent, FriendSSEEvent, UserProfile } from '../../shared/types/api';
import { StudentApp } from './StudentApp';
import { StudentCaseView } from './cases/StudentCaseView';
import { SettingsSheet } from './settings/SettingsSheet';
import { PasscodeSheet } from './shared/PasscodeSheet';
import { Sheet } from './shared/ui';
import { StudentHome } from './home/StudentHome';
import { StudentRegisterView } from '../auth/StudentRegisterView';

class MemoryStorage implements TokenStorage {
    private values = new Map<string, string>();
    getItem(key: string) {
        return this.values.get(key) ?? null;
    }
    setItem(key: string, value: string) {
        this.values.set(key, value);
    }
    removeItem(key: string) {
        this.values.delete(key);
    }
}

beforeEach(() => {
    vi.spyOn(window, 'scrollTo').mockImplementation(() => {});
});

afterEach(() => {
    vi.useRealTimers();
    cleanup();
    vi.restoreAllMocks();
});

const sampleStudent: UserProfile = {
    id: 'stu_1',
    username: 'meo_xanh',
    name: 'An',
    role: 'student',
    school_id: 'sch_1',
    anon_code: 'HS-09',
    prefs: { quick_report_label: 'Cần hỗ trợ', ai_nickname: 'Mây' },
    status: 'active',
};

const sampleCase: CaseItem = {
    id: 'cas_1',
    case_code: 'KB-01',
    school_id: 'sch_1',
    reporter_anon_code: 'HS-09',
    is_witness: false,
    category: 'cyberbullying',
    imminent_danger: false,
    repeated: true,
    sleep_or_school_fear: false,
    lane: 'yellow',
    status: 'accepted',
    escalated_to_school: false,
    flagged_unreliable: false,
    created_at: '2026-12-04T10:00:00Z',
    updated_at: '2026-12-04T10:05:00Z',
};

describe('StudentRegisterView', () => {
    it('validates fields and submits cleaned registration payload', async () => {
        let sentBody: Record<string, unknown> | null = null;
        const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            sentBody = JSON.parse(String(init?.body ?? '{}'));
            return new Response(JSON.stringify({ user: sampleStudent, token: 'tok_new' }), {
                status: 201,
                headers: { 'Content-Type': 'application/json' },
            });
        });
        const client = new ApiClient({ fetchFn: fetchMock, storage: new MemoryStorage() });
        const onAuthenticated = vi.fn();

        render(
            <StudentRegisterView
                client={client}
                onAuthenticated={onAuthenticated}
                onBackToLogin={vi.fn()}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));
        expect(screen.getByRole('alert')).toHaveTextContent('Nhập mã mời.');

        fireEvent.change(screen.getByLabelText('Mã mời của trường'), { target: { value: ' THPT-2026 ' } });
        fireEvent.change(screen.getByLabelText('Tên đăng nhập'), { target: { value: '@meo_xanh' } });
        fireEvent.change(screen.getByLabelText('Tên hiển thị (không bắt buộc)'), { target: { value: 'An' } });
        fireEvent.change(screen.getByLabelText('Mật khẩu (tối thiểu 6 ký tự)'), { target: { value: 'matkhau123' } });
        fireEvent.change(screen.getByLabelText('Nhập lại mật khẩu'), { target: { value: 'khac' } });
        expect(screen.getByRole('status')).toHaveTextContent('Mật khẩu nhập lại không khớp.');

        fireEvent.change(screen.getByLabelText('Nhập lại mật khẩu'), { target: { value: 'matkhau123' } });
        fireEvent.click(screen.getByRole('button', { name: 'Tạo tài khoản' }));

        await waitFor(() => {
            expect(onAuthenticated).toHaveBeenCalledWith(sampleStudent, 'tok_new');
        });
        expect(sentBody).toEqual({
            invite_code: 'THPT-2026',
            username: 'meo_xanh',
            password: 'matkhau123',
            name: 'An',
        });
    });
});

describe('StudentHome', () => {
    it('opens standard, urgent, and witness report flows and case details', () => {
        const onOpenReport = vi.fn();
        const onOpenCase = vi.fn();

        render(
            <StudentHome
                user={sampleStudent}
                cases={[sampleCase]}
                loading={false}
                error={null}
                onRetry={vi.fn()}
                onOpenReport={onOpenReport}
                onOpenCase={onOpenCase}
                casesUnlocked={true}
                onUnlockCases={vi.fn()}
                onLockCases={vi.fn()}
            />,
        );

        expect(screen.queryByText('Mã ẩn danh')).not.toBeInTheDocument();
        expect(screen.queryByText('HS-09')).not.toBeInTheDocument();
        expect(screen.queryByText('Không được chia sẻ mã này với bất kỳ ai.')).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: /Cần hỗ trợ/ }));
        expect(onOpenReport).toHaveBeenLastCalledWith({
            isWitness: false,
            imminentDanger: false,
            description: '',
        });

        const urgentButton = screen.getByRole('button', { name: /Báo khẩn/ });
        const createPointer = (type: string, pointerId: number) =>
            Object.assign(new Event(type, { bubbles: true, cancelable: true }), {
                button: 0,
                isPrimary: true,
                pointerId,
                pointerType: 'mouse',
            });

        vi.useFakeTimers();
        fireEvent(urgentButton, createPointer('pointerdown', 1));
        act(() => {
            vi.advanceTimersByTime(100);
        });
        fireEvent(urgentButton, createPointer('pointerup', 1));
        expect(onOpenReport).toHaveBeenCalledTimes(1);
        expect(screen.getByRole('status')).toHaveTextContent('Giữ đủ 2,5 giây để báo khẩn.');

        fireEvent(urgentButton, createPointer('pointerdown', 2));
        expect(urgentButton).toHaveAttribute('data-phase', 'holding');
        act(() => {
            vi.advanceTimersByTime(2600);
        });
        expect(urgentButton).toHaveAttribute('data-phase', 'done');
        expect(onOpenReport).toHaveBeenLastCalledWith({
            isWitness: false,
            imminentDanger: true,
            description: '',
        });

        act(() => {
            vi.advanceTimersByTime(1300);
        });
        expect(urgentButton).toHaveAttribute('data-phase', 'idle');
        vi.useRealTimers();

        fireEvent.click(screen.getByRole('button', { name: 'Cách giúp' }));
        const guideDialog = screen.getByRole('dialog', { name: 'Cách giúp bạn' });
        fireEvent.click(within(guideDialog).getByRole('button', { name: 'Báo hộ bạn' }));
        expect(onOpenReport).toHaveBeenLastCalledWith({
            initialCategory: 'witness',
            isWitness: true,
            imminentDanger: false,
            description: '',
        });

        fireEvent.click(screen.getByRole('button', { name: /Hồ sơ KB-01/ }));
        expect(onOpenCase).toHaveBeenCalledWith(sampleCase);
    });
});

describe('HoldButton', () => {
    it('cancels keyboard hold on blur or disabled toggle and uses Vietnamese fallback hint', () => {
        vi.useFakeTimers();
        const onHold = vi.fn();
        const { rerender } = render(
            <HoldButton holdTime={1000} onHold={onHold}>
                Xác nhận
            </HoldButton>,
        );

        const button = screen.getByRole('button', { name: /Xác nhận/ });
        expect(button).toHaveAccessibleDescription('Giữ 1 giây để xác nhận');

        fireEvent.keyDown(button, { key: 'Enter' });
        expect(button).toHaveAttribute('data-phase', 'holding');
        fireEvent.blur(button);
        expect(button).toHaveAttribute('data-phase', 'idle');

        act(() => {
            vi.advanceTimersByTime(1200);
        });
        expect(onHold).not.toHaveBeenCalled();

        fireEvent.keyDown(button, { key: ' ' });
        expect(button).toHaveAttribute('data-phase', 'holding');
        rerender(
            <HoldButton holdTime={1000} disabled onHold={onHold}>
                Xác nhận
            </HoldButton>,
        );
        expect(button).toHaveAttribute('data-phase', 'idle');
        act(() => {
            vi.advanceTimersByTime(1200);
        });
        expect(onHold).not.toHaveBeenCalled();
    });

    it('suppresses stray clicks after drag-out release, pointerleave after hold completion, and delayed touch clicks', () => {
        vi.useFakeTimers();
        const onHold = vi.fn();
        const onTap = vi.fn();
        render(
            <HoldButton holdTime={500} resetAfter={0} onHold={onHold} onTap={onTap}>
                Xác nhận
            </HoldButton>,
        );

        const button = screen.getByRole('button', { name: /Xác nhận/ });
        vi.spyOn(button, 'getBoundingClientRect').mockReturnValue({
            left: 100,
            top: 100,
            right: 200,
            bottom: 140,
            width: 100,
            height: 40,
            x: 100,
            y: 100,
            toJSON: () => ({}),
        });

        const pointerEvent = (
            type: string,
            props: { pointerId: number; pointerType?: string; clientX?: number; clientY?: number },
        ) =>
            Object.assign(new Event(type, { bubbles: true, cancelable: true }), {
                button: 0,
                isPrimary: true,
                pointerType: 'mouse',
                clientX: 150,
                clientY: 120,
                ...props,
            });

        fireEvent(button, pointerEvent('pointerdown', { pointerId: 1 }));
        fireEvent(button, pointerEvent('pointermove', { pointerId: 1, clientX: 300, clientY: 120 }));
        act(() => {
            vi.advanceTimersByTime(50);
        });
        fireEvent(button, pointerEvent('pointerup', { pointerId: 1, clientX: 150, clientY: 120 }));
        fireEvent.click(button);
        expect(onTap).not.toHaveBeenCalled();
        expect(onHold).not.toHaveBeenCalled();

        fireEvent(button, pointerEvent('pointerdown', { pointerId: 2 }));
        act(() => {
            vi.advanceTimersByTime(650);
        });
        expect(onHold).toHaveBeenCalledTimes(1);
        fireEvent(button, pointerEvent('pointerleave', { pointerId: 2 }));
        act(() => {
            vi.advanceTimersByTime(50);
        });
        fireEvent(button, pointerEvent('pointerup', { pointerId: 2 }));
        fireEvent.click(button);
        expect(onTap).not.toHaveBeenCalled();

        fireEvent(button, pointerEvent('pointerdown', { pointerId: 3, pointerType: 'touch' }));
        act(() => {
            vi.advanceTimersByTime(80);
        });
        fireEvent(button, pointerEvent('pointerup', { pointerId: 3, pointerType: 'touch' }));
        expect(onTap).toHaveBeenCalledTimes(1);
        act(() => {
            vi.advanceTimersByTime(250);
        });
        fireEvent.click(button);
        expect(onTap).toHaveBeenCalledTimes(1);

        fireEvent(button, pointerEvent('pointerdown', { pointerId: 4, pointerType: 'touch' }));
        act(() => {
            vi.advanceTimersByTime(80);
        });
        fireEvent(button, pointerEvent('pointerup', { pointerId: 4, pointerType: 'touch' }));
        expect(onTap).toHaveBeenCalledTimes(2);
        act(() => {
            vi.advanceTimersByTime(450);
        });
        fireEvent.click(button);
        expect(onTap).toHaveBeenCalledTimes(3);
    });

    it('steps reduced-motion progress with countdown instead of jumping immediately to full fill', () => {
        vi.useFakeTimers();
        const originalMatchMedia = window.matchMedia;
        window.matchMedia = vi.fn().mockImplementation((query: string) => ({
            matches: query === '(prefers-reduced-motion: reduce)',
            media: query,
            onchange: null,
            addListener: vi.fn(),
            removeListener: vi.fn(),
            addEventListener: vi.fn(),
            removeEventListener: vi.fn(),
            dispatchEvent: vi.fn(),
        }));

        try {
            const onHold = vi.fn();
            render(
                <HoldButton holdTime={1000} resetAfter={0} onHold={onHold}>
                    Báo khẩn
                </HoldButton>,
            );

            const button = screen.getByRole('button', { name: /Báo khẩn/ });
            const clip = button.querySelector<HTMLElement>('.hold-button__clip');
            const fill = button.querySelector<HTMLElement>('.hold-button__fill');
            const labelFill = button.querySelector<HTMLElement>('.hold-button__label--fill');
            expect(clip).not.toBeNull();
            expect(fill).not.toBeNull();
            expect(labelFill).not.toBeNull();

            fireEvent.keyDown(button, { key: 'Enter' });
            expect(button).toHaveAttribute('data-phase', 'holding');
            expect(button).toHaveAttribute('data-reduced-holding', 'true');
            expect(clip?.style.getPropertyValue('--hb-p')).not.toBe('1');
            expect(fill?.style.transform).toBe('');
            expect(labelFill?.style.transform).toBe('');
            expect(button).toHaveTextContent('Đang giữ · 1s');
            expect(onHold).not.toHaveBeenCalled();

            act(() => {
                vi.advanceTimersByTime(250);
            });
            expect(clip?.style.getPropertyValue('--hb-p')).toBe('0.25');
            expect(onHold).not.toHaveBeenCalled();

            act(() => {
                vi.advanceTimersByTime(250);
            });
            expect(clip?.style.getPropertyValue('--hb-p')).toBe('0.5');
            expect(button).toHaveTextContent('Đang giữ · 0,5s');
            expect(onHold).not.toHaveBeenCalled();

            act(() => {
                vi.advanceTimersByTime(250);
            });
            expect(clip?.style.getPropertyValue('--hb-p')).toBe('0.75');
            expect(onHold).not.toHaveBeenCalled();

            act(() => {
                vi.advanceTimersByTime(250);
            });
            expect(onHold).toHaveBeenCalledTimes(1);
            expect(button).toHaveAttribute('data-phase', 'idle');
            expect(fill?.style.transform).toBe('');
            expect(labelFill?.style.transform).toBe('');

            fireEvent.keyUp(button, { key: 'Enter' });
            fireEvent.keyDown(button, { key: 'Enter' });
            act(() => {
                vi.advanceTimersByTime(500);
            });
            expect(clip?.style.getPropertyValue('--hb-p')).toBe('0.5');
            expect(fill?.style.transform).toBe('');
            expect(labelFill?.style.transform).toBe('');
            fireEvent.keyUp(button, { key: 'Enter' });
        } finally {
            window.matchMedia = originalMatchMedia;
        }
    });
});

describe('SettingsSheet', () => {
    it('sets up a passkey from Security settings while reports stay locked', async () => {
        vi.spyOn(passkeys, 'supportsPasskeys').mockReturnValue(true);
        const register = vi.spyOn(passkeys, 'registerPasskey').mockResolvedValue(true);
        const listCases = vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);

        render(
            <StudentApp
                user={{ ...sampleStudent, has_passcode: true }}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        expect(screen.queryByRole('button', { name: 'Thiết lập passkey' })).not.toBeInTheDocument();
        fireEvent.click(screen.getAllByRole('button', { name: 'Cài đặt' })[0]);
        const settings = await screen.findByRole('dialog', { name: 'Cài đặt' });
        const security = within(settings).getByRole('region', { name: 'Bảo mật' });
        fireEvent.click(within(security).getByRole('button', { name: 'Thiết lập passkey' }));
        const confirmation = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        expect(within(confirmation).queryByRole('button', { name: 'Dùng passkey' })).not.toBeInTheDocument();

        expect(register).not.toHaveBeenCalled();
        for (const digit of ['1', '2', '3', '4']) fireEvent.click(within(confirmation).getByRole('button', { name: digit }));
        expect(await within(security).findByText('Đã thiết lập passkey.')).toBeInTheDocument();
        expect(register).toHaveBeenCalledWith('1234', expect.any(AbortSignal));
        expect(listCases).not.toHaveBeenCalled();

        fireEvent.click(within(settings).getByRole('button', { name: 'Xong' }));
        fireEvent.click(screen.getByRole('button', { name: 'Mở khóa hồ sơ' }));
        const unlock = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        const keypad = within(unlock).getByRole('group', { name: 'Bàn phím số' });
        const keypadButtons = within(keypad).getAllByRole('button');
        const passkeyButton = within(keypad).getByRole('button', { name: 'Dùng passkey' });
        const zeroButton = within(keypad).getByRole('button', { name: '0' });
        expect(passkeyButton).toHaveClass('st-passcode-key--passkey');
        expect(keypadButtons.indexOf(passkeyButton)).toBe(keypadButtons.indexOf(zeroButton) - 1);
        expect(within(unlock).queryByRole('button', { name: 'Thiết lập passkey' })).not.toBeInTheDocument();
    });

    it('unlocks Friends with a passkey and omits the passkey key when changing passcode', async () => {
        vi.spyOn(passkeys, 'supportsPasskeys').mockReturnValue(true);
        const unlock = vi.spyOn(passkeys, 'unlockWithPasskey').mockResolvedValue(true);
        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);
        const listFriends = vi.spyOn(apiClient, 'listFriends').mockResolvedValue([]);

        render(
            <StudentApp
                user={{ ...sampleStudent, has_passcode: true }}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        fireEvent.click(screen.getAllByRole('button', { name: 'Cài đặt' })[0]);
        const settings = await screen.findByRole('dialog', { name: 'Cài đặt' });
        fireEvent.click(within(settings).getByRole('button', { name: 'Đổi mã khóa' }));
        const changeSheet = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        expect(within(changeSheet).queryByRole('button', { name: 'Dùng passkey' })).not.toBeInTheDocument();
        fireEvent.click(within(changeSheet).getByRole('button', { name: 'Hủy' }));
        fireEvent.click(within(settings).getByRole('button', { name: 'Xong' }));

        const sidebar = screen.getByRole('complementary', { name: 'Điều hướng chính' });
        fireEvent.click(within(sidebar).getByRole('button', { name: 'Bạn bè' }));
        const friendsUnlock = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        fireEvent.click(within(friendsUnlock).getByRole('button', { name: 'Dùng passkey' }));

        await waitFor(() => {
            expect(unlock).toHaveBeenCalledWith(expect.any(AbortSignal));
            expect(screen.queryByRole('dialog', { name: 'Mã khóa riêng tư' })).not.toBeInTheDocument();
        });
        expect(await screen.findByText('Chưa có bạn bè')).toBeInTheDocument();
        expect(listFriends).toHaveBeenCalled();
    });

    it('saves updated discreet preferences without exposing AI nickname', async () => {
        const updatedUser: UserProfile = {
            ...sampleStudent,
            prefs: { quick_report_label: 'Ghi chú', ai_nickname: 'Mây', silent_vibrate: true },
        };
        const updateSpy = vi.spyOn(apiClient, 'updatePreferences').mockResolvedValue(updatedUser);
        const onUserUpdated = vi.fn();

        render(
            <SettingsSheet
                user={sampleStudent}
                onClose={vi.fn()}
                onUserUpdated={onUserUpdated}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        expect(screen.queryByText('Mã ẩn danh')).not.toBeInTheDocument();
        expect(screen.queryByText('HS-09')).not.toBeInTheDocument();
        expect(screen.queryByText('Không được chia sẻ mã này với bất kỳ ai.')).not.toBeInTheDocument();

        expect(screen.queryByLabelText('Tên AI')).not.toBeInTheDocument();
        fireEvent.change(screen.getByLabelText('Tên nút báo nhanh'), { target: { value: 'Ghi chú' } });
        fireEvent.click(screen.getByRole('switch', { name: 'Tắt rung khi báo khẩn' }));
        fireEvent.click(screen.getByRole('button', { name: 'Lưu' }));

        await waitFor(() => {
            expect(onUserUpdated).toHaveBeenCalledWith(updatedUser);
        });
        expect(updateSpy).toHaveBeenCalledWith({
            quick_report_label: 'Ghi chú',
            silent_vibrate: true,
        });
        expect(screen.getByRole('status')).toHaveTextContent('Đã lưu.');

        fireEvent.change(screen.getByLabelText('Tên nút báo nhanh'), { target: { value: 'Mới' } });
        expect(screen.queryByText('Đã lưu.')).not.toBeInTheDocument();
    });
});

describe('PasscodeSheet', () => {
    it('ignores repeated digit keydown events', () => {
        const verifySpy = vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        render(<PasscodeSheet mode="unlock" onClose={vi.fn()} onUnlocked={vi.fn()} />);

        fireEvent.keyDown(window, { key: '1', repeat: false });
        fireEvent.keyDown(window, { key: '1', repeat: true });
        fireEvent.keyDown(window, { key: '1', repeat: true });
        fireEvent.keyDown(window, { key: '1', repeat: true });

        expect(verifySpy).not.toHaveBeenCalled();
        expect(screen.getByLabelText('Đã nhập 1 trên 4 chữ số')).toBeInTheDocument();
    });

    it('keeps the numeric passcode available after cancelling the passkey prompt', async () => {
        const onUnlocked = vi.fn();
        const onUsePasskey = vi.fn().mockRejectedValue(new DOMException('Cancelled', 'NotAllowedError'));
        const verify = vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        render(<PasscodeSheet mode="unlock" onClose={vi.fn()} onUnlocked={onUnlocked} onUsePasskey={onUsePasskey} />);

        fireEvent.click(screen.getByRole('button', { name: 'Dùng passkey' }));
        expect(await screen.findByText(/Chưa hoàn tất xác thực passkey/)).toBeInTheDocument();
        expect(onUnlocked).not.toHaveBeenCalled();

        for (const digit of ['1', '2', '3', '4']) fireEvent.click(screen.getByRole('button', { name: digit }));
        await waitFor(() => expect(onUnlocked).toHaveBeenCalledOnce());
        expect(verify).toHaveBeenCalledWith('1234');
    });
});

describe('StudentApp polling', () => {
    it('backs off unchanged case polls, pauses while hidden, and resyncs on visibility return', async () => {
        const listSpy = vi
            .spyOn(apiClient, 'listStudentCases')
            .mockImplementation(async () => [{ ...sampleCase }]);
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });

        const originalVisibility = Object.getOwnPropertyDescriptor(document, 'visibilityState');
        let currentVisibility: DocumentVisibilityState = 'visible';
        Object.defineProperty(document, 'visibilityState', {
            configurable: true,
            get: () => currentVisibility,
        });

        try {
            render(
                <StudentApp
                    user={{ ...sampleStudent, has_passcode: true }}
                    onUserUpdated={vi.fn()}
                    onLogout={vi.fn()}
                    loggingOut={false}
                />,
            );

            fireEvent.click(screen.getByRole('button', { name: 'Mở khóa hồ sơ' }));
            const dialog = await screen.findByRole('dialog');
            vi.useFakeTimers();
            await act(async () => {
                for (const digit of ['1', '2', '3', '4']) {
                    fireEvent.click(within(dialog).getByRole('button', { name: digit }));
                }
            });
            expect(listSpy).toHaveBeenCalledTimes(1);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(15_000);
            });
            expect(listSpy).toHaveBeenCalledTimes(2);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(15_000);
            });
            expect(listSpy).toHaveBeenCalledTimes(2);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(15_000);
            });
            expect(listSpy).toHaveBeenCalledTimes(3);

            currentVisibility = 'hidden';
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
            });
            await act(async () => {
                await vi.advanceTimersByTimeAsync(20_000);
            });
            expect(listSpy).toHaveBeenCalledTimes(3);

            currentVisibility = 'visible';
            await act(async () => {
                document.dispatchEvent(new Event('visibilitychange'));
                await Promise.resolve();
            });
            expect(listSpy).toHaveBeenCalledTimes(4);
        } finally {
            if (originalVisibility) {
                Object.defineProperty(document, 'visibilityState', originalVisibility);
            } else {
                Reflect.deleteProperty(document, 'visibilityState');
            }
        }
    });
});

describe('StudentCaseView delete closed case', () => {
    it('hides delete on open case and requires matching case code before deleting a closed case', async () => {
        const closedCase: CaseItem = {
            ...sampleCase,
            id: 'cas_closed_1',
            case_code: 'KB-2048',
            status: 'closed',
            closed_at: '2026-12-05T10:00:00Z',
        };

        const requests: Array<{ method: string; url: string; body: string | null }> = [];
        const storage = new MemoryStorage();
        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = String(input);
            const method = init?.method ?? 'GET';
            const body = init?.body ? String(init.body) : null;
            requests.push({ method, url, body });

            if (method === 'GET' && url.endsWith('/api/cases/cas_closed_1')) {
                return new Response(
                    JSON.stringify({ case: closedCase, messages: [], attachments: [] }),
                    { status: 200, headers: { 'Content-Type': 'application/json' } },
                );
            }
            if (method === 'DELETE' && url.startsWith('/api/cases/cas_closed_1')) {
                return new Response(
                    JSON.stringify({ status: 'deleted', case_id: 'cas_closed_1', case_code: 'KB-2048' }),
                    { status: 200, headers: { 'Content-Type': 'application/json' } },
                );
            }
            return new Response(JSON.stringify({ case: sampleCase, messages: [], attachments: [] }), {
                status: 200,
                headers: { 'Content-Type': 'application/json' },
            });
        });
        const client = new ApiClient({ fetchFn: fetchMock, storage });
        client.setToken('tok_student');

        const { unmount } = render(
            <StudentCaseView
                caseId={sampleCase.id}
                initialCase={sampleCase}
                onBack={vi.fn()}
                onCaseUpdated={vi.fn()}
                client={client}
            />,
        );
        await waitFor(() => {
            expect(screen.getByRole('button', { name: 'Đóng hồ sơ' })).toBeInTheDocument();
        });
        expect(screen.queryByRole('button', { name: 'Xóa hồ sơ' })).not.toBeInTheDocument();
        unmount();

        const onBack = vi.fn();
        const onCaseDeleted = vi.fn();
        render(
            <StudentCaseView
                caseId={closedCase.id}
                initialCase={closedCase}
                onBack={onBack}
                onCaseUpdated={vi.fn()}
                onCaseDeleted={onCaseDeleted}
                client={client}
            />,
        );

        const deleteTrigger = await screen.findByRole('button', { name: 'Xóa hồ sơ' });
        await waitFor(() => expect(deleteTrigger).not.toBeDisabled());
        fireEvent.click(deleteTrigger);

        const dialog = screen.getByRole('dialog', { name: 'Xóa hồ sơ đã đóng?' });
        const confirmBtn = within(dialog).getByRole('button', { name: 'Xóa vĩnh viễn' });
        const codeInput = within(dialog).getByLabelText('Nhập lại mã hồ sơ để xác nhận');

        expect(confirmBtn).toBeDisabled();

        fireEvent.change(codeInput, { target: { value: 'KB-9999' } });
        expect(confirmBtn).toBeDisabled();
        expect(within(dialog).getByText('Chưa khớp mã KB-2048.')).toBeInTheDocument();

        fireEvent.change(codeInput, { target: { value: ' kb-2048 ' } });
        expect(confirmBtn).not.toBeDisabled();
        expect(within(dialog).getByRole('status')).toHaveTextContent('Mã hồ sơ khớp');

        fireEvent.click(confirmBtn);

        await waitFor(() => {
            expect(onCaseDeleted).toHaveBeenCalledWith('cas_closed_1');
            expect(onBack).toHaveBeenCalledTimes(1);
        });

        const deleteReq = requests.find((req) => req.method === 'DELETE');
        expect(deleteReq).toEqual({
            method: 'DELETE',
            url: '/api/cases/cas_closed_1',
            body: JSON.stringify({ confirm_case_code: 'kb-2048' }),
        });
    });
});

describe('StudentApp history isolation and passcode cache clearing', () => {
    it('keeps report details behind the passcode when browser history opens a case', async () => {
        const user = { ...sampleStudent, has_passcode: true };
        const listCases = vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([sampleCase]);
        const getCase = vi.spyOn(apiClient, 'getStudentCase').mockResolvedValue({ case: sampleCase, messages: [], attachments: [] });
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValueOnce({ valid: false }).mockResolvedValue({ valid: true });

        try {
            render(<StudentApp user={user} onUserUpdated={vi.fn()} onLogout={vi.fn()} loggingOut={false} />);
            expect(screen.getByRole('button', { name: 'Mở khóa hồ sơ' })).toBeInTheDocument();
            expect(listCases).not.toHaveBeenCalled();

            act(() => window.dispatchEvent(new PopStateEvent('popstate', {
                state: { kebenStudent: { userId: user.id, tab: 'home', caseId: sampleCase.id } },
            })));
            const dialog = await screen.findByRole('dialog');
            for (const digit of ['1', '2', '3', '4']) fireEvent.click(within(dialog).getByRole('button', { name: digit }));
            expect(await within(dialog).findByText('Mã khóa không đúng. Thử lại.')).toBeInTheDocument();
            expect(getCase).not.toHaveBeenCalled();
            expect(listCases).not.toHaveBeenCalled();

            for (const digit of ['4', '3', '2', '1']) fireEvent.click(within(dialog).getByRole('button', { name: digit }));
            await waitFor(() => expect(getCase).toHaveBeenCalledWith(sampleCase.id, expect.any(AbortSignal)));
            fireEvent.click(screen.getAllByRole('button', { name: 'Báo cáo' })[0]);
            fireEvent.click(screen.getByRole('button', { name: 'Khóa hồ sơ' }));
            expect(screen.getByRole('button', { name: 'Mở khóa hồ sơ' })).toBeInTheDocument();
            expect(screen.queryByRole('button', { name: /Hồ sơ KB-01/ })).not.toBeInTheDocument();
        } finally {
            window.history.replaceState(null, '', '/');
        }
    });

    it('scopes student history state without spreading staff keys, ignores cross-student popstate, and clears apiClient cache on passcode lock', async () => {
        const studentTwo: UserProfile = {
            ...sampleStudent,
            id: 'stu_2',
            username: 'hs_hai',
            name: 'Hải',
            has_passcode: true,
        };
        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);
        const getCaseSpy = vi.spyOn(apiClient, 'getStudentCase').mockResolvedValue({
            case: sampleCase,
            messages: [],
            attachments: [],
        });
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([]);
        const clearCacheSpy = vi.spyOn(apiClient, 'clearResponseCache');

        window.history.replaceState({ staffTab: 'users', staffCaseId: 'cas_staff' }, '');

        try {
            render(
                <StudentApp
                    user={studentTwo}
                    onUserUpdated={vi.fn()}
                    onLogout={vi.fn()}
                    loggingOut={false}
                />,
            );

            await waitFor(() => {
                expect(window.history.state).toEqual({
                    kebenStudent: { userId: 'stu_2', tab: 'home', caseId: null },
                });
            });
            expect(window.history.state).not.toHaveProperty('staffTab');
            expect(window.history.state).not.toHaveProperty('staffCaseId');

            act(() => {
                window.dispatchEvent(
                    new PopStateEvent('popstate', {
                        state: {
                            kebenStudent: { userId: 'stu_1', tab: 'home', caseId: 'cas_1' },
                        },
                    }),
                );
            });

            expect(getCaseSpy).not.toHaveBeenCalled();
            expect(screen.getByRole('heading', { name: 'Báo cáo' })).toBeInTheDocument();

            fireEvent.click(screen.getAllByRole('button', { name: 'Cảm xúc' })[0]);
            const historyButton = await screen.findByRole('button', { name: /Lịch sử/ });
            fireEvent.click(historyButton);
            const dialog = await screen.findByRole('dialog');
            for (const digit of ['1', '2', '3', '4']) {
                fireEvent.click(within(dialog).getByRole('button', { name: digit }));
            }
            const lockButton = await screen.findByRole('button', { name: 'Khóa' });
            fireEvent.click(lockButton);

            expect(clearCacheSpy).toHaveBeenCalled();
        } finally {
            window.history.replaceState(null, '', '/');
        }
    });

    it('keeps student SSE streams connected across passcode unlock/lock, enforces discreet locked friend previews, and clears active toast on lock', async () => {
        const studentWithPasscode: UserProfile = {
            ...sampleStudent,
            has_passcode: true,
            prefs: { ...sampleStudent.prefs, discreet_notifications: false },
        };
        vi.spyOn(apiClient, 'getToken').mockReturnValue('tok_sse_student');
        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([sampleCase]);
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([]);
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });

        let emitFriendEvent: ((event: FriendSSEEvent) => void) | null = null;
        const friendDisconnect = vi.fn();
        const caseDisconnect = vi.fn();
        const connectFriendsSpy = vi
            .spyOn(sse, 'connectFriendEvents')
            .mockImplementation((_token, onEvent) => {
                emitFriendEvent = onEvent;
                return friendDisconnect;
            });
        const connectCasesSpy = vi
            .spyOn(sse, 'connectStudentCaseEvents')
            .mockImplementation(() => caseDisconnect);

        render(
            <StudentApp
                user={studentWithPasscode}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        await waitFor(() => {
            expect(connectFriendsSpy).toHaveBeenCalledTimes(1);
            expect(connectCasesSpy).toHaveBeenCalledTimes(1);
        });

        act(() => {
            emitFriendEvent?.({
                type: 'friend_message',
                friendship_id: 'fr_1',
                message: {
                    id: 'fmsg_locked',
                    friendship_id: 'fr_1',
                    is_mine: false,
                    sender_name: 'Lan Chi',
                    body: 'Nội dung bí mật khi khóa',
                    created_at: '2026-12-08T08:00:00Z',
                },
                created_at: '2026-12-08T08:00:00Z',
            });
        });

        expect(await screen.findByText('Bạn có tin nhắn mới.')).toBeInTheDocument();
        expect(screen.queryByText('Lan Chi')).not.toBeInTheDocument();
        expect(screen.queryByText('Nội dung bí mật khi khóa')).not.toBeInTheDocument();

        fireEvent.click(screen.getAllByRole('button', { name: 'Cảm xúc' })[0]);
        fireEvent.click(await screen.findByRole('button', { name: /Lịch sử/ }));
        const dialog = await screen.findByRole('dialog');
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(dialog).getByRole('button', { name: digit }));
        }
        const lockButton = await screen.findByRole('button', { name: 'Khóa' });

        expect(connectFriendsSpy).toHaveBeenCalledTimes(1);
        expect(connectCasesSpy).toHaveBeenCalledTimes(1);
        expect(friendDisconnect).not.toHaveBeenCalled();
        expect(caseDisconnect).not.toHaveBeenCalled();

        act(() => {
            emitFriendEvent?.({
                type: 'friend_message',
                friendship_id: 'fr_1',
                message: {
                    id: 'fmsg_unlocked',
                    friendship_id: 'fr_1',
                    is_mine: false,
                    sender_name: 'Lan Chi',
                    body: 'Nội dung khi mở khóa',
                    created_at: '2026-12-08T08:01:00Z',
                },
                created_at: '2026-12-08T08:01:00Z',
            });
        });

        expect(await screen.findByText('Nội dung khi mở khóa')).toBeInTheDocument();

        fireEvent.click(lockButton);

        expect(screen.queryByText('Nội dung khi mở khóa')).not.toBeInTheDocument();
        expect(connectFriendsSpy).toHaveBeenCalledTimes(1);
        expect(connectCasesSpy).toHaveBeenCalledTimes(1);
        expect(friendDisconnect).not.toHaveBeenCalled();
        expect(caseDisconnect).not.toHaveBeenCalled();
    });

    it('resyncs active student case on case SSE resync/reconnect and expires session on unauthorized status', async () => {
        const studentWithPasscode: UserProfile = {
            ...sampleStudent,
            has_passcode: true,
        };
        vi.spyOn(apiClient, 'getToken').mockReturnValue('tok_case_sse');
        const listCasesSpy = vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([sampleCase]);
        const getCaseSpy = vi.spyOn(apiClient, 'getStudentCase').mockResolvedValue({
            case: sampleCase,
            messages: [],
            attachments: [],
        });
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        const expireSpy = vi.spyOn(apiClient, 'expireSession').mockImplementation(() => {});

        let emitCaseEvent: ((event: CaseSSEEvent) => void) | null = null;
        let emitCaseStatus: ((status: sse.SSEConnectionStatus, reason?: string) => void) | null = null;
        vi.spyOn(sse, 'connectFriendEvents').mockImplementation(() => () => {});
        vi.spyOn(sse, 'connectStudentCaseEvents').mockImplementation((_token, onEvent, onStatus) => {
            emitCaseEvent = onEvent;
            emitCaseStatus = onStatus;
            return () => {};
        });

        render(
            <StudentApp
                user={studentWithPasscode}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: /Xem hồ sơ đã gửi|Mở khóa/ }));
        const dialog = await screen.findByRole('dialog');
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(dialog).getByRole('button', { name: digit }));
        }

        const caseButton = await screen.findByText('KB-01');
        fireEvent.click(caseButton);
        await waitFor(() => expect(getCaseSpy).toHaveBeenCalledTimes(1));

        const listCallsBeforeResync = listCasesSpy.mock.calls.length;
        act(() => {
            emitCaseEvent?.({
                type: 'resync',
                case_id: '',
                case_code: '',
                school_id: '',
                lane: 'yellow',
                created_at: '2026-12-08T08:05:00Z',
            });
        });

        await waitFor(() => {
            expect(getCaseSpy).toHaveBeenCalledTimes(2);
            expect(listCasesSpy.mock.calls.length).toBeGreaterThan(listCallsBeforeResync);
        });

        const listCallsBeforeReconnect = listCasesSpy.mock.calls.length;
        act(() => {
            emitCaseStatus?.('connected');
            emitCaseStatus?.('reconnecting');
            emitCaseStatus?.('connected');
        });

        await waitFor(() => {
            expect(getCaseSpy).toHaveBeenCalledTimes(3);
            expect(listCasesSpy.mock.calls.length).toBeGreaterThan(listCallsBeforeReconnect);
        });

        act(() => {
            emitCaseStatus?.('unauthorized', 'account_disabled');
        });
        expect(expireSpy).toHaveBeenCalledWith('tok_case_sse', 'Tài khoản đã bị khóa.');
    });

    it('enforces passcode lock on SettingsSheet mutations, hides unread counts while locked, and clears drafts/sheets on lock', async () => {
        const studentWithPasscode: UserProfile = {
            ...sampleStudent,
            has_passcode: true,
            prefs: {
                ...sampleStudent.prefs,
                discreet_notifications: true,
                notification_sound_off: false,
            },
        };
        vi.spyOn(apiClient, 'getToken').mockReturnValue('tok_lock_test');
        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([sampleCase]);
        vi.spyOn(apiClient, 'getStudentCase').mockResolvedValue({
            case: sampleCase,
            messages: [],
            attachments: [],
        });
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        const updatePrefsSpy = vi.spyOn(apiClient, 'updatePreferences').mockResolvedValue({
            ...studentWithPasscode,
            prefs: { ...studentWithPasscode.prefs, discreet_notifications: false },
        });

        let emitFriendEvent: ((event: FriendSSEEvent) => void) | null = null;
        let emitCaseEvent: ((event: CaseSSEEvent) => void) | null = null;
        vi.spyOn(sse, 'connectFriendEvents').mockImplementation((_token, onEvent) => {
            emitFriendEvent = onEvent;
            return () => {};
        });
        vi.spyOn(sse, 'connectStudentCaseEvents').mockImplementation((_token, onEvent) => {
            emitCaseEvent = onEvent;
            return () => {};
        });

        render(
            <StudentApp
                user={studentWithPasscode}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        await waitFor(() => {
            expect(emitFriendEvent).not.toBeNull();
            expect(emitCaseEvent).not.toBeNull();
        });

        act(() => {
            emitFriendEvent?.({
                type: 'friend_message',
                friendship_id: 'fr_1',
                message: {
                    id: 'fmsg_1',
                    friendship_id: 'fr_1',
                    is_mine: false,
                    sender_name: 'Lan Chi',
                    body: 'Chào cậu',
                    created_at: '2026-12-08T08:00:00Z',
                },
                created_at: '2026-12-08T08:00:00Z',
            });
            emitCaseEvent?.({
                type: 'case_message',
                case_id: 'cas_1',
                case_code: 'KB-01',
                school_id: 'sch_1',
                lane: 'yellow',
                sender_role: 'counselor',
                created_at: '2026-12-08T08:01:00Z',
            });
        });

        expect(document.title).toBe('Kề Bên');
        expect(document.getElementById('st-nav-home-desc')?.textContent).toBe('');
        expect(document.getElementById('st-nav-friends-desc')?.textContent).not.toContain('cuộc trò chuyện');
        expect(document.querySelector('.st-nav-badge')).toBeNull();

        fireEvent.click(screen.getAllByRole('button', { name: 'Cài đặt' })[0]);
        const settingsDialog = await screen.findByRole('dialog', { name: 'Cài đặt' });
        expect(within(settingsDialog).getByLabelText('Tên nút báo nhanh')).toBeDisabled();
        expect(within(settingsDialog).getByRole('switch', { name: 'Tắt rung khi báo khẩn' })).toBeDisabled();
        expect(within(settingsDialog).getByRole('switch', { name: 'Âm thanh tin nhắn' })).toBeDisabled();
        expect(within(settingsDialog).getByRole('switch', { name: 'Thông báo kín đáo' })).toBeDisabled();
        expect(within(settingsDialog).getByRole('button', { name: 'Lưu' })).toBeDisabled();
        expect(updatePrefsSpy).not.toHaveBeenCalled();

        const unlockButton = within(settingsDialog).getByRole('button', { name: 'Mở khóa cài đặt' });
        unlockButton.focus();
        fireEvent.click(unlockButton);
        const passcodeDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(passcodeDialog).getByRole('button', { name: digit }));
        }

        await waitFor(() => {
            expect(within(settingsDialog).getByRole('switch', { name: 'Thông báo kín đáo' })).not.toBeDisabled();
            expect(document.title).toBe('(2) Kề Bên');
        });
        expect(document.activeElement).toBe(settingsDialog.querySelector('.st-sheet-title'));
        expect(document.getElementById('st-nav-home-desc')?.textContent).toContain('1 hồ sơ có phản hồi mới');
        expect(document.getElementById('st-nav-friends-desc')?.textContent).toContain('1 cuộc trò chuyện có tin nhắn mới');

        fireEvent.click(within(settingsDialog).getByRole('button', { name: 'Xong' }));
        fireEvent.click(await screen.findByText('KB-01'));
        const composer = await screen.findByLabelText('Nhắn tư vấn viên');
        fireEvent.change(composer, { target: { value: 'Bản nháp riêng tư cần xóa khi khóa' } });

        fireEvent.click(screen.getAllByRole('button', { name: 'Báo cáo' })[0]);
        fireEvent.click(screen.getByRole('button', { name: 'Khóa hồ sơ' }));

        expect(document.title).toBe('Kề Bên');
        expect(document.querySelector('.st-nav-badge')).toBeNull();

        fireEvent.click(screen.getByRole('button', { name: 'Mở khóa hồ sơ' }));
        const relockDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(relockDialog).getByRole('button', { name: digit }));
        }
        fireEvent.click(await screen.findByText('KB-01'));
        const reopenedComposer = (await screen.findByLabelText('Nhắn tư vấn viên')) as HTMLTextAreaElement;
        expect(reopenedComposer.value).toBe('');
    });

    it('pauses student case polling while case SSE is connected and prevents duplicate same-tick SettingsSheet preference toggles', async () => {
        vi.spyOn(apiClient, 'getToken').mockReturnValue('tok_sse_poll_gate');
        const listCasesSpy = vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([sampleCase]);
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });

        let emitCaseStatus: ((status: sse.SSEConnectionStatus) => void) | null = null;
        vi.spyOn(sse, 'connectFriendEvents').mockImplementation(() => () => {});
        vi.spyOn(sse, 'connectStudentCaseEvents').mockImplementation((_token, _onEvent, onStatus) => {
            emitCaseStatus = onStatus;
            return () => {};
        });

        const view = render(
            <StudentApp
                user={{ ...sampleStudent, has_passcode: true }}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: 'Mở khóa hồ sơ' }));
        const dialog = await screen.findByRole('dialog');
        vi.useFakeTimers();
        await act(async () => {
            for (const digit of ['1', '2', '3', '4']) {
                fireEvent.click(within(dialog).getByRole('button', { name: digit }));
            }
        });
        expect(listCasesSpy).toHaveBeenCalledTimes(1);

        act(() => {
            emitCaseStatus?.('connected');
        });
        await act(async () => {
            await vi.advanceTimersByTimeAsync(35_000);
        });
        expect(listCasesSpy).toHaveBeenCalledTimes(1);

        act(() => {
            emitCaseStatus?.('disconnected');
        });
        await act(async () => {
            await vi.advanceTimersByTimeAsync(15_000);
        });
        expect(listCasesSpy).toHaveBeenCalledTimes(2);
        view.unmount();
        vi.useRealTimers();

        let resolvePref!: (user: UserProfile) => void;
        const prefSpy = vi.spyOn(apiClient, 'updatePreferences').mockImplementation(
            () =>
                new Promise<UserProfile>((resolve) => {
                    resolvePref = resolve;
                }),
        );
        render(
            <SettingsSheet
                user={sampleStudent}
                onClose={vi.fn()}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );
        const discreetSwitch = screen.getByRole('switch', { name: 'Thông báo kín đáo' });
        fireEvent.click(discreetSwitch);
        fireEvent.click(discreetSwitch);
        expect(prefSpy).toHaveBeenCalledTimes(1);
        await act(async () => {
            resolvePref({ ...sampleStudent, prefs: { ...sampleStudent.prefs, discreet_notifications: true } });
            await Promise.resolve();
        });
    });

    it('keeps SSE streams mounted across offline/online transitions so reconnect resync fires cleanly', async () => {
        const studentWithPasscode: UserProfile = {
            ...sampleStudent,
            has_passcode: true,
        };
        vi.spyOn(apiClient, 'getToken').mockReturnValue('tok_offline_sse');
        const listCasesSpy = vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([sampleCase]);
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });

        let emitFriendStatus: ((status: sse.SSEConnectionStatus, reason?: string) => void) | null = null;
        let emitCaseStatus: ((status: sse.SSEConnectionStatus, reason?: string) => void) | null = null;
        const disconnectFriends = vi.fn();
        const disconnectCases = vi.fn();
        const connectFriendsSpy = vi
            .spyOn(sse, 'connectFriendEvents')
            .mockImplementation((_token, _onEvent, onStatus) => {
                emitFriendStatus = onStatus;
                return disconnectFriends;
            });
        const connectCasesSpy = vi
            .spyOn(sse, 'connectStudentCaseEvents')
            .mockImplementation((_token, _onEvent, onStatus) => {
                emitCaseStatus = onStatus;
                return disconnectCases;
            });

        const { rerender } = render(
            <StudentApp
                user={studentWithPasscode}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
                isOffline={false}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: 'Mở khóa hồ sơ' }));
        const dialog = await screen.findByRole('dialog');
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(dialog).getByRole('button', { name: digit }));
        }
        await waitFor(() => expect(listCasesSpy).toHaveBeenCalledTimes(1));

        act(() => {
            emitFriendStatus?.('connected');
            emitCaseStatus?.('connected');
        });

        rerender(
            <StudentApp
                user={studentWithPasscode}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
                isOffline={true}
            />,
        );
        act(() => {
            emitFriendStatus?.('disconnected');
            emitCaseStatus?.('disconnected');
        });
        expect(screen.getByText('Đang ngoại tuyến')).toBeInTheDocument();
        expect(disconnectFriends).not.toHaveBeenCalled();
        expect(disconnectCases).not.toHaveBeenCalled();
        expect(connectFriendsSpy).toHaveBeenCalledTimes(1);
        expect(connectCasesSpy).toHaveBeenCalledTimes(1);

        const caseCallsBeforeReconnect = listCasesSpy.mock.calls.length;
        rerender(
            <StudentApp
                user={studentWithPasscode}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
                isOffline={false}
            />,
        );
        act(() => {
            emitFriendStatus?.('connected');
            emitCaseStatus?.('connected');
        });
        expect(screen.queryByText('Đang ngoại tuyến')).not.toBeInTheDocument();
        expect(disconnectFriends).not.toHaveBeenCalled();
        expect(disconnectCases).not.toHaveBeenCalled();
        expect(connectFriendsSpy).toHaveBeenCalledTimes(1);
        expect(connectCasesSpy).toHaveBeenCalledTimes(1);
        await waitFor(() => {
            expect(listCasesSpy.mock.calls.length).toBeGreaterThan(caseCallsBeforeReconnect);
        });
    });

    it('closes ReportFlow on passcode lock, gates SettingsSheet web push on passcodeLocked, and unlocks after creating passcode', async () => {
        const originalNotification = Object.getOwnPropertyDescriptor(window, 'Notification');
        const requestPermissionSpy = vi.fn().mockResolvedValue('granted');
        Object.defineProperty(window, 'Notification', {
            configurable: true,
            value: {
                permission: 'default',
                requestPermission: requestPermissionSpy,
            },
        });

        try {
            const lockedView = render(
                <SettingsSheet
                    user={{ ...sampleStudent, has_passcode: true }}
                    passcodeLocked={true}
                    onPasscodeUnlocked={vi.fn()}
                    onClose={vi.fn()}
                    onUserUpdated={vi.fn()}
                    onLogout={vi.fn()}
                    loggingOut={false}
                />,
            );
            const pushButton = screen.getByRole('button', { name: 'Bật thông báo đẩy' });
            expect(pushButton).toBeDisabled();
            fireEvent.click(pushButton);
            expect(requestPermissionSpy).not.toHaveBeenCalled();
            lockedView.unmount();

            const onPasscodeUnlocked = vi.fn();
            const onUserUpdated = vi.fn();
            const updatedWithPasscode: UserProfile = { ...sampleStudent, has_passcode: true };
            vi.spyOn(apiClient, 'setPasscode').mockResolvedValue(updatedWithPasscode);

            const setupView = render(
                <SettingsSheet
                    user={{ ...sampleStudent, has_passcode: false }}
                    passcodeLocked={false}
                    onPasscodeUnlocked={onPasscodeUnlocked}
                    onClose={vi.fn()}
                    onUserUpdated={onUserUpdated}
                    onLogout={vi.fn()}
                    loggingOut={false}
                />,
            );
            fireEvent.click(screen.getByRole('button', { name: 'Tạo mã khóa' }));
            const setupDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
            for (const digit of ['2', '4', '6', '8']) {
                fireEvent.click(within(setupDialog).getByRole('button', { name: digit }));
            }
            for (const digit of ['2', '4', '6', '8']) {
                fireEvent.click(within(setupDialog).getByRole('button', { name: digit }));
            }
            await waitFor(() => {
                expect(onUserUpdated).toHaveBeenCalledWith(updatedWithPasscode);
                expect(onPasscodeUnlocked).toHaveBeenCalledTimes(1);
            });
            setupView.unmount();

            vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);
            vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
            const originalVisibility = Object.getOwnPropertyDescriptor(document, 'visibilityState');
            let currentVisibility: DocumentVisibilityState = 'visible';
            Object.defineProperty(document, 'visibilityState', {
                configurable: true,
                get: () => currentVisibility,
            });
            try {
                render(
                    <StudentApp
                        user={{ ...sampleStudent, has_passcode: true }}
                        onUserUpdated={vi.fn()}
                        onLogout={vi.fn()}
                        loggingOut={false}
                    />,
                );
                fireEvent.click(screen.getByRole('button', { name: 'Mở khóa hồ sơ' }));
                const unlockDialog = await screen.findByRole('dialog');
                for (const digit of ['1', '2', '3', '4']) {
                    fireEvent.click(within(unlockDialog).getByRole('button', { name: digit }));
                }
                await waitFor(() => {
                    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
                });

                fireEvent.click(screen.getByRole('button', { name: /Cần hỗ trợ/ }));
                expect(await screen.findByRole('dialog')).toBeInTheDocument();

                vi.useFakeTimers();
                currentVisibility = 'hidden';
                act(() => {
                    document.dispatchEvent(new Event('visibilitychange'));
                });
                await act(async () => {
                    await vi.advanceTimersByTimeAsync(30_100);
                });
                expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
            } finally {
                if (originalVisibility) {
                    Object.defineProperty(document, 'visibilityState', originalVisibility);
                } else {
                    Reflect.deleteProperty(document, 'visibilityState');
                }
            }
        } finally {
            if (originalNotification) {
                Object.defineProperty(window, 'Notification', originalNotification);
            } else {
                Reflect.deleteProperty(window, 'Notification');
            }
        }
    });

    it('keeps focus inside remaining outer Sheet when nested Sheet opens while document.activeElement is document.body', async () => {
        render(
            <StudentApp
                user={{ ...sampleStudent, has_passcode: true }}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        fireEvent.click(screen.getAllByRole('button', { name: 'Cài đặt' })[0]);
        const settingsDialog = await screen.findByRole('dialog', { name: 'Cài đặt' });
        const settingsTitle = settingsDialog.querySelector<HTMLElement>('.st-sheet-title');
        expect(settingsTitle).not.toBeNull();

        (document.activeElement as HTMLElement | null)?.blur();
        expect(document.activeElement).toBe(document.body);

        const changePasscodeButton = within(settingsDialog).getByRole('button', { name: 'Đổi mã khóa' });
        fireEvent.click(changePasscodeButton);
        const nestedDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        fireEvent.click(within(nestedDialog).getByRole('button', { name: 'Hủy' }));

        await waitFor(() => {
            expect(screen.queryByRole('dialog', { name: 'Mã khóa riêng tư' })).not.toBeInTheDocument();
        });
        expect(document.activeElement).toBe(settingsTitle);
        expect(settingsDialog.contains(document.activeElement)).toBe(true);

        changePasscodeButton.focus();
        expect(document.activeElement).toBe(changePasscodeButton);
        fireEvent.click(changePasscodeButton);
        const secondNestedDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        fireEvent.click(within(secondNestedDialog).getByRole('button', { name: 'Hủy' }));

        await waitFor(() => {
            expect(screen.queryByRole('dialog', { name: 'Mã khóa riêng tư' })).not.toBeInTheDocument();
        });
        expect(document.activeElement).toBe(changePasscodeButton);
    });

    it('isolates nested Sheet cancel events so inner Escape never closes outer Sheet', () => {
        const onOuterClose = vi.fn();
        const onInnerClose = vi.fn();

        const { rerender } = render(
            <Sheet title="Cài đặt" onClose={onOuterClose}>
                <Sheet title="Mã khóa riêng tư" onClose={onInnerClose} preventClose={true}>
                    <p>Nội dung khóa</p>
                </Sheet>
            </Sheet>,
        );

        const outerDialog = screen.getByRole('dialog', { name: 'Cài đặt' });
        const innerDialog = screen.getByRole('dialog', { name: 'Mã khóa riêng tư' });

        const lockedCancelEvent = new Event('cancel', { bubbles: false, cancelable: true });
        fireEvent(innerDialog, lockedCancelEvent);
        expect(lockedCancelEvent.defaultPrevented).toBe(true);
        expect(onInnerClose).not.toHaveBeenCalled();
        expect(onOuterClose).not.toHaveBeenCalled();

        rerender(
            <Sheet title="Cài đặt" onClose={onOuterClose}>
                <Sheet title="Mã khóa riêng tư" onClose={onInnerClose} preventClose={false}>
                    <p>Nội dung khóa</p>
                </Sheet>
            </Sheet>,
        );

        const unlockCancelEvent = new Event('cancel', { bubbles: false, cancelable: true });
        fireEvent(innerDialog, unlockCancelEvent);
        expect(unlockCancelEvent.defaultPrevented).toBe(true);
        expect(onInnerClose).toHaveBeenCalledTimes(1);
        expect(onOuterClose).not.toHaveBeenCalled();

        const outerCancelEvent = new Event('cancel', { bubbles: false, cancelable: true });
        fireEvent(outerDialog, outerCancelEvent);
        expect(outerCancelEvent.defaultPrevented).toBe(true);
        expect(onOuterClose).toHaveBeenCalledTimes(1);
    });
});
