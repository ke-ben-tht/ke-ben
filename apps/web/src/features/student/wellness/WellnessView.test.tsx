import '@testing-library/jest-dom/vitest';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, apiClient } from '../../../shared/api/client';
import * as passkeys from '../../../shared/api/passkeys';
import type { MoodCheckin, UserProfile, WHO5Assessment } from '../../../shared/types/api';
import { WellnessView } from './WellnessView';
import { buildLocalWHO5FallbackAnalysis, WHO5ResultStage } from './WHO5AnalysisView';

const student: UserProfile = { id: 'stu_1', role: 'student', prefs: {}, status: 'active' };

function checkin(overrides: Partial<MoodCheckin> = {}): MoodCheckin {
    return {
        id: 'chk_1',
        user_id: 'stu_1',
        mood_level: 2,
        created_at: new Date().toISOString(),
        ...overrides,
    };
}

function assessment(totalScore: number): WHO5Assessment {
    return {
        id: 'who_1',
        user_id: 'stu_1',
        q1: 2,
        q2: 2,
        q3: 2,
        q4: 2,
        q5: 2,
        total_score: totalScore,
        created_at: new Date().toISOString(),
    };
}

function renderView(userOverrides: Partial<UserProfile> = {}) {
    const onOpenCompanion = vi.fn();
    const onOpenReport = vi.fn();
    const onUserUpdated = vi.fn();
    render(
        <WellnessView
            user={{ ...student, ...userOverrides }}
            onUserUpdated={onUserUpdated}
            onOpenCompanion={onOpenCompanion}
            onOpenReport={onOpenReport}
        />,
    );
    return { onOpenCompanion, onOpenReport, onUserUpdated };
}

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
});

