import '@testing-library/jest-dom/vitest';
import { createHash } from 'node:crypto';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiClient, type TokenStorage } from '../../../shared/api/client';
import * as shieldReaction from '../../../shared/components/useNativeShieldReaction';
import type { CaseAttachment, CaseDetail, CaseItem, CaseMessage } from '../../../shared/types/api';
import { resolveSafeMediaMimeType, sha256Hex } from '../shared/evidenceHash';
import { ReportFlow } from './ReportFlow';
import { StudentCaseView } from '../cases/StudentCaseView';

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

function makeCase(overrides: Partial<CaseItem> = {}): CaseItem {
    return {
        id: 'cas_1',
        case_code: 'KB-2026-01',
        school_id: 'sch_1',
        reporter_anon_code: 'HS-09',
        is_witness: false,
        category: 'cyberbullying',
        imminent_danger: false,
        repeated: true,
        sleep_or_school_fear: true,
        lane: 'orange',
        status: 'new',
        escalated_to_school: false,
        flagged_unreliable: false,
        created_at: '2026-12-04T08:00:00Z',
        updated_at: '2026-12-04T08:00:00Z',
        ...overrides,
    };
}

function makeClient(fetchClient: typeof fetch): ApiClient {
    const storage = new MemoryStorage();
    storage.setItem('keben_web_session_token', 'tok_student');
    return new ApiClient({ fetch: fetchClient, storage });
}

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
});

