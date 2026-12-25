import '@testing-library/jest-dom/vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, apiClient } from '../../../shared/api/client';
import type { AITurnResponse, UserProfile } from '../../../shared/types/api';
import { CompanionView } from './CompanionView';

const student: UserProfile = {
    id: 'stu_1',
    role: 'student',
    prefs: { quick_report_label: 'Cần hỗ trợ', ai_nickname: 'Mây' },
    status: 'active',
};

function turnResponse(overrides: Partial<AITurnResponse> = {}): AITurnResponse {
    return {
        session_id: 'sess_server',
        reply: 'Mình đang nghe đây.',
        level: 'green',
        flow: 'auto',
        turn: 1,
        max_turns: 12,
        turn_limit_reached: false,
        suggest_counselor: false,
        create_red_case: false,
        ...overrides,
    };
}

function renderView(user: UserProfile = student) {
    const props = {
        onUserUpdated: vi.fn(),
        onTriggerRedReport: vi.fn(),
        onOpenReport: vi.fn(),
        onOpenCases: vi.fn(),
    };
    const rendered = render(<CompanionView user={user} {...props} />);
    return { ...props, rerender: rendered.rerender };
}

function typeAndSend(text: string) {
    const composer = screen.getByRole('textbox', { name: 'Soạn tin nhắn' });
    fireEvent.change(composer, { target: { value: text } });
    fireEvent.keyDown(composer, { key: 'Enter' });
}

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