describe('WellnessView', () => {
    it('reveals the whole WHO-5 summary on request or reduced motion and never restarts it', () => {
        vi.useFakeTimers();
        const reduced = Object.assign(new EventTarget(), { matches: false });
        const allowed = Object.assign(new EventTarget(), { matches: true });
        vi.stubGlobal('matchMedia', (query: string) =>
            query.includes('no-preference') ? allowed : reduced,
        );
        const result = { assessment: assessment(13), suggest_counselor: false, guidance_note: '' };
        const analysis = buildLocalWHO5FallbackAnalysis(result);
        const stage = <WHO5ResultStage result={result} analysis={analysis} />;
        const { unmount } = render(stage);
        const skip = () => screen.queryByRole('button', { name: 'Đọc toàn bộ' });
        const summary = () => document.querySelector('.st-who5-summary [aria-hidden="true"]')?.textContent;
        act(() => vi.advanceTimersByTime(180));
        expect(summary()).not.toEqual(analysis.summary);
        fireEvent.click(skip()!);
        act(() => vi.advanceTimersByTime(200));
        expect(summary()).toEqual(analysis.summary);
        expect(skip()).toBeNull();
        unmount();

        render(stage);
        const setReduced = (matches: boolean) => act(() => {
            allowed.matches = !matches;
            reduced.matches = matches;
            reduced.dispatchEvent(Object.assign(new Event('change'), { matches }));
        });
        expect(skip()).toBeInTheDocument();
        setReduced(true);
        expect(summary()).toEqual(analysis.summary);
        expect(document.querySelector('.speaking-shield.is-speaking')).toBeNull();
        setReduced(false);
        act(() => vi.advanceTimersByTime(300));
        expect(summary()).toEqual(analysis.summary);
    });

    it('morphs the shield mouth curve smoothly between levels 1 and 5 and springs back on deselection', () => {
        const originalRAF = window.requestAnimationFrame;
        const originalCAF = window.cancelAnimationFrame;
        let nowMs = 0;
        const queuedFrames: FrameRequestCallback[] = [];

        vi.stubGlobal('matchMedia', (media: string) => ({
            matches: media === '(prefers-reduced-motion: no-preference)',
            addEventListener: vi.fn(),
            removeEventListener: vi.fn(),
        }));
        vi.spyOn(performance, 'now').mockImplementation(() => nowMs);
        window.requestAnimationFrame = vi.fn((callback: FrameRequestCallback) => {
            queuedFrames.push(callback);
            return queuedFrames.length;
        });
        window.cancelAnimationFrame = vi.fn();

        const flushFrames = (count: number) => {
            for (let stepIndex = 0; stepIndex < count; stepIndex += 1) {
                const next = queuedFrames.shift();
                if (!next) break;
                nowMs += 32;
                next(nowMs);
            }
        };

        const parseControlY = (pathData: string | null) => {
            const match = /Q512\s+([0-9.]+)/.exec(pathData ?? '');
            return match ? Number.parseFloat(match[1]) : 0;
        };

        try {
            renderView();
            const artwork = document.querySelector<HTMLDivElement>('.shield-artwork')!;
            const body = document.querySelector<SVGGElement>('[data-shield-body]')!;
            const mouth = document.querySelector<SVGPathElement>('[data-shield-mouth]')!;
            const high = screen.getByRole('button', { name: 'Vui vẻ, mức 5 trên 5' });
            const initialControlY = parseControlY(mouth.getAttribute('d'));

            fireEvent.click(screen.getByRole('button', { name: 'Rất tệ, mức 1 trên 5' }));
            expect(artwork.dataset.shieldMoodLevel).toBe('1');
            flushFrames(40);
            const sadControlY = parseControlY(mouth.getAttribute('d'));
            expect(sadControlY).toBeLessThan(initialControlY);
            expect(body.style.transform).toContain('rotate(-6.50deg)');

            fireEvent.click(high);
            expect(artwork.dataset.shieldMoodLevel).toBe('5');
            flushFrames(3);
            const midFlightControlY = parseControlY(mouth.getAttribute('d'));
            expect(midFlightControlY).toBeGreaterThan(sadControlY);
            flushFrames(50);
            const happyControlY = parseControlY(mouth.getAttribute('d'));
            expect(happyControlY).toBeGreaterThan(initialControlY);

            fireEvent.click(high);
            expect(artwork.dataset.shieldMoodLevel).toBeUndefined();
            flushFrames(50);
            expect(body.style.transform).toBe('');
            expect(parseControlY(mouth.getAttribute('d'))).toBe(initialControlY);
        } finally {
            window.requestAnimationFrame = originalRAF;
            window.cancelAnimationFrame = originalCAF;
        }
    });

    it('keeps all 500 Unicode scalars in a multiline mood note', async () => {
        const createSpy = vi.spyOn(apiClient, 'createMoodCheckin').mockResolvedValue({
            checkin: checkin(),
            suggest_support: false,
        });
        renderView();
        fireEvent.click(screen.getByRole('button', { name: /Không vui, mức 2/ }));
        const note = screen.getByRole('textbox', { name: /Ghi chú/ });
        const content = 'Ổn\n' + '🌱'.repeat(497);
        fireEvent.change(note, { target: { value: content + 'x' } });
        expect(note).toHaveValue(content);
        expect(screen.getByText('500/500')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cảm xúc' }));
        await waitFor(() => expect(createSpy).toHaveBeenCalledWith(expect.objectContaining({ note: content })));
    });

    it.each([0, 5])('renders the score and all bars when each answer is %i', (answer) => {
        const score = answer * 5;
        const result = {
            assessment: { ...assessment(score), q1: answer, q2: answer, q3: answer, q4: answer, q5: answer },
            suggest_counselor: score === 0,
            guidance_note: '',
        };
        render(<WHO5ResultStage result={result} analysis={buildLocalWHO5FallbackAnalysis(result)} />);
        expect(screen.getByRole('meter')).toHaveTextContent(`${score * 4}%`);
        expect(screen.getByRole('meter')).toHaveAttribute('aria-valuenow', String(score));
        fireEvent.click(screen.getByRole('button', { name: 'Chi tiết 5 câu' }));
        expect(screen.getAllByText(`${answer}/5`)).toHaveLength(5);
        for (const row of screen.getAllByRole('listitem')) {
            expect(row.querySelector('.st-who5-breakdown-fill')).toHaveStyle({ transform: `scaleX(${answer / 5})` });
        }
    });

    it('shows a zero change from the previous score and exposes all five answers on demand', () => {
        const result = {
            assessment: assessment(10),
            suggest_counselor: true,
            guidance_note: '',
            previous_total_score: 10,
        };
        render(<WHO5ResultStage result={result} analysis={buildLocalWHO5FallbackAnalysis(result)} />);
        expect(screen.getByText('Bằng lần trước')).toBeInTheDocument();
        expect(screen.getByRole('meter')).toHaveAttribute('aria-valuetext', '10 trên 25 điểm, 40%');
        const toggle = screen.getByRole('button', { name: 'Chi tiết 5 câu' });
        expect(toggle).toHaveAttribute('aria-expanded', 'false');
        expect(screen.queryByRole('list')).not.toBeInTheDocument();
        fireEvent.click(toggle);
        const list = screen.getByRole('list', { name: 'Chi tiết 5 câu hỏi WHO-5' });
        expect(toggle).toHaveAttribute('aria-controls', list.id);
        expect(within(list).getAllByRole('listitem')).toHaveLength(5);
        fireEvent.click(toggle);
        expect(list).not.toBeVisible();
    });

    it('posts the chosen mood, tag and note, then offers support when the server suggests it', async () => {
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([]);
        const createSpy = vi.spyOn(apiClient, 'createMoodCheckin').mockResolvedValue({
            checkin: checkin({ id: 'chk_new', mood_level: 2, context_tag: 'Ở lớp', note: 'Hơi mệt' }),
            suggest_support: true,
        });
        const { onOpenCompanion, onOpenReport } = renderView();

        expect(screen.getByRole('button', { name: /Lịch sử/ })).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Lưu cảm xúc' })).not.toBeInTheDocument();

        const moodButton = screen.getByRole('button', { name: 'Không vui, mức 2 trên 5' });
        fireEvent.click(moodButton);
        expect(moodButton).toHaveAttribute('aria-pressed', 'true');
        expect(screen.getByRole('button', { name: 'Lưu cảm xúc' })).toBeInTheDocument();

        fireEvent.click(moodButton);
        expect(moodButton).toHaveAttribute('aria-pressed', 'false');
        expect(screen.queryByRole('button', { name: 'Lưu cảm xúc' })).not.toBeInTheDocument();

        fireEvent.click(moodButton);
        fireEvent.click(screen.getByRole('button', { name: 'Ở lớp' }));
        fireEvent.change(screen.getByPlaceholderText('Ghi chú (tùy chọn)'), { target: { value: '  Hơi mệt  ' } });
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cảm xúc' }));

        await screen.findByText('Đã lưu: Không vui');
        expect(createSpy).toHaveBeenCalledWith({ mood_level: 2, context_tag: 'Ở lớp', note: 'Hơi mệt' });
        expect(screen.queryByText('Hơi mệt')).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Mở trợ lý AI' }));
        fireEvent.click(screen.getByRole('button', { name: 'Nhắn tư vấn viên' }));
        expect(onOpenCompanion).toHaveBeenCalledTimes(1);
        expect(onOpenReport).toHaveBeenCalledTimes(1);
    });

    it('steps through WHO-5, enforces the 10-second analyzing orb stage, and hands off context to AI chat', async () => {
        vi.useFakeTimers();
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([]);
        const createSpy = vi.spyOn(apiClient, 'createWHO5').mockResolvedValue({
            assessment: assessment(8),
            suggest_counselor: true,
            guidance_note: 'Bạn có thể nói chuyện với tư vấn viên.',
        });
        const analyzeSpy = vi.spyOn(apiClient, 'analyzeWHO5').mockResolvedValue({
            assessment_id: 'who_1',
            source: 'ai',
            tone: 'supportive',
            headline: 'Mức năng lượng hai tuần qua đang ở ngưỡng thấp',
            summary:
                'Kết quả 8/25 cho thấy năng lượng và cảm giác thư giãn suy giảm. Bạn có thể trao đổi thêm với trợ lý AI hoặc chuyên viên tham vấn.',
            chat_opener: 'Hai tuần vừa rồi mình thấy hơi đuối, mình muốn tâm sự một chút.',
            suggest_counselor: true,
        });
        const { onOpenCompanion, onOpenReport } = renderView();

        fireEvent.click(screen.getByRole('button', { name: /^Nhìn lại 2 tuần/ }));
        const dialog = screen.getByRole('dialog');

        for (let step = 1; step <= 4; step += 1) {
            expect(within(dialog).getByText(`Câu ${step}/5`)).toBeInTheDocument();
            const nextButton = within(dialog).getByRole('button', { name: 'Tiếp theo' });
            expect(nextButton).toBeDisabled();
            const optionButton = within(dialog).getByRole('radio', { name: /Ít hơn một nửa thời gian/ });
            fireEvent.click(optionButton);
            expect(optionButton).toHaveAttribute('aria-checked', 'true');
            expect(nextButton).toBeEnabled();
            fireEvent.click(nextButton);
        }

        expect(within(dialog).getByText('Câu 5/5')).toBeInTheDocument();
        fireEvent.click(within(dialog).getByRole('button', { name: 'Câu trước' }));
        expect(within(dialog).getByText('Câu 4/5')).toBeInTheDocument();
        fireEvent.click(within(dialog).getByRole('button', { name: 'Tiếp theo' }));

        const submitButton = within(dialog).getByRole('button', { name: 'Xem kết quả' });
        expect(submitButton).toBeDisabled();
        fireEvent.click(within(dialog).getByRole('radio', { name: /Ít hơn một nửa thời gian/ }));
        expect(submitButton).toBeEnabled();
        await act(async () => {
            fireEvent.click(submitButton);
            await Promise.resolve();
        });

        expect(createSpy).toHaveBeenCalledWith({ q1: 2, q2: 2, q3: 2, q4: 2, q5: 2 });
        expect(analyzeSpy).toHaveBeenCalledWith('who_1', expect.any(AbortSignal));
        expect(within(dialog).getByText('Đang thu thập thông tin…')).toBeInTheDocument();

        await act(async () => {
            await vi.advanceTimersByTimeAsync(3_400);
        });
        expect(within(dialog).getByText('Đang xử lý thông tin…')).toBeInTheDocument();

        await act(async () => {
            await vi.advanceTimersByTimeAsync(3_400);
        });
        expect(within(dialog).getByText('Đang phân tích…')).toBeInTheDocument();
        expect(within(dialog).queryByText('Mức năng lượng hai tuần qua đang ở ngưỡng thấp')).not.toBeInTheDocument();

        await act(async () => {
            await vi.advanceTimersByTimeAsync(3_300);
        });

        expect(within(dialog).getByText('Mức năng lượng hai tuần qua đang ở ngưỡng thấp')).toBeInTheDocument();
        expect(within(dialog).getByRole('meter', { name: 'Điểm Nhìn lại 2 tuần' })).toHaveAttribute(
            'aria-valuenow',
            '8',
        );
        expect(within(dialog).queryByText(/111/)).not.toBeInTheDocument();

        fireEvent.click(within(dialog).getByRole('button', { name: 'Trò chuyện với AI' }));
        expect(onOpenCompanion).toHaveBeenCalledWith({
            assessmentId: 'who_1',
            openerMessage: 'Hai tuần vừa rồi mình thấy hơi đuối, mình muốn tâm sự một chút.',
        });
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Nhắn chuyên viên tham vấn' })).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Nhắn chuyên viên tham vấn' }));
        expect(onOpenReport).toHaveBeenCalledTimes(1);
    });

    it('shows cooldown countdown when WHO-5 submission hits 429 rate limit', async () => {
        vi.useFakeTimers();
        vi.spyOn(apiClient, 'createWHO5').mockRejectedValue(
            new ApiError(
                429,
                'rate_limited',
                'Vui lòng chờ 10 giây trước khi đánh giá lại.',
                'who5 cooldown',
                10,
            ),
        );
        renderView();

        fireEvent.click(screen.getByRole('button', { name: /^Nhìn lại 2 tuần/ }));
        const dialog = screen.getByRole('dialog');
        for (let step = 1; step <= 5; step += 1) {
            fireEvent.click(within(dialog).getByRole('radio', { name: /Hơn một nửa thời gian/ }));
            if (step < 5) {
                fireEvent.click(within(dialog).getByRole('button', { name: 'Tiếp theo' }));
            }
        }
        await act(async () => {
            fireEvent.click(within(dialog).getByRole('button', { name: 'Xem kết quả' }));
            await Promise.resolve();
        });
        expect(within(dialog).getByRole('alert')).toHaveTextContent('Vui lòng chờ 10 giây trước khi đánh giá lại.');
        expect(within(dialog).getByRole('button', { name: 'Chờ 10s' })).toBeDisabled();

        await act(async () => {
            await vi.advanceTimersByTimeAsync(10_000);
        });
        expect(within(dialog).getByRole('button', { name: 'Xem kết quả' })).toBeEnabled();
    });

    it('opens WHO-5 immediately on first touch and toggles the WHO-5 importance note via the info button', async () => {
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([]);
        renderView();

        function dispatchPointerDown(target: Node, pointerType: 'touch' | 'mouse') {
            const event = new MouseEvent('pointerdown', { bubbles: true, cancelable: true });
            Object.defineProperty(event, 'pointerType', { value: pointerType });
            Object.defineProperty(event, 'isPrimary', { value: true });
            fireEvent(target, event);
        }

        const who5Button = screen.getByRole('button', { name: /^Nhìn lại 2 tuần/ });
        const infoButton = screen.getByRole('button', { name: 'Tìm hiểu về Nhìn lại 2 tuần' });
        const trigger = who5Button.closest('.st-well-who5-trigger');
        expect(trigger).not.toBeNull();
        expect(who5Button).toHaveAccessibleDescription('Đánh giá cảm xúc trong 2 tuần qua.');
        expect(trigger).toHaveAttribute('data-hint-open', 'false');

        fireEvent.click(infoButton);
        expect(trigger).toHaveAttribute('data-hint-open', 'true');
        expect(infoButton).toHaveAttribute('aria-expanded', 'true');

        dispatchPointerDown(document.body, 'touch');
        expect(trigger).toHaveAttribute('data-hint-open', 'false');

        dispatchPointerDown(who5Button, 'touch');
        fireEvent.click(who5Button);
        expect(screen.getByRole('dialog')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Đóng' }));
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());

        dispatchPointerDown(who5Button, 'mouse');
        fireEvent.click(who5Button);
        expect(screen.getByRole('dialog')).toBeInTheDocument();
    });

    it('gates History behind a 4-digit passcode sheet and reveals entries only after verification', async () => {
        const listCheckinsSpy = vi
            .spyOn(apiClient, 'listMoodCheckins')
            .mockResolvedValue([checkin({ id: 'chk_secret', note: 'Ghi chú riêng tư' })]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([]);
        const verifySpy = vi
            .spyOn(apiClient, 'verifyPasscode')
            .mockResolvedValueOnce({ valid: false })
            .mockResolvedValueOnce({ valid: true });

        renderView({ has_passcode: true });

        expect(listCheckinsSpy).not.toHaveBeenCalled();
        expect(screen.queryByText('Ghi chú riêng tư')).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: /Lịch sử/ }));
        const dialog = await screen.findByRole('dialog');
        expect(within(dialog).getByText('Nhập mã khóa')).toBeInTheDocument();

        for (const digit of ['0', '0', '0', '0']) {
            fireEvent.click(within(dialog).getByRole('button', { name: digit }));
        }
        await within(dialog).findByText('Mã khóa không đúng. Thử lại.');
        expect(verifySpy).toHaveBeenCalledWith('0000');

        for (const digit of ['2', '5', '8', '0']) {
            fireEvent.click(within(dialog).getByRole('button', { name: digit }));
        }
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
        expect(verifySpy).toHaveBeenCalledWith('2580');
        await screen.findByText('Ghi chú riêng tư');

        fireEvent.click(screen.getByRole('button', { name: 'Khóa' }));
        expect(screen.queryByText('Ghi chú riêng tư')).not.toBeInTheDocument();
    });

    it('clears newly submitted check-in feedback when the tab becomes hidden while locked', async () => {
        vi.spyOn(apiClient, 'createMoodCheckin').mockResolvedValue({
            checkin: checkin({ id: 'chk_hide', mood_level: 2 }),
            suggest_support: true,
        });
        renderView({ has_passcode: true });

        fireEvent.click(screen.getByRole('button', { name: 'Không vui, mức 2 trên 5' }));
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cảm xúc' }));
        await screen.findByText('Đã lưu: Không vui');

        Object.defineProperty(document, 'visibilityState', {
            configurable: true,
            value: 'hidden',
        });
        document.dispatchEvent(new Event('visibilitychange'));

        await waitFor(() => {
            expect(screen.queryByText('Đã lưu: Không vui')).not.toBeInTheDocument();
        });
        Object.defineProperty(document, 'visibilityState', {
            configurable: true,
            value: 'visible',
        });
    });

    it('shows latest WHO-5 score only when history is unlocked and clears it on lock', async () => {
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([assessment(18)]);
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });

        renderView({ has_passcode: true });
        expect(screen.queryByText(/Gần nhất: 18\/25/)).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: /Lịch sử/ }));
        const dialog = await screen.findByRole('dialog');
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(dialog).getByRole('button', { name: digit }));
        }
        expect(await screen.findByText(/Gần nhất: 18\/25/)).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Khóa' }));
        expect(screen.queryByText(/Gần nhất: 18\/25/)).not.toBeInTheDocument();
    });

    it('drops in-flight check-in results after locking, retries failed history loads, and uses 3 WHO-5 score tiers', async () => {
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        const listCheckinsSpy = vi
            .spyOn(apiClient, 'listMoodCheckins')
            .mockRejectedValueOnce(new Error('network'))
            .mockResolvedValueOnce([]);
        vi.spyOn(apiClient, 'listWHO5')
            .mockRejectedValueOnce(new Error('network'))
            .mockResolvedValueOnce([assessment(15)]);

        let resolveCheckin!: (value: { checkin: MoodCheckin; suggest_support: boolean }) => void;
        vi.spyOn(apiClient, 'createMoodCheckin').mockImplementationOnce(
            () =>
                new Promise((resolve) => {
                    resolveCheckin = resolve;
                }),
        );

        renderView({ has_passcode: true });

        fireEvent.click(screen.getByRole('button', { name: /Lịch sử/ }));
        const dialog = await screen.findByRole('dialog');
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(dialog).getByRole('button', { name: digit }));
        }

        const retryButton = await screen.findByRole('button', { name: 'Thử lại' });
        fireEvent.click(retryButton);
        expect(await screen.findByText(/Gần nhất: 15\/25/)).toBeInTheDocument();
        expect(listCheckinsSpy).toHaveBeenCalledTimes(2);
        const who5Trigger = screen.getByRole('button', { name: /^Nhìn lại 2 tuần/ }).closest('.st-well-who5-trigger');
        expect(who5Trigger).toHaveClass('st-tone-blue');

        fireEvent.click(screen.getByRole('button', { name: 'Không vui, mức 2 trên 5' }));
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cảm xúc' }));
        fireEvent.click(screen.getByRole('button', { name: 'Khóa' }));

        resolveCheckin({
            checkin: checkin({ id: 'chk_late', mood_level: 2, note: 'Sau khi khóa' }),
            suggest_support: true,
        });
        await waitFor(() => {
            expect(screen.queryByText('Đã lưu: Không vui')).not.toBeInTheDocument();
        });
        expect(screen.queryByText('Sau khi khóa')).not.toBeInTheDocument();
    });

    it('drops in-flight history load responses if locked before promises resolve', async () => {
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        let resolveCheckins!: (value: MoodCheckin[]) => void;
        let resolveAssessments!: (value: WHO5Assessment[]) => void;
        vi.spyOn(apiClient, 'listMoodCheckins').mockImplementationOnce(
            () =>
                new Promise((resolve) => {
                    resolveCheckins = resolve;
                }),
        );
        vi.spyOn(apiClient, 'listWHO5').mockImplementationOnce(
            () =>
                new Promise((resolve) => {
                    resolveAssessments = resolve;
                }),
        );

        renderView({ has_passcode: true });

        fireEvent.click(screen.getByRole('button', { name: /Lịch sử/ }));
        const dialog = await screen.findByRole('dialog');
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(dialog).getByRole('button', { name: digit }));
        }

        const lockButton = await screen.findByRole('button', { name: 'Khóa' });
        fireEvent.click(lockButton);

        resolveCheckins([checkin({ id: 'chk_race', note: 'Ghi chú rò rỉ' })]);
        resolveAssessments([assessment(19)]);

        await new Promise((resolve) => setTimeout(resolve, 10));
        expect(screen.queryByText('Ghi chú rò rỉ')).not.toBeInTheDocument();
        expect(screen.queryByText(/Gần nhất: 19\/25/)).not.toBeInTheDocument();
    });

    it('magnifies the hovered mood button and neighbors smoothly on fine pointer hover and resets on leave', () => {
        const originalMatchMedia = window.matchMedia;
        const originalRAF = window.requestAnimationFrame;
        const originalCAF = window.cancelAnimationFrame;
        let nowMs = 0;
        const queuedFrames: FrameRequestCallback[] = [];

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
        vi.spyOn(performance, 'now').mockImplementation(() => nowMs);
        window.requestAnimationFrame = vi.fn((callback: FrameRequestCallback) => {
            queuedFrames.push(callback);
            return queuedFrames.length;
        });
        window.cancelAnimationFrame = vi.fn();

        const flushFrames = (count: number) => {
            for (let stepIndex = 0; stepIndex < count; stepIndex += 1) {
                const next = queuedFrames.shift();
                if (!next) break;
                nowMs += 32;
                next(nowMs);
            }
        };

        try {
            renderView();
            const moodsGroup = document.querySelector('.st-well-moods') as HTMLDivElement;
            expect(moodsGroup).toBeInTheDocument();
            vi.spyOn(moodsGroup, 'getBoundingClientRect').mockReturnValue({
                left: 0,
                top: 0,
                right: 532,
                bottom: 92,
                width: 532,
                height: 92,
                x: 0,
                y: 0,
                toJSON: () => ({}),
            });

            const buttons = Array.from(moodsGroup.querySelectorAll<HTMLButtonElement>('.st-well-mood'));
            expect(buttons).toHaveLength(5);

            const touchEvent = new MouseEvent('pointermove', { bubbles: true, clientX: 266 });
            Object.defineProperty(touchEvent, 'pointerType', { value: 'touch' });
            fireEvent(moodsGroup, touchEvent);
            expect(moodsGroup).not.toHaveClass('is-magnifying');

            const mouseMove = new MouseEvent('pointermove', { bubbles: true, clientX: 266 });
            Object.defineProperty(mouseMove, 'pointerType', { value: 'mouse' });
            fireEvent(moodsGroup, mouseMove);
            expect(moodsGroup).toHaveClass('is-magnifying');

            flushFrames(25);
            const parseIconScale = (button: HTMLButtonElement) => {
                const transform = button.querySelector('svg')?.style.transform ?? '';
                const match = /scale\(([0-9.]+)\)/.exec(transform);
                return match ? Number.parseFloat(match[1]) : 1;
            };
            const centerScale = parseIconScale(buttons[2]);
            const neighborScale = parseIconScale(buttons[1]);
            const farScale = parseIconScale(buttons[0]);
            expect(centerScale).toBeGreaterThan(1.3);
            expect(neighborScale).toBeGreaterThan(1.05);
            expect(centerScale).toBeGreaterThan(neighborScale);
            expect(neighborScale).toBeGreaterThan(farScale);

            fireEvent.pointerLeave(moodsGroup);
            flushFrames(35);
            expect(moodsGroup).not.toHaveClass('is-magnifying');
            expect(buttons[2].style.transform).toBe('');
            expect(buttons[2].querySelector('svg')?.style.transform ?? '').toBe('');
        } finally {
            window.requestAnimationFrame = originalRAF;
            window.cancelAnimationFrame = originalCAF;
            Object.defineProperty(window, 'matchMedia', {
                configurable: true,
                writable: true,
                value: originalMatchMedia,
            });
        }
    });

    it('unlocks Wellness history using a passkey from the keypad', async () => {
        vi.spyOn(passkeys, 'supportsPasskeys').mockReturnValue(true);
        const unlock = vi.spyOn(passkeys, 'unlockWithPasskey').mockResolvedValue(true);
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([assessment(18)]);

        renderView({ has_passcode: true });
        fireEvent.click(screen.getByRole('button', { name: /Lịch sử/ }));
        const dialog = await screen.findByRole('dialog');
        const keypad = within(dialog).getByRole('group', { name: 'Bàn phím số' });
        fireEvent.click(within(keypad).getByRole('button', { name: 'Dùng passkey' }));

        expect(await screen.findByText(/Gần nhất: 18\/25/)).toBeInTheDocument();
        expect(unlock).toHaveBeenCalledWith(expect.any(AbortSignal));
    });

    it('clears check-in feedback, WHO-5 results, and open WHO-5 sheet when passcode transitions to locked', async () => {
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([]);
        vi.spyOn(apiClient, 'createMoodCheckin').mockResolvedValue({
            checkin: checkin({
                id: 'chk_lock_1',
                mood_level: 2,
                context_tag: 'Ở lớp',
                note: 'Hơi mệt',
                created_at: '2026-12-08T08:00:00Z',
            }),
            suggest_support: false,
        });

        const { rerender } = render(
            <WellnessView
                user={{ ...student, has_passcode: true }}
                passcodeUnlocked={true}
                onOpenCompanion={vi.fn()}
                onOpenReport={vi.fn()}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: /mức 2 trên 5/ }));
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cảm xúc' }));
        expect(await screen.findByText('Đã lưu: Không vui')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: /^Nhìn lại 2 tuần/ }));
        expect(screen.getByRole('dialog')).toBeInTheDocument();

        rerender(
            <WellnessView
                user={{ ...student, has_passcode: true }}
                passcodeUnlocked={false}
                onOpenCompanion={vi.fn()}
                onOpenReport={vi.fn()}
            />,
        );

        expect(screen.queryByText('Đã lưu: Không vui')).not.toBeInTheDocument();
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    });

    it('clears unsaved check-in note on lock and hide-while-locked without clearing it on unlock', async () => {
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([]);

        const { rerender } = render(
            <WellnessView
                user={{ ...student, has_passcode: true }}
                passcodeUnlocked={false}
                onOpenCompanion={vi.fn()}
                onOpenReport={vi.fn()}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: 'Không vui, mức 2 trên 5' }));
        const noteInput = screen.getByPlaceholderText('Ghi chú (tùy chọn)') as HTMLTextAreaElement;
        fireEvent.change(noteInput, { target: { value: 'Nhật ký nháp riêng tư' } });
        expect(noteInput.value).toBe('Nhật ký nháp riêng tư');

        rerender(
            <WellnessView
                user={{ ...student, has_passcode: true }}
                passcodeUnlocked={true}
                onOpenCompanion={vi.fn()}
                onOpenReport={vi.fn()}
            />,
        );
        expect((screen.getByPlaceholderText('Ghi chú (tùy chọn)') as HTMLTextAreaElement).value).toBe(
            'Nhật ký nháp riêng tư',
        );

        rerender(
            <WellnessView
                user={{ ...student, has_passcode: true }}
                passcodeUnlocked={false}
                onOpenCompanion={vi.fn()}
                onOpenReport={vi.fn()}
            />,
        );
        expect(screen.queryByPlaceholderText('Ghi chú (tùy chọn)')).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Không vui, mức 2 trên 5' }));
        const lockedNoteInput = screen.getByPlaceholderText('Ghi chú (tùy chọn)') as HTMLTextAreaElement;
        fireEvent.change(lockedNoteInput, { target: { value: 'Ghi chú khi ẩn tab' } });
        expect(lockedNoteInput.value).toBe('Ghi chú khi ẩn tab');

        Object.defineProperty(document, 'visibilityState', {
            configurable: true,
            value: 'hidden',
        });
        document.dispatchEvent(new Event('visibilitychange'));
        await waitFor(() => {
            expect(screen.queryByPlaceholderText('Ghi chú (tùy chọn)')).not.toBeInTheDocument();
        });
        Object.defineProperty(document, 'visibilityState', {
            configurable: true,
            value: 'visible',
        });
    });

    it('resets check-in inputs on manual lock without remounting WellnessView children subtree', async () => {
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([]);
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });

        renderView({ has_passcode: true });

        fireEvent.click(screen.getByRole('button', { name: /Lịch sử/ }));
        const dialog = await screen.findByRole('dialog');
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(dialog).getByRole('button', { name: digit }));
        }
        const lockButton = await screen.findByRole('button', { name: 'Khóa' });
        const who5ButtonBeforeLock = screen.getByRole('button', { name: /^Nhìn lại 2 tuần/ });

        fireEvent.click(screen.getByRole('button', { name: 'Không vui, mức 2 trên 5' }));
        fireEvent.change(screen.getByPlaceholderText('Ghi chú (tùy chọn)'), {
            target: { value: 'Bản nháp trước khi khóa' },
        });
        fireEvent.click(lockButton);

        expect(screen.queryByPlaceholderText('Ghi chú (tùy chọn)')).not.toBeInTheDocument();
        expect(screen.getByRole('button', { name: /^Nhìn lại 2 tuần/ })).toBe(who5ButtonBeforeLock);
    });

    it('keeps loaded mood check-ins visible when WHO-5 history fails to load', async () => {
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([
            checkin({
                id: 'chk_partial_1',
                mood_level: 4,
                context_tag: 'Ở lớp',
                note: 'Cảm thấy ổn hơn hôm qua',
                created_at: '2026-12-08T08:00:00Z',
            }),
        ]);
        vi.spyOn(apiClient, 'listWHO5').mockRejectedValue(
            new ApiError(503, 'server', 'Nhìn lại 2 tuần tạm thời gián đoạn'),
        );

        render(
            <WellnessView
                user={{ ...student, has_passcode: true }}
                passcodeUnlocked={true}
                onOpenCompanion={vi.fn()}
                onOpenReport={vi.fn()}
            />,
        );

        expect(await screen.findByText('Cảm thấy ổn hơn hôm qua')).toBeInTheDocument();
        expect(screen.getByRole('alert')).toHaveTextContent('Nhìn lại 2 tuần tạm thời gián đoạn');
        expect(screen.getByRole('button', { name: 'Thử lại' })).toBeInTheDocument();
    });
});