describe('ReportFlow', () => {
    it.each([
        ['orange', 'cyberbullying', 'nod'],
        ['green', 'cyberbullying', 'nod'],
        ['red', 'cyberbullying', 'breathe'],
        ['orange', 'self_harm', 'breathe'],
    ] as const)('reacts to a successful %s / %s report with %s', async (lane, category, reaction) => {
        vi.useFakeTimers();
        vi.stubGlobal('matchMedia', (media: string) => ({
            matches: media === '(prefers-reduced-motion: no-preference)',
            addEventListener: vi.fn(),
            removeEventListener: vi.fn(),
        }));
        const play = vi.fn();
        const useReaction = shieldReaction.useNativeShieldReaction;
        vi.spyOn(shieldReaction, 'useNativeShieldReaction').mockImplementation((ref) => {
            const controls = useReaction(ref);
            return {
                ...controls,
                play(kind, options) {
                    play(kind);
                    controls.play(kind, options);
                },
            };
        });
        const client = makeClient(vi.fn());
        vi.spyOn(client, 'createStudentCase').mockResolvedValue(makeCase({ lane, category }));
        const { unmount } = render(
            <ReportFlow
                client={client}
                launch={{ initialCategory: category, isWitness: false, imminentDanger: false, description: '' }}
                onClose={vi.fn()}
                onCaseCreated={vi.fn()}
                onOpenCase={vi.fn()}
            />,
        );
        expect(play).not.toHaveBeenCalled();
        await act(async () => {
            fireEvent.click(screen.getByRole('button', { name: category === 'self_harm' ? 'Gửi báo khẩn' : 'Gửi báo cáo' }));
        });
        if (lane === 'green') {
            expect(screen.getByText('Đã lưu hồ sơ')).toBeInTheDocument();
            expect(screen.queryByText('Đã có người nhận được')).not.toBeInTheDocument();
        } else {
            expect(screen.getByText('Đã có người nhận được')).toBeInTheDocument();
        }
        expect(play.mock.calls).toEqual([[reaction]]);
        const artwork = document.querySelector<HTMLDivElement>('.shield-artwork')!;
        if (reaction === 'breathe') {
            expect(screen.getByText(/Hít thở chậm cùng Kề Bên/)).toBeInTheDocument();
            expect(artwork.classList.contains('shield-artwork--breathing')).toBe(true);
            expect(artwork.dataset.shieldReaction).toBe('breathe');
        } else {
            expect(artwork.dataset.shieldReaction).toBe('nod');
            expect(artwork.classList.contains('shield-artwork--breathing')).toBe(false);
        }
        unmount();
        expect(artwork.classList.contains('shield-artwork--breathing')).toBe(false);
        expect(artwork.dataset.shieldReaction).toBeUndefined();
    });

    it('updates live lane preview across steps and posts the expected CreateCaseRequest', async () => {
        let postedBody: Record<string, unknown> | null = null;
        const created = makeCase({ lane: 'orange' });
        const client = makeClient(
            vi.fn<typeof fetch>(async (_input, init) => {
                postedBody = JSON.parse(String(init?.body ?? '{}'));
                return new Response(JSON.stringify(created), {
                    status: 201,
                    headers: { 'Content-Type': 'application/json' },
                });
            }),
        );
        const onCaseCreated = vi.fn();
        const onOpenCase = vi.fn();

        render(
            <ReportFlow
                client={client}
                launch={{ isWitness: false, imminentDanger: false, description: '' }}
                onClose={vi.fn()}
                onCaseCreated={onCaseCreated}
                onOpenCase={onOpenCase}
            />,
        );

        const nextButton = screen.getByRole('button', { name: 'Tiếp tục' });
        expect(nextButton).toBeDisabled();

        const cyberTile = screen.getByRole('button', { name: /Bắt nạt trên mạng/ });
        fireEvent.click(cyberTile);
        expect(cyberTile).toHaveAttribute('aria-pressed', 'true');
        expect(nextButton).toBeEnabled();

        fireEvent.click(cyberTile);
        expect(cyberTile).toHaveAttribute('aria-pressed', 'false');
        expect(nextButton).toBeDisabled();

        fireEvent.click(cyberTile);
        expect(nextButton).toBeEnabled();
        fireEvent.click(nextButton);

        const laneStatus = screen.getByRole('status');
        expect(laneStatus).toHaveTextContent('Theo dõi');

        const repeatedGroup = screen.getByRole('group', { name: /Lặp lại nhiều ngày/ });
        fireEvent.click(within(repeatedGroup).getByRole('button', { name: 'Có' }));
        const fearGroup = screen.getByRole('group', { name: /Mất ngủ hoặc sợ đến trường/ });
        fireEvent.click(within(fearGroup).getByRole('button', { name: 'Có' }));

        expect(laneStatus).toHaveTextContent('Ưu tiên cao');

        fireEvent.click(screen.getByRole('button', { name: /Thêm chi tiết/ }));
        fireEvent.click(screen.getByRole('button', { name: 'Zalo' }));
        fireEvent.change(screen.getByLabelText('Mô tả'), { target: { value: 'Bị nói xấu trong nhóm lớp' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi báo cáo' }));

        await screen.findByText('Đã gửi báo cáo');
        expect(onCaseCreated).toHaveBeenCalledWith(created);
        expect(postedBody).toMatchObject({
            is_witness: false,
            category: 'cyberbullying',
            imminent_danger: false,
            repeated: true,
            sleep_or_school_fear: true,
            save_only: false,
            description: 'Bị nói xấu trong nhóm lớp',
            incident_location: 'Zalo',
        });

        fireEvent.click(screen.getByRole('button', { name: /Mở hồ sơ KB-2026-01/ }));
        expect(onOpenCase).toHaveBeenCalledWith(created);
    });

    it('shows the emergency intervention screen with tel:111 link when a red case is created', async () => {
        const redCase = makeCase({
            id: 'cas_red',
            case_code: 'KB-RED-01',
            category: 'physical_assault',
            imminent_danger: true,
            lane: 'red',
        });
        const client = makeClient(
            vi.fn<typeof fetch>(async () =>
                new Response(JSON.stringify(redCase), {
                    status: 201,
                    headers: { 'Content-Type': 'application/json' },
                }),
            ),
        );
        const onOpenCase = vi.fn();

        render(
            <ReportFlow
                client={client}
                launch={{ isWitness: false, imminentDanger: true, description: '' }}
                onClose={vi.fn()}
                onCaseCreated={vi.fn()}
                onOpenCase={onOpenCase}
            />,
        );

        expect(screen.getByText(/Chỉ gửi khi cần giúp ngay/)).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: /Bạo lực thể chất/ }));
        fireEvent.click(screen.getByRole('button', { name: 'Gửi báo khẩn' }));

        await screen.findByText('Đã gửi báo khẩn');
        const hotlineLink = screen.getByRole('link', { name: /Gọi 111/ });
        expect(hotlineLink).toHaveAttribute('href', 'tel:111');
        expect(screen.getByText('KB-RED-01')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: /Mở hồ sơ để nhắn tin/ }));
        expect(onOpenCase).toHaveBeenCalledWith(redCase);
    });

    it('sends metadata only (never multipart file bytes) for sensitive_media attachments', async () => {
        const redCase = makeCase({
            id: 'cas_sens',
            case_code: 'KB-SENS-01',
            category: 'sensitive_media',
            lane: 'red',
        });
        const attachment: CaseAttachment = {
            id: 'att_1',
            case_id: 'cas_sens',
            sha256_hash: 'a'.repeat(64),
            mime_type: 'image/png',
            metadata_note: '[Cảnh báo: ảnh/clip nhạy cảm dưới 18 tuổi]',
            sensitive_under_18: true,
            created_at: '2026-12-04T08:01:00Z',
        };

        const requests: { url: string; isFormData: boolean; body?: Record<string, unknown> }[] = [];
        const client = makeClient(
            vi.fn<typeof fetch>(async (input, init) => {
                const url = typeof input === 'string' ? input : input.toString();
                const isFormData = init?.body instanceof FormData;
                requests.push({
                    url,
                    isFormData,
                    body: !isFormData && typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
                });
                if (url === '/api/cases') {
                    return new Response(JSON.stringify(redCase), {
                        status: 201,
                        headers: { 'Content-Type': 'application/json' },
                    });
                }
                return new Response(JSON.stringify(attachment), {
                    status: 201,
                    headers: { 'Content-Type': 'application/json' },
                });
            }),
        );

        render(
            <ReportFlow
                client={client}
                launch={{ initialCategory: 'sensitive_media', isWitness: false, imminentDanger: true, description: '' }}
                onClose={vi.fn()}
                onCaseCreated={vi.fn()}
                onOpenCase={vi.fn()}
            />,
        );

        const fileInput = document.querySelector<HTMLInputElement>('input[type="file"]');
        expect(fileInput).not.toBeNull();
        const fakeFile = new File([new Uint8Array([1, 2, 3, 4])], 'proof.png', { type: 'image/png' });
        fireEvent.change(fileInput!, { target: { files: [fakeFile] } });

        await screen.findByRole('button', { name: 'Bỏ tệp' });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi báo khẩn' }));

        await screen.findByText('Đã gửi báo khẩn');
        const attRequest = requests.find((req) => req.url.endsWith('/attachments'));
        expect(attRequest).toBeDefined();
        expect(attRequest?.isFormData).toBe(false);
        expect(attRequest?.body?.sensitive_under_18).toBe(true);
        expect(String(attRequest?.body?.sha256_hash ?? '')).toHaveLength(64);
    });

    it('sends sensitive_media atomically when sensitive toggle is enabled on another category and blocks double submit', async () => {
        const redCase = makeCase({
            id: 'cas_sens_atomic',
            case_code: 'KB-RED-02',
            category: 'sensitive_media',
            lane: 'red',
        });
        let resolveCreate!: (response: Response) => void;
        let createCount = 0;
        let createBody: Record<string, unknown> | null = null;
        const client = makeClient(
            vi.fn<typeof fetch>(async (input, init) => {
                const url = typeof input === 'string' ? input : input.toString();
                if (url === '/api/cases') {
                    createCount += 1;
                    createBody = JSON.parse(String(init?.body ?? '{}'));
                    return new Promise<Response>((resolve) => {
                        resolveCreate = resolve;
                    });
                }
                return new Response(JSON.stringify({ message: 'upload failed' }), {
                    status: 500,
                    headers: { 'Content-Type': 'application/json' },
                });
            }),
        );

        render(
            <ReportFlow
                client={client}
                launch={{ initialCategory: 'cyberbullying', isWitness: false, imminentDanger: false, description: '' }}
                onClose={vi.fn()}
                onCaseCreated={vi.fn()}
                onOpenCase={vi.fn()}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: /Thêm chi tiết/ }));
        fireEvent.click(screen.getByRole('switch'));

        const fileInput = document.querySelector<HTMLInputElement>('input[type="file"]');
        expect(fileInput).not.toBeNull();
        const fakeFile = new File([new Uint8Array([5, 6, 7])], 'evidence.heic', { type: '' });
        fireEvent.change(fileInput!, { target: { files: [fakeFile] } });
        await screen.findByRole('button', { name: 'Bỏ tệp' });

        const submitButton = screen.getByRole('button', { name: 'Gửi báo khẩn' });
        fireEvent.click(submitButton);
        fireEvent.click(submitButton);
        expect(createCount).toBe(1);
        expect(createBody).toMatchObject({ category: 'sensitive_media' });

        resolveCreate(
            new Response(JSON.stringify(redCase), {
                status: 201,
                headers: { 'Content-Type': 'application/json' },
            }),
        );

        await screen.findByText('Đã gửi báo khẩn');
        expect(screen.getByRole('link', { name: /Gọi 111/ })).toHaveAttribute('href', 'tel:111');
        expect(screen.getByRole('status')).toHaveTextContent('Chưa gửi được tệp');
        expect(screen.queryByRole('button', { name: /bỏ qua tệp lỗi/ })).not.toBeInTheDocument();
    });

    it('rejects SVG uploads and never creates an object URL preview for image/svg+xml', async () => {
        const client = makeClient(vi.fn<typeof fetch>());
        const createObjectUrlSpy = vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:blocked');

        try {
            render(
                <ReportFlow
                    client={client}
                    launch={{ initialCategory: 'cyberbullying', isWitness: false, imminentDanger: true, description: '' }}
                    onClose={vi.fn()}
                    onCaseCreated={vi.fn()}
                    onOpenCase={vi.fn()}
                />,
            );

            const fileInput = document.querySelector<HTMLInputElement>('input[type="file"]');
            expect(fileInput).not.toBeNull();
            const svgFile = new File(['<svg xmlns="http://www.w3.org/2000/svg"></svg>'], 'evil.svg', {
                type: 'image/svg+xml',
            });
            fireEvent.change(fileInput!, { target: { files: [svgFile] } });

            expect(await screen.findByRole('alert')).toHaveTextContent('Chỉ hỗ trợ tệp ảnh');
            expect(createObjectUrlSpy).not.toHaveBeenCalled();
        } finally {
            createObjectUrlSpy.mockRestore();
        }
    });

    it('rejects oversized sensitive videos above 100 MB before reading file bytes', async () => {
        const client = makeClient(vi.fn<typeof fetch>());
        render(
            <ReportFlow
                client={client}
                launch={{ initialCategory: 'sensitive_media', isWitness: false, imminentDanger: true, description: '' }}
                onClose={vi.fn()}
                onCaseCreated={vi.fn()}
                onOpenCase={vi.fn()}
            />,
        );

        const fileInput = document.querySelector<HTMLInputElement>('input[type="file"]');
        expect(fileInput).not.toBeNull();
        const hugeVideo = new File(['x'], 'huge.mp4', { type: 'video/mp4' });
        const arrayBufferSpy = vi.fn();
        Object.defineProperty(hugeVideo, 'arrayBuffer', { value: arrayBufferSpy });
        const readAsArrayBufferSpy = vi.spyOn(FileReader.prototype, 'readAsArrayBuffer');
        Object.defineProperty(hugeVideo, 'size', { value: 101 * 1024 * 1024 });

        fireEvent.change(fileInput!, { target: { files: [hugeVideo] } });

        expect(await screen.findByRole('alert')).toHaveTextContent('100 MB');
        expect(arrayBufferSpy).not.toHaveBeenCalled();
        expect(readAsArrayBufferSpy).not.toHaveBeenCalled();
    });

    it('rejects future custom occurred_at timestamps before creating a case', async () => {
        const fetchMock = vi.fn<typeof fetch>();
        const client = makeClient(fetchMock);

        render(
            <ReportFlow
                client={client}
                launch={{ initialCategory: 'cyberbullying', isWitness: false, imminentDanger: true, description: '' }}
                onClose={vi.fn()}
                onCaseCreated={vi.fn()}
                onOpenCase={vi.fn()}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: 'Chọn giờ cụ thể' }));
        fireEvent.change(screen.getByLabelText('Ngày và giờ xảy ra'), {
            target: { value: '2099-01-01T10:00' },
        });

        const originalMatchMedia = window.matchMedia;
        const scrollIntoViewMock = vi.fn();
        const originalScrollIntoView = Element.prototype.scrollIntoView;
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
        Element.prototype.scrollIntoView = scrollIntoViewMock;

        try {
            fireEvent.click(screen.getByRole('button', { name: 'Gửi báo khẩn' }));

            expect(await screen.findByRole('alert')).toHaveTextContent('tương lai');
            expect(scrollIntoViewMock).toHaveBeenCalledWith({
                behavior: 'auto',
                block: 'nearest',
            });
            expect(fetchMock).not.toHaveBeenCalled();
        } finally {
            window.matchMedia = originalMatchMedia;
            Element.prototype.scrollIntoView = originalScrollIntoView;
        }
    });
});