describe('CompanionView', () => {
    it('shows the emergency card with hotline and red report action on a red reply', async () => {
        vi.spyOn(apiClient, 'aiTurn').mockResolvedValue(
            turnResponse({ level: 'red', create_red_case: true, hotline: '111', reply: 'Bạn không một mình.' }),
        );
        const { onTriggerRedReport } = renderView();

        expect(screen.getByRole('heading', { name: 'Mây' })).toBeInTheDocument();
        typeAndSend('mình không muốn sống nữa');

        expect(await screen.findByRole('heading', { name: 'Cần hỗ trợ ngay' })).toBeInTheDocument();
        expect(screen.getByRole('link', { name: /Gọi 111/ })).toHaveAttribute('href', 'tel:111');
        expect(screen.queryByRole('textbox', { name: 'Soạn tin nhắn' })).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Gửi báo khẩn' }));
        expect(onTriggerRedReport).toHaveBeenCalledTimes(1);
    });

    it('keeps the text on failure, retries with the same turn id and reuses the session', async () => {
        const aiTurn = vi
            .spyOn(apiClient, 'aiTurn')
            .mockRejectedValueOnce(new ApiError(503, 'server', 'Trợ lý đang bận. Vui lòng thử lại sau ít phút.'))
            .mockResolvedValueOnce(turnResponse({ suggest_counselor: true, level: 'yellow' }))
            .mockResolvedValueOnce(turnResponse({ turn: 2 }));
        const { onOpenReport, onOpenCases } = renderView();

        const composer = screen.getByRole('textbox', { name: 'Soạn tin nhắn' });
        fireEvent.change(composer, { target: { value: 'Mình bị trêu suốt' } });
        fireEvent.keyDown(composer, { key: 'Enter', shiftKey: true });
        expect(aiTurn).not.toHaveBeenCalled();
        fireEvent.keyDown(composer, { key: 'Enter' });

        expect(await screen.findByText('Trợ lý đang bận. Vui lòng thử lại sau ít phút.')).toBeInTheDocument();
        expect(screen.getByText('Mình bị trêu suốt')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Gửi lại' }));
        expect(await screen.findByText('Mình đang nghe đây.')).toBeInTheDocument();

        const firstRequest = aiTurn.mock.calls[0][0];
        const retryRequest = aiTurn.mock.calls[1][0];
        expect(retryRequest).toMatchObject({
            session_id: firstRequest.session_id,
            turn_id: firstRequest.turn_id,
            message: 'Mình bị trêu suốt',
            flow: 'auto',
            ai_nickname: 'Mây',
        });

        fireEvent.click(screen.getByRole('button', { name: 'Nhắn tư vấn viên' }));
        fireEvent.click(screen.getByRole('button', { name: 'Xem hồ sơ' }));
        expect(onOpenReport).toHaveBeenCalledWith('');
        expect(onOpenCases).toHaveBeenCalledTimes(1);

        typeAndSend('Cảm ơn');
        await screen.findByText('Cảm ơn');
        expect(aiTurn.mock.calls[2][0]).toMatchObject({ session_id: 'sess_server' });
        expect(aiTurn.mock.calls[2][0].turn_id).not.toBe(firstRequest.turn_id);
    });

    it('opens AI profile from the info icon to rename and reset session', async () => {
        const updatedStudent: UserProfile = {
            ...student,
            prefs: { ...student.prefs, ai_nickname: 'Nắng' },
        };
        const updatePrefs = vi.spyOn(apiClient, 'updatePreferences').mockResolvedValue(updatedStudent);
        vi.spyOn(apiClient, 'aiTurn').mockResolvedValue(turnResponse());

        const { onUserUpdated, onTriggerRedReport, onOpenReport, onOpenCases, rerender } = renderView();

        fireEvent.click(screen.getByRole('button', { name: 'Thông tin AI' }));
        expect(screen.getByRole('dialog', { name: 'Thông tin AI' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: /Phiên mới/ })).toBeDisabled();

        fireEvent.click(screen.getByRole('button', { name: /Đổi tên AI/ }));
        const input = screen.getByLabelText('Tên AI');
        fireEvent.change(input, { target: { value: 'a'.repeat(41) } });
        expect(screen.getByRole('button', { name: 'Lưu tên' })).toBeDisabled();

        fireEvent.change(input, { target: { value: '  Nắng  ' } });
        fireEvent.click(screen.getByRole('button', { name: 'Lưu tên' }));

        await waitFor(() => {
            expect(onUserUpdated).toHaveBeenCalledWith(updatedStudent);
        });
        expect(updatePrefs).toHaveBeenCalledWith({
            ai_nickname: 'Nắng',
        });

        rerender(
            <CompanionView
                user={updatedStudent}
                onUserUpdated={onUserUpdated}
                onTriggerRedReport={onTriggerRedReport}
                onOpenReport={onOpenReport}
                onOpenCases={onOpenCases}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: 'Xong' }));
        expect(screen.getByRole('heading', { name: 'Nắng' })).toBeInTheDocument();

        typeAndSend('Xin chào');
        expect(await screen.findByText('Mình đang nghe đây.')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Thông tin AI' }));
        expect(screen.getByRole('dialog', { name: 'Thông tin AI' })).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: /Phiên mới/ }));
        fireEvent.click(screen.getByRole('button', { name: 'Phiên mới' }));

        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
        expect(screen.queryByText('Mình đang nghe đây.')).not.toBeInTheDocument();
    });

    it('supports embedded mode back navigation and resets conversation when user changes', async () => {
        vi.spyOn(apiClient, 'aiTurn').mockResolvedValue(turnResponse({ reply: 'Chào cậu!' }));
        const onBack = vi.fn();
        const props = {
            onUserUpdated: vi.fn(),
            onTriggerRedReport: vi.fn(),
            onOpenReport: vi.fn(),
            onOpenCases: vi.fn(),
        };
        const { rerender } = render(
            <CompanionView user={student} embedded onBack={onBack} {...props} />,
        );

        fireEvent.click(screen.getByRole('button', { name: 'Quay lại danh sách bạn bè' }));
        expect(onBack).toHaveBeenCalledTimes(1);

        typeAndSend('Chào Mây');
        expect(await screen.findByText('Chào cậu!')).toBeInTheDocument();

        rerender(
            <CompanionView
                user={{ ...student, id: 'stu_2' }}
                embedded
                onBack={onBack}
                {...props}
            />,
        );
        expect(screen.queryByText('Chào cậu!')).not.toBeInTheDocument();
    });

    it('closes conversation when turn reaches max_turns even if turn_limit_reached is false', async () => {
        vi.spyOn(apiClient, 'aiTurn').mockResolvedValue(
            turnResponse({ turn: 12, max_turns: 12, turn_limit_reached: false }),
        );
        renderView();

        typeAndSend('Lượt cuối');
        expect(await screen.findByRole('heading', { name: 'Hết lượt phiên này' })).toBeInTheDocument();
        expect(screen.queryByRole('textbox', { name: 'Soạn tin nhắn' })).not.toBeInTheDocument();
    });

    it('does not submit on Enter while IME composition is active (keyCode 229)', () => {
        const aiTurn = vi.spyOn(apiClient, 'aiTurn').mockResolvedValue(turnResponse());
        renderView();

        const composer = screen.getByRole('textbox', { name: 'Soạn tin nhắn' });
        fireEvent.change(composer, { target: { value: 'Xin chao' } });
        fireEvent.keyDown(composer, { key: 'Enter', keyCode: 229 });

        expect(aiTurn).not.toHaveBeenCalled();
    });

    it('does not resurrect a closed session draft after clicking Phiên mới', async () => {
        vi.spyOn(apiClient, 'aiTurn').mockResolvedValue(
            turnResponse({ turn: 12, max_turns: 12, turn_limit_reached: true }),
        );
        renderView();

        const composer = screen.getByRole('textbox', { name: 'Soạn tin nhắn' });
        fireEvent.change(composer, { target: { value: 'Lượt cuối cùng' } });
        fireEvent.keyDown(composer, { key: 'Enter' });

        expect(await screen.findByRole('heading', { name: 'Hết lượt phiên này' })).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Phiên mới' }));
        const confirmButtons = screen.getAllByRole('button', { name: 'Phiên mới' });
        fireEvent.click(confirmButtons[confirmButtons.length - 1]);

        const freshComposer = await screen.findByRole('textbox', { name: 'Soạn tin nhắn' });
        expect(freshComposer).toHaveValue('');
    });

    it('sends Turn 0 with who5_assessment_id when opened via WHO-5 handoff', async () => {
        const aiTurn = vi.spyOn(apiClient, 'aiTurn').mockResolvedValue(
            turnResponse({ reply: 'Nghe bạn hơi đuối mấy hôm nay ha, chuyện gì làm bạn mệt nhất?' }),
        );
        const onWHO5HandoffConsumed = vi.fn();
        render(
            <CompanionView
                user={student}
                who5Handoff={{
                    assessmentId: 'who5_handoff_1',
                    openerMessage: 'Hai tuần vừa rồi mình thấy khá mệt, mình muốn tâm sự một chút.',
                }}
                onWHO5HandoffConsumed={onWHO5HandoffConsumed}
                onTriggerRedReport={vi.fn()}
                onOpenReport={vi.fn()}
                onOpenCases={vi.fn()}
            />,
        );

        expect(
            await screen.findByText('Nghe bạn hơi đuối mấy hôm nay ha, chuyện gì làm bạn mệt nhất?'),
        ).toBeInTheDocument();
        expect(onWHO5HandoffConsumed).toHaveBeenCalledTimes(1);
        expect(aiTurn).toHaveBeenCalledWith(
            expect.objectContaining({
                message: 'Hai tuần vừa rồi mình thấy khá mệt, mình muốn tâm sự một chút.',
                who5_assessment_id: 'who5_handoff_1',
                flow: 'auto',
            }),
            expect.any(AbortSignal),
        );
    });

    it('retries WHO-5 handoff without who5_assessment_id when an older backend rejects the unknown JSON field', async () => {
        const aiTurn = vi
            .spyOn(apiClient, 'aiTurn')
            .mockRejectedValueOnce(new ApiError(400, 'validation', 'Dữ liệu không hợp lệ.', 'invalid json body'))
            .mockResolvedValueOnce(turnResponse({ reply: 'Mình ở đây nghe bạn kể tiếp nè.' }));

        render(
            <CompanionView
                user={student}
                who5Handoff={{
                    assessmentId: 'who5_handoff_legacy',
                    openerMessage: 'Hai tuần vừa rồi mình thấy hơi mệt, mình muốn chia sẻ thêm.',
                }}
                onTriggerRedReport={vi.fn()}
                onOpenReport={vi.fn()}
                onOpenCases={vi.fn()}
            />,
        );

        expect(await screen.findByText('Mình ở đây nghe bạn kể tiếp nè.')).toBeInTheDocument();
        expect(aiTurn).toHaveBeenCalledTimes(2);
        expect(aiTurn.mock.calls[0][0]).toMatchObject({ who5_assessment_id: 'who5_handoff_legacy' });
        expect(aiTurn.mock.calls[1][0]).not.toHaveProperty('who5_assessment_id');
    });
});