describe('media helpers', () => {
    it('computes SHA-256 via pure-JS fallback when crypto.subtle is unavailable and normalizes safe media MIME types', async () => {
        expect(resolveSafeMediaMimeType({ name: 'IMG_1024.HEIC', type: '' })).toBe('image/heic');
        expect(resolveSafeMediaMimeType({ name: 'clip.mov', type: '' })).toBe('video/quicktime');
        expect(resolveSafeMediaMimeType({ name: 'photo.jpg', type: 'image/jpg' })).toBe('image/jpeg');
        expect(
            resolveSafeMediaMimeType({ name: 'photo.jpg', type: 'IMAGE/JPG; charset=binary' }),
        ).toBe('image/jpeg');
        expect(resolveSafeMediaMimeType({ name: 'anim.png', type: 'image/apng' })).toBe('image/png');
        expect(resolveSafeMediaMimeType({ name: 'live.heic', type: 'image/heic-sequence' })).toBe(
            'image/heic',
        );
        expect(resolveSafeMediaMimeType({ name: 'live.heif', type: 'image/heif-sequence' })).toBe(
            'image/heif',
        );
        expect(
            resolveSafeMediaMimeType({ name: 'clip.webm', type: 'video/webm; codecs=vp9,opus' }),
        ).toBe('video/webm');

        const originalSubtle = Object.getOwnPropertyDescriptor(crypto, 'subtle');
        Object.defineProperty(crypto, 'subtle', { configurable: true, value: undefined });
        try {
            const digest = await sha256Hex(new Blob(['abc']));
            expect(digest).toBe('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
        } finally {
            if (originalSubtle) {
                Object.defineProperty(crypto, 'subtle', originalSubtle);
            }
        }
    });
});

describe('StudentCaseView', () => {
    it('renders case detail, sends messages on Enter, and locks controls when closed', async () => {
        const initialDetail: CaseDetail = {
            case: makeCase({ status: 'in_progress', incident_location: 'Hành lang tầng 2' }),
            messages: [
                {
                    id: 'msg_1',
                    case_id: 'cas_1',
                    sender_role: 'counselor',
                    body: 'Cô đã nhận được thông tin, em yên tâm nhé.',
                    created_at: '2026-12-04T08:10:00Z',
                },
            ],
            attachments: [
                {
                    id: 'att_1',
                    case_id: 'cas_1',
                    sha256_hash: 'b'.repeat(64),
                    mime_type: 'image/png',
                    metadata_note: 'Ảnh chụp tin nhắn',
                    sensitive_under_18: false,
                    file_path: 'uploads/proof.png',
                    created_at: '2026-12-04T08:05:00Z',
                },
            ],
        };

        const sentReply: CaseMessage = {
            id: 'msg_2',
            case_id: 'cas_1',
            sender_role: 'student',
            body: 'Dạ em cảm ơn cô.',
            created_at: '2026-12-04T08:12:00Z',
        };
        let messagePosted = false;

        const client = makeClient(
            vi.fn<typeof fetch>(async (input, init) => {
                const url = typeof input === 'string' ? input : input.toString();
                if (url === '/api/cases/cas_1' && (!init?.method || init.method === 'GET')) {
                    const detailPayload: CaseDetail = messagePosted
                        ? { ...initialDetail, messages: [...initialDetail.messages, sentReply] }
                        : initialDetail;
                    return new Response(JSON.stringify(detailPayload), {
                        status: 200,
                        headers: { 'Content-Type': 'application/json' },
                    });
                }
                if (url === '/api/cases/cas_1/messages' && init?.method === 'POST') {
                    messagePosted = true;
                    return new Response(JSON.stringify(sentReply), {
                        status: 201,
                        headers: { 'Content-Type': 'application/json' },
                    });
                }
                return new Response(JSON.stringify({}), { status: 404 });
            }),
        );

        const onCaseUpdated = vi.fn();
        render(
            <StudentCaseView
                client={client}
                caseId="cas_1"
                onBack={vi.fn()}
                onCaseUpdated={onCaseUpdated}
            />,
        );

        await screen.findByText('Cô đã nhận được thông tin, em yên tâm nhé.');
        expect(screen.getByText('Hành lang tầng 2')).toBeInTheDocument();
        expect(screen.getByText('Đã lưu')).toBeInTheDocument();
        expect(onCaseUpdated).toHaveBeenCalledWith(initialDetail.case);

        const composer = screen.getByLabelText('Nhắn tư vấn viên');
        fireEvent.change(composer, { target: { value: 'Dạ em cảm ơn cô.' } });
        fireEvent.keyDown(composer, { key: 'Enter', code: 'Enter' });

        await screen.findByText('Dạ em cảm ơn cô.');
        expect(composer).toHaveValue('');

        cleanup();

        const closedDetail: CaseDetail = {
            ...initialDetail,
            case: makeCase({ status: 'closed', resolution_note: 'Đã hỗ trợ ổn định tâm lý.' }),
        };
        const closedClient = makeClient(
            vi.fn<typeof fetch>(async () =>
                new Response(JSON.stringify(closedDetail), {
                    status: 200,
                    headers: { 'Content-Type': 'application/json' },
                }),
            ),
        );
        render(
            <StudentCaseView
                client={closedClient}
                caseId="cas_1"
                onBack={vi.fn()}
                onCaseUpdated={vi.fn()}
            />,
        );

        await screen.findByText('Đã hỗ trợ ổn định tâm lý.');
        expect(screen.getByLabelText('Nhắn tư vấn viên')).toBeDisabled();
        expect(screen.queryByRole('button', { name: 'Mình muốn gặp trực tiếp' })).not.toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Đóng hồ sơ' })).not.toBeInTheDocument();
    });

    it('refreshes case lane immediately after sending a crisis message', async () => {
        const yellowCase = makeCase({ lane: 'yellow', status: 'accepted' });
        const escalatedRedCase = makeCase({
            lane: 'red',
            status: 'accepted',
            sla_due_at: '2026-12-04T08:30:00Z',
            updated_at: '2026-12-04T08:15:00Z',
        });
        const crisisMessage: CaseMessage = {
            id: 'msg_crisis',
            case_id: 'cas_1',
            sender_role: 'student',
            body: 'Em đang rất nguy hiểm lúc này',
            created_at: '2026-12-04T08:15:00Z',
        };
        let escalated = false;

        const client = makeClient(
            vi.fn<typeof fetch>(async (input, init) => {
                const url = typeof input === 'string' ? input : input.toString();
                if (url === '/api/cases/cas_1' && (!init?.method || init.method === 'GET')) {
                    const detailPayload: CaseDetail = escalated
                        ? { case: escalatedRedCase, messages: [crisisMessage], attachments: [] }
                        : { case: yellowCase, messages: [], attachments: [] };
                    return new Response(JSON.stringify(detailPayload), {
                        status: 200,
                        headers: { 'Content-Type': 'application/json' },
                    });
                }
                if (url === '/api/cases/cas_1/messages' && init?.method === 'POST') {
                    escalated = true;
                    return new Response(JSON.stringify(crisisMessage), {
                        status: 201,
                        headers: { 'Content-Type': 'application/json' },
                    });
                }
                return new Response(JSON.stringify({}), { status: 404 });
            }),
        );

        const onCaseUpdated = vi.fn();
        render(
            <StudentCaseView
                client={client}
                caseId="cas_1"
                onBack={vi.fn()}
                onCaseUpdated={onCaseUpdated}
            />,
        );

        await screen.findByLabelText('Nhắn tư vấn viên');
        expect(screen.queryByRole('link', { name: /Gọi 111/ })).not.toBeInTheDocument();

        const composer = screen.getByLabelText('Nhắn tư vấn viên');
        fireEvent.change(composer, { target: { value: 'Em đang rất nguy hiểm lúc này' } });
        fireEvent.keyDown(composer, { key: 'Enter', code: 'Enter' });

        const hotline = await screen.findByRole('link', { name: /Gọi 111/ });
        expect(hotline).toHaveAttribute('href', 'tel:111');
        await waitFor(() => {
            expect(onCaseUpdated).toHaveBeenCalledWith(escalatedRedCase);
        });
    });

    it('allows the student to confirm and close an open case', async () => {
        const openDetail: CaseDetail = {
            case: makeCase({ status: 'in_progress' }),
            messages: [],
            attachments: [],
        };
        const closedCase = makeCase({
            status: 'closed',
            resolution_note: 'Sự việc đã ổn hơn.',
            closed_at: '2026-12-04T09:00:00Z',
        });
        let closeBody: Record<string, unknown> | null = null;

        const client = makeClient(
            vi.fn<typeof fetch>(async (input, init) => {
                const url = typeof input === 'string' ? input : input.toString();
                if (url === '/api/cases/cas_1' && (!init?.method || init.method === 'GET')) {
                    return new Response(JSON.stringify(openDetail), {
                        status: 200,
                        headers: { 'Content-Type': 'application/json' },
                    });
                }
                if (url === '/api/cases/cas_1/close' && init?.method === 'POST') {
                    closeBody = JSON.parse(String(init.body ?? '{}'));
                    return new Response(JSON.stringify(closedCase), {
                        status: 200,
                        headers: { 'Content-Type': 'application/json' },
                    });
                }
                return new Response(JSON.stringify({}), { status: 404 });
            }),
        );

        const onCaseUpdated = vi.fn();
        render(
            <StudentCaseView
                client={client}
                caseId="cas_1"
                onBack={vi.fn()}
                onCaseUpdated={onCaseUpdated}
            />,
        );

        const closeButton = await screen.findByRole('button', { name: 'Đóng hồ sơ' });
        fireEvent.click(closeButton);

        const dialog = screen.getByRole('dialog');
        fireEvent.change(within(dialog).getByLabelText('Ghi chú đóng hồ sơ'), {
            target: { value: '  Sự việc đã ổn hơn.  ' },
        });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Đóng hồ sơ' }));

        await screen.findByText('Sự việc đã ổn hơn.');
        expect(closeBody).toEqual({ note: 'Sự việc đã ổn hơn.' });
        expect(onCaseUpdated).toHaveBeenCalledWith(closedCase);
        expect(screen.getByLabelText('Nhắn tư vấn viên')).toBeDisabled();
        expect(screen.queryByRole('button', { name: 'Đóng hồ sơ' })).not.toBeInTheDocument();
    });

    it('disables message sending until initial detail loads and surfaces clipboard copy error', async () => {
        let resolveDetail!: (response: Response) => void;
        const postSpy = vi.fn();
        const detailPayload: CaseDetail = {
            case: makeCase({ status: 'in_progress' }),
            messages: [],
            attachments: [
                {
                    id: 'att_copy',
                    case_id: 'cas_1',
                    sha256_hash: 'c'.repeat(64),
                    mime_type: 'image/png',
                    created_at: '2026-12-04T08:05:00Z',
                },
            ],
        };
        const client = makeClient(
            vi.fn<typeof fetch>(async (input, init) => {
                const url = typeof input === 'string' ? input : input.toString();
                if (url === '/api/cases/cas_1' && (!init?.method || init.method === 'GET')) {
                    return new Promise<Response>((resolve) => {
                        resolveDetail = resolve;
                    });
                }
                postSpy(url);
                return new Response(JSON.stringify({}), { status: 201 });
            }),
        );

        const originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
        Object.defineProperty(navigator, 'clipboard', {
            configurable: true,
            value: { writeText: vi.fn().mockRejectedValue(new Error('denied')) },
        });

        try {
            render(
                <StudentCaseView
                    client={client}
                    caseId="cas_1"
                    initialCase={detailPayload.case}
                    onBack={vi.fn()}
                    onCaseUpdated={vi.fn()}
                />,
            );

            const composer = screen.getByLabelText('Nhắn tư vấn viên');
            fireEvent.change(composer, { target: { value: 'Tin nhắn sớm' } });
            expect(screen.getByRole('button', { name: 'Gửi tin nhắn' })).toBeDisabled();
            expect(screen.getByRole('button', { name: 'Mình muốn gặp trực tiếp' })).toBeDisabled();
            expect(postSpy).not.toHaveBeenCalled();

            resolveDetail(
                new Response(JSON.stringify(detailPayload), {
                    status: 200,
                    headers: { 'Content-Type': 'application/json' },
                }),
            );

            await waitFor(() => {
                expect(screen.getByRole('button', { name: 'Gửi tin nhắn' })).toBeEnabled();
            });
            expect(screen.queryByText(/SHA-256:/)).not.toBeInTheDocument();
            expect(screen.queryByRole('button', { name: 'Chép mã' })).not.toBeInTheDocument();
        } finally {
            if (originalClipboard) {
                Object.defineProperty(navigator, 'clipboard', originalClipboard);
            } else {
                Reflect.deleteProperty(navigator, 'clipboard');
            }
        }
    });

    it('allows the student to reopen a closed case via Chuyện vẫn tiếp diễn and restores chat and evidence', async () => {
        const closedDetail: CaseDetail = {
            case: makeCase({
                status: 'closed',
                lane: 'yellow',
                resolution_note: 'Đã hỗ trợ ổn định tâm lý.',
                closed_at: '2026-12-04T09:00:00Z',
            }),
            messages: [],
            attachments: [],
        };
        const reopenedCase = makeCase({
            status: 'in_progress',
            lane: 'red',
            repeated: true,
            imminent_danger: true,
            resolution_note: '',
            closed_at: '',
            updated_at: '2026-12-04T10:00:00Z',
        });
        const reopenMsg: CaseMessage = {
            id: 'msg_reopen',
            case_id: 'cas_1',
            sender_role: 'student',
            body: 'Nhóm đó lại đứng trước cổng trường.',
            created_at: '2026-12-04T10:00:00Z',
        };
        const reopenedDetail: CaseDetail = {
            case: reopenedCase,
            messages: [reopenMsg],
            attachments: [],
        };
        let reopenBody: Record<string, unknown> | null = null;

        const client = makeClient(
            vi.fn<typeof fetch>(async (input, init) => {
                const url = typeof input === 'string' ? input : input.toString();
                if (url === '/api/cases/cas_1' && (!init?.method || init.method === 'GET')) {
                    return new Response(JSON.stringify(closedDetail), {
                        status: 200,
                        headers: { 'Content-Type': 'application/json' },
                    });
                }
                if (url === '/api/cases/cas_1/reopen' && init?.method === 'POST') {
                    reopenBody = JSON.parse(String(init.body ?? '{}'));
                    return new Response(JSON.stringify(reopenedDetail), {
                        status: 200,
                        headers: { 'Content-Type': 'application/json' },
                    });
                }
                return new Response(JSON.stringify({}), { status: 404 });
            }),
        );

        const onCaseUpdated = vi.fn();
        render(
            <StudentCaseView
                client={client}
                caseId="cas_1"
                onBack={vi.fn()}
                onCaseUpdated={onCaseUpdated}
            />,
        );

        await screen.findByText('Đã hỗ trợ ổn định tâm lý.');
        expect(screen.getByText('Hồ sơ đã đóng, không thêm được tệp.')).toBeInTheDocument();
        expect(screen.getByLabelText('Nhắn tư vấn viên')).toBeDisabled();

        const reopenTrigger = screen.getByRole('button', { name: 'Chuyện vẫn tiếp diễn' });
        fireEvent.click(reopenTrigger);

        const dialog = screen.getByRole('dialog', { name: 'Chuyện vẫn tiếp diễn?' });
        fireEvent.click(within(dialog).getByRole('switch'));
        fireEvent.change(within(dialog).getByLabelText('Mô tả sự việc tiếp diễn'), {
            target: { value: '  Nhóm đó lại đứng trước cổng trường.  ' },
        });
        fireEvent.click(within(dialog).getByRole('button', { name: 'Mở lại hồ sơ' }));

        await waitFor(() => {
            expect(onCaseUpdated).toHaveBeenCalledWith(reopenedCase);
        });
        expect(reopenBody).toEqual({
            note: 'Nhóm đó lại đứng trước cổng trường.',
            imminent_danger: true,
        });
        expect(screen.getByLabelText('Nhắn tư vấn viên')).toBeEnabled();
        expect(screen.queryByRole('button', { name: 'Chuyện vẫn tiếp diễn' })).not.toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Đóng hồ sơ' })).toBeInTheDocument();
        expect(screen.queryByText('Hồ sơ đã đóng, không thêm được tệp.')).not.toBeInTheDocument();
        expect(screen.getByText('Nhóm đó lại đứng trước cổng trường.')).toBeInTheDocument();
        const hotline = await screen.findByRole('link', { name: /Gọi 111/ });
        expect(hotline).toHaveAttribute('href', 'tel:111');
    });

    it('does not abort initial case load when mounted with non-zero caseSyncNonce and shows error recovery UI', async () => {
        const loadedDetail: CaseDetail = {
            case: makeCase({ case_code: 'KB-2026-RECOVERY' }),
            messages: [],
            attachments: [],
        };
        let attempt = 0;
        const signals: Array<AbortSignal | null | undefined> = [];
        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (url === '/api/cases/cas_1') {
                attempt += 1;
                signals.push(init?.signal);
                if (attempt === 1) {
                    return new Response(JSON.stringify({ error: 'Máy chủ tạm bận.' }), {
                        status: 503,
                        headers: { 'Content-Type': 'application/json' },
                    });
                }
                return new Response(JSON.stringify(loadedDetail), {
                    status: 200,
                    headers: { 'Content-Type': 'application/json' },
                });
            }
            return new Response(JSON.stringify({}), { status: 404 });
        });
        const onBack = vi.fn();

        render(
            <StudentCaseView
                client={makeClient(fetchMock)}
                caseId="cas_1"
                caseSyncNonce={4}
                onBack={onBack}
                onCaseUpdated={vi.fn()}
            />,
        );

        expect(await screen.findByRole('heading', { name: 'Không tải được hồ sơ' })).toBeInTheDocument();
        expect(fetchMock).toHaveBeenCalledTimes(1);
        expect(signals[0]?.aborted).toBe(false);

        fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
        expect(await screen.findByRole('heading', { name: 'KB-2026-RECOVERY' })).toBeInTheDocument();
        expect(fetchMock).toHaveBeenCalledTimes(2);
    });

    it('streams SHA-256 across 1 MiB blob slices without allocating the full buffer and honors AbortSignal', async () => {
        const totalSize = 2_500_000;
        const payload = new Uint8Array(totalSize);
        payload.fill(0x61);
        const expectedHex = createHash('sha256').update(payload).digest('hex');

        const sliceSpy = vi.fn((start = 0, end = totalSize) => {
            const chunk = payload.subarray(start, end);
            return {
                size: chunk.byteLength,
                arrayBuffer: async () =>
                    chunk.buffer.slice(chunk.byteOffset, chunk.byteOffset + chunk.byteLength),
            } as unknown as Blob;
        });
        const fullArrayBufferSpy = vi.fn(async () => {
            throw new Error('should not allocate full blob arrayBuffer');
        });
        const streamingBlob = {
            size: totalSize,
            slice: sliceSpy,
            arrayBuffer: fullArrayBufferSpy,
        } as unknown as Blob;

        const originalSubtle = Object.getOwnPropertyDescriptor(crypto, 'subtle');
        const originalWorker = Object.getOwnPropertyDescriptor(globalThis, 'Worker');
        Object.defineProperty(crypto, 'subtle', { configurable: true, value: undefined });
        Object.defineProperty(globalThis, 'Worker', { configurable: true, value: undefined });

        try {
            const digest = await sha256Hex(streamingBlob);
            expect(digest).toBe(expectedHex);
            expect(fullArrayBufferSpy).not.toHaveBeenCalled();
            expect(sliceSpy).toHaveBeenCalledTimes(3);

            const abortController = new AbortController();
            const abortableBlob = {
                size: totalSize,
                slice: vi.fn((start = 0, end = totalSize) => {
                    if (start > 0) {
                        abortController.abort();
                    }
                    const chunk = payload.subarray(start, end);
                    return {
                        size: chunk.byteLength,
                        arrayBuffer: async () =>
                            chunk.buffer.slice(chunk.byteOffset, chunk.byteOffset + chunk.byteLength),
                    } as unknown as Blob;
                }),
                arrayBuffer: fullArrayBufferSpy,
            } as unknown as Blob;

            await expect(sha256Hex(abortableBlob, abortController.signal)).rejects.toMatchObject({
                name: 'AbortError',
            });
        } finally {
            if (originalSubtle) {
                Object.defineProperty(crypto, 'subtle', originalSubtle);
            }
            if (originalWorker) {
                Object.defineProperty(globalThis, 'Worker', originalWorker);
            } else {
                Reflect.deleteProperty(globalThis, 'Worker');
            }
        }
    });
});
