import {
    Fragment,
    memo,
    useCallback,
    useEffect,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
    type FormEvent,
    type KeyboardEvent,
} from 'react';
import {
    AlertCircle,
    AlertTriangle,
    ArrowDown,
    ArrowLeft,
    Check,
    CheckCircle2,
    ClipboardCheck,
    FileWarning,
    Lock,
    MessageSquare,
    Moon,
    RefreshCw,
    Repeat,
    RotateCcw,
    Send,
    ShieldAlert,
    UserCheck,
    Users,
} from 'lucide-react';
import { ApiClient, ApiError } from '../../../shared/api/client';
import { prefersReducedMotion } from '../../../shared/motion';
import { useStickToBottom } from '../../../shared/useStickToBottom';
import { isImeComposing, syncTextareaHeight } from '../../../shared/ux';
import { playNotificationSound } from '../../../shared/notifications/sound';
import {
    ALLOWED_CASE_TRANSITIONS,
    CASE_LANE_LABELS,
    CASE_LANE_ORDER,
    CASE_STATUS_LABELS,
    formatDateTimeVI,
    formatShortDateVI,
    getCaseCategoryLabel,
    getUserRoleLabel,
    resolveSchoolName,
    type CaseAttachment,
    type CaseDetail,
    type CaseItem,
    type CaseLane,
    type CaseMessage,
    type CaseStatus,
    type CounselorCasePatch,
    type School,
    type UserProfile,
} from '../../../shared/types/api';
import { LaneBadge } from '../../../shared/components/LaneBadge';
import { CopyButton } from '../../../shared/components/ui/CopyButton';
import { Skeleton } from '../../../shared/components/ui/Skeleton';
import { formatCooldownErrorMessage, useRetryCooldown } from '../useRetryCooldown';
import { CaseSlaBadge, type SlaClockStore } from './slaClock';
import { isNarrowWorkbenchViewport, type QueueSummary } from './caseWorkbenchShared';
import './CaseDetailPanel.css';
import './CaseChat.css';

export { isNarrowWorkbenchViewport, type QueueSummary };

interface RestorativeStep {
    id: string;
    title: string;
    guidance: string;
}

const MAX_LANE_REASON_LENGTH = 1000;
const MAX_RESOLUTION_NOTE_LENGTH = 4000;
const MAX_CHAT_MESSAGE_LENGTH = 4000;

const CHAT_QUICK_REPLIES: ReadonlyArray<{ label: string; text: string }> = [
    {
        label: 'Xác nhận tiếp nhận',
        text: 'Thầy/cô đã nhận báo cáo và đang xử lý.',
    },
    {
        label: 'Hỏi tình trạng an toàn',
        text: 'Em đang ở nơi an toàn chứ? Nhắn thêm địa điểm hoặc giờ xảy ra nếu được nhé.',
    },
    {
        label: 'Mời gặp trực tiếp',
        text: 'Nếu muốn gặp trao đổi riêng, em nhắn khung giờ tiện nhé.',
    },
];

export const RESTORATIVE_WORKFLOW_STEPS: readonly RestorativeStep[] = [
    {
        id: 'meet_harmed',
        title: 'Gặp bạn bị hại',
        guidance: 'Lắng nghe, trấn an và chốt cách bảo vệ ngay.',
    },
    {
        id: 'meet_initiator',
        title: 'Gặp bạn gây hại',
        guidance: 'Trao đổi riêng, không dán nhãn, làm rõ tác động.',
    },
    {
        id: 'restorative_mediation',
        title: 'Hòa giải phục hồi',
        guidance: 'Thống nhất ranh giới và cách sửa sai khi hai bên sẵn sàng.',
    },
    {
        id: 'followup_2_weeks',
        title: 'Theo dõi sau 2 tuần',
        guidance: 'Hỏi lại mức độ an toàn, giấc ngủ và xem có tái diễn không.',
    },
];

export interface CaseDetailPanelProps {
    user: UserProfile;
    selectedCaseId: string | null;
    detail: CaseDetail | null;
    loading: boolean;
    error: string | null;
    schoolsById: Map<string, School>;
    slaClock: SlaClockStore;
    queueSummary?: QueueSummary;
    onOpenTopCase?: (caseId: string) => void;
    initialChatDraft?: string;
    onChatDraftChange?: (caseId: string, value: string, expectedDraft?: string) => void;
    restorativeSteps: Record<string, boolean>;
    isRestorativeSessionPersisted?: boolean;
    onToggleRestorativeStep: (caseId: string, stepId: string) => void;
    onRetry: () => void;
    onBack: () => void;
    onCaseUpdated: (updated: CaseItem) => void;
    onCaseMessageSent?: (caseId: string, message: CaseMessage) => void;
    onCaseMutationStart?: (caseId: string) => void;
    onMutationError?: (caseId: string, caseCode: string, message: string) => void;
    onDetailUpdated: (updater: (prev: CaseDetail | null) => CaseDetail | null) => void;
    client: ApiClient;
}

function getMessageRoleLabel(role: string): string {
    switch (role) {
        case 'student':
            return 'Học sinh';
        case 'counselor':
            return 'Tư vấn viên';
        case 'school_staff':
            return 'Nhà trường';
        default:
            return getUserRoleLabel(role);
    }
}

function isReloadRecommendedError(err: unknown): boolean {
    return (
        err instanceof ApiError &&
        (err.status === 409 ||
            (err.status === 400 && err.serverMessage.toLowerCase().includes('transition')))
    );
}

function formatSchoolDuration(minutes: number): string {
    if (minutes <= 0) {
        return '';
    }
    if (minutes < 60) {
        return `${minutes} phút`;
    }
    const hours = Math.floor(minutes / 60);
    const rem = minutes % 60;
    if (rem === 0) {
        return `${hours} giờ`;
    }
    return `${hours} giờ ${rem} phút`;
}

function resolveSchoolLaneSLAHint(lane: CaseLane, school?: School): string | undefined {
    if (!school) {
        return undefined;
    }
    if (lane === 'orange' && school.sla_orange_mins > 0) {
        return `Trong ${formatSchoolDuration(school.sla_orange_mins)}`;
    }
    if (lane === 'yellow' && school.sla_yellow_mins > 0) {
        return `Trong ${formatSchoolDuration(school.sla_yellow_mins)}`;
    }
    return undefined;
}

function extractFileDisplayName(filePath?: string): string {
    const trimmed = filePath?.trim() ?? '';
    if (!trimmed) {
        return 'Tệp đính kèm';
    }
    const segments = trimmed.split(/[\\/]/).filter(Boolean);
    return segments[segments.length - 1] ?? 'Tệp đính kèm';
}

function getCalendarDayKey(iso?: string): string {
    if (!iso) {
        return '';
    }
    const date = new Date(iso);
    if (Number.isNaN(date.getTime())) {
        return '';
    }
    return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`;
}

function formatOccurredAt(occurredAt?: string): string {
    const raw = occurredAt?.trim();
    if (!raw) {
        return 'Chưa ghi thời gian';
    }
    return /^\d{4}-\d{2}-\d{2}$/.test(raw)
        ? formatShortDateVI(raw)
        : formatDateTimeVI(raw);
}

function CaseLifecycleStepper({ status }: { status: CaseStatus }) {
    const steps: readonly CaseStatus[] =
        status === 'pending_verification'
            ? ['new', 'accepted', 'in_progress', 'pending_verification', 'closed']
            : ['new', 'accepted', 'in_progress', 'closed'];
    const currentIndex = Math.max(0, steps.indexOf(status));

    return (
        <ol className="case-stepper" aria-label="Tiến độ xử lý">
            {steps.map((step, index) => {
                const isDone = index < currentIndex || (status === 'closed' && index === currentIndex);
                const isCurrent = index === currentIndex && status !== 'closed';
                const isActiveStep = index === currentIndex;
                return (
                    <li
                        key={step}
                        aria-current={isActiveStep ? 'step' : undefined}
                        className={`case-stepper-step${isDone ? ' case-stepper-step--done' : ''}${isCurrent ? ' case-stepper-step--current' : ''}`}
                    >
                        <span className="case-stepper-dot" aria-hidden="true">
                            {isDone ? <Check size={10} strokeWidth={3} /> : index + 1}
                        </span>
                        <span className="case-stepper-label">
                            {CASE_STATUS_LABELS[step]}
                            {isActiveStep ? (
                                <span className="sr-only"> (hiện tại)</span>
                            ) : isDone ? (
                                <span className="sr-only"> (đã hoàn thành)</span>
                            ) : null}
                        </span>
                    </li>
                );
            })}
        </ol>
    );
}

interface CaseChatSectionProps {
    caseId: string;
    caseCode: string;
    messages: CaseMessage[];
    currentUserRole: UserProfile['role'];
    isCounselor: boolean;
    isReadOnlyAdmin: boolean;
    isClosed: boolean;
    initialDraft: string;
    onDraftChange?: (caseId: string, value: string, expectedDraft?: string) => void;
    client: ApiClient;
    onReloadCase: () => void;
    onCaseMessageSent?: (caseId: string, message: CaseMessage) => void;
    onCaseMutationStart?: (caseId: string) => void;
    onMutationError?: (caseId: string, caseCode: string, message: string) => void;
    onDetailUpdated: (updater: (prev: CaseDetail | null) => CaseDetail | null) => void;
}

const CaseChatBubble = memo(function CaseChatBubble({
    message,
    currentUserRole,
}: {
    message: CaseMessage;
    currentUserRole: UserProfile['role'];
}) {
    const isStudent = message.sender_role === 'student';
    const isSchoolStaff = message.sender_role === 'school_staff';
    const isSelf = !isStudent && message.sender_role === currentUserRole;
    return (
        <article
            className={`chat-bubble ${
                isStudent
                    ? 'chat-bubble--student'
                    : isSchoolStaff
                        ? 'chat-bubble--responder chat-bubble--school'
                        : 'chat-bubble--responder'
            }`}
        >
            <div className="chat-bubble-meta">
                <span className="chat-role-group">
                    <span className="chat-role-label">
                        {getMessageRoleLabel(message.sender_role)}
                    </span>
                    {isSelf ? <span className="chat-self-tag">Bạn</span> : null}
                </span>
                <time dateTime={message.created_at} className="font-tabular chat-time">
                    {formatDateTimeVI(message.created_at)}
                </time>
            </div>
            <p className="chat-bubble-body">{message.body}</p>
        </article>
    );
});

interface CaseChatComposerProps {
    caseId: string;
    caseCode: string;
    initialDraft: string;
    onDraftChange?: (caseId: string, value: string, expectedDraft?: string) => void;
    isCounselor: boolean;
    isClosed: boolean;
    client: ApiClient;
    onReloadCase: () => void;
    onCaseMessageSent?: (caseId: string, message: CaseMessage) => void;
    onCaseMutationStart?: (caseId: string) => void;
    onMutationError?: (caseId: string, caseCode: string, message: string) => void;
    onDetailUpdated: (updater: (prev: CaseDetail | null) => CaseDetail | null) => void;
}

const CaseChatComposer = memo(function CaseChatComposer({
    caseId,
    caseCode,
    initialDraft,
    onDraftChange,
    isCounselor,
    isClosed,
    client,
    onReloadCase,
    onCaseMessageSent,
    onCaseMutationStart,
    onMutationError,
    onDetailUpdated,
}: CaseChatComposerProps) {
    const [chatBody, setChatBody] = useState(initialDraft);
    const [sendingChat, setSendingChat] = useState(false);
    const [chatError, setChatError] = useState<string | null>(null);
    const [chatReloadRecommended, setChatReloadRecommended] = useState(false);
    const cooldown = useRetryCooldown();
    const textareaRef = useRef<HTMLTextAreaElement | null>(null);
    const sendingChatRef = useRef(false);
    const isMountedRef = useRef(true);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
        };
    }, []);

    useEffect(() => {
        syncTextareaHeight(textareaRef.current, 148);
    }, [chatBody]);

    const updateDraft = useCallback(
        (nextValue: string) => {
            setChatBody(nextValue);
            onDraftChange?.(caseId, nextValue);
        },
        [caseId, onDraftChange],
    );

    const submitChatMessage = async () => {
        if (isClosed || sendingChatRef.current || sendingChat || cooldown.isCoolingDown) {
            return;
        }

        const trimmed = chatBody.trim();
        if (!trimmed) {
            setChatReloadRecommended(false);
            setChatError('Nhập nội dung tin nhắn.');
            return;
        }
        if (trimmed.length > MAX_CHAT_MESSAGE_LENGTH && [...trimmed].length > MAX_CHAT_MESSAGE_LENGTH) {
            setChatReloadRecommended(false);
            setChatError('Tin nhắn tối đa 4.000 ký tự.');
            return;
        }

        const submittedDraft = chatBody;
        sendingChatRef.current = true;
        onCaseMutationStart?.(caseId);
        setSendingChat(true);
        setChatError(null);
        setChatReloadRecommended(false);

        try {
            const createdMessage: CaseMessage = isCounselor
                ? await client.sendCounselorMessage(caseId, trimmed)
                : await client.sendSchoolMessage(caseId, trimmed);
            onCaseMessageSent?.(caseId, createdMessage);
            onDetailUpdated((prev) => {
                if (!prev || prev.case.id !== caseId) {
                    return prev;
                }
                if (prev.messages.some((msg) => msg.id === createdMessage.id)) {
                    return prev;
                }
                return {
                    ...prev,
                    case: {
                        ...prev.case,
                        updated_at: createdMessage.created_at || prev.case.updated_at,
                    },
                    messages: [...prev.messages, createdMessage],
                };
            });
            if (!isMountedRef.current) {
                onDraftChange?.(caseId, '', submittedDraft);
                return;
            }
            updateDraft('');
            playNotificationSound('send');
            textareaRef.current?.focus();
        } catch (err) {
            const isTransitionError =
                err instanceof ApiError &&
                err.status === 400 &&
                err.serverMessage.toLowerCase().includes('transition');
            const message = isTransitionError
                ? 'Vụ việc đã đóng, không thể gửi thêm tin nhắn.'
                : err instanceof ApiError
                    ? err.message
                    : 'Không gửi được tin nhắn. Thử lại.';
            if (!isMountedRef.current) {
                onMutationError?.(caseId, caseCode, message);
                return;
            }
            cooldown.startCooldownFromError(err);
            setChatReloadRecommended(isReloadRecommendedError(err));
            setChatError(message);
        } finally {
            sendingChatRef.current = false;
            if (isMountedRef.current) {
                setSendingChat(false);
            }
        }
    };

    const handleSendMessage = (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        void submitChatMessage();
    };

    const handleChatKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
        if (isImeComposing(event)) {
            return;
        }
        if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
            event.preventDefault();
            if (!event.repeat && !cooldown.isCoolingDown) {
                void submitChatMessage();
            }
        }
    };

    const handleReload = () => {
        setChatError(null);
        setChatReloadRecommended(false);
        onReloadCase();
    };

    const charCount = chatBody.length >= 3200 ? [...chatBody].length : chatBody.length;
    const displayedChatError = chatError
        ? formatCooldownErrorMessage(chatError, cooldown.remainingSeconds)
        : cooldown.isCoolingDown
            ? `Thao tác quá nhanh. Thử lại sau ${cooldown.remainingSeconds} giây.`
            : null;

    return (
        <>
            {displayedChatError ? (
                <div className="alert alert-danger alert-spacer-sm" role="alert">
                    <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                    <div className="alert-body">
                        <div>{displayedChatError}</div>
                        {chatReloadRecommended ? (
                            <button
                                type="button"
                                className="btn btn-sm alert-action-btn"
                                onClick={handleReload}
                            >
                                Tải lại
                            </button>
                        ) : !isClosed && chatBody.trim() !== '' ? (
                            <button
                                type="button"
                                className="btn btn-sm alert-action-btn"
                                disabled={sendingChat || cooldown.isCoolingDown}
                                onClick={() => void submitChatMessage()}
                            >
                                {cooldown.isCoolingDown
                                    ? `Thử gửi lại (${cooldown.remainingSeconds}s)`
                                    : 'Thử gửi lại'}
                            </button>
                        ) : null}
                    </div>
                </div>
            ) : null}

            <form className="chat-composer" onSubmit={handleSendMessage} noValidate>
                {!isClosed ? (
                    <div className="chat-quick-replies" role="group" aria-label="Mẫu tin nhắn nhanh">
                        {CHAT_QUICK_REPLIES.map((template) => (
                            <button
                                key={template.label}
                                type="button"
                                className="quick-reply-chip"
                                disabled={sendingChat}
                                onClick={() => {
                                    const nextValue = chatBody.trim()
                                        ? `${chatBody.trimEnd()}\n${template.text}`
                                        : template.text;
                                    updateDraft(nextValue);
                                    if (chatError && !cooldown.isCoolingDown) {
                                        setChatError(null);
                                        setChatReloadRecommended(false);
                                    }
                                    textareaRef.current?.focus();
                                }}
                            >
                                {template.label}
                            </button>
                        ))}
                    </div>
                ) : null}

                <div className="field">
                    <label htmlFor="case-chat-input" className="sr-only">
                        Nhắn tin cho học sinh
                    </label>
                    <textarea
                        ref={textareaRef}
                        id="case-chat-input"
                        className="textarea"
                        rows={2}
                        maxLength={MAX_CHAT_MESSAGE_LENGTH}
                        placeholder={
                            isClosed
                                ? 'Vụ việc đã đóng.'
                                : 'Nhập tin nhắn cho học sinh…'
                        }
                        value={chatBody}
                        disabled={isClosed}
                        readOnly={sendingChat}
                        onKeyDown={handleChatKeyDown}
                        onChange={(event) => {
                            if (sendingChat) {
                                return;
                            }
                            updateDraft(event.target.value);
                            if (chatError && !cooldown.isCoolingDown) {
                                setChatError(null);
                                setChatReloadRecommended(false);
                            }
                        }}
                    />
                    {charCount >= 3200 ? (
                        <span className="chat-char-count font-tabular">
                            {charCount}/{MAX_CHAT_MESSAGE_LENGTH}
                        </span>
                    ) : null}
                </div>

                <div className="chat-composer-actions">
                    <span className="chat-privacy-hint">
                        {isClosed
                            ? 'Vụ việc đã đóng, chỉ xem lại.'
                            : 'Chỉ hiện vai trò · Ctrl/⌘ + Enter để gửi'}
                    </span>
                    <button
                        type="submit"
                        className="btn btn-primary btn-sm"
                        disabled={
                            isClosed ||
                            sendingChat ||
                            cooldown.isCoolingDown ||
                            chatBody.trim() === ''
                        }
                    >
                        <Send size={13} aria-hidden="true" />
                        <span>
                            {sendingChat
                                ? 'Đang gửi…'
                                : cooldown.isCoolingDown
                                    ? `Chờ ${cooldown.remainingSeconds}s`
                                    : 'Gửi'}
                        </span>
                    </button>
                </div>
            </form>
        </>
    );
});

const CaseChatSection = memo(function CaseChatSection({
    caseId,
    caseCode,
    messages,
    currentUserRole,
    isCounselor,
    isReadOnlyAdmin,
    isClosed,
    initialDraft,
    onDraftChange,
    client,
    onReloadCase,
    onCaseMessageSent,
    onCaseMutationStart,
    onMutationError,
    onDetailUpdated,
}: CaseChatSectionProps) {
    const {
        setContainer: setChatTimeline,
        endRef: chatTimelineEndRef,
        isPinned: isTimelinePinned,
        isPinnedRef: isTimelinePinnedRef,
        scrollToBottom: scrollTimelineToBottom,
    } = useStickToBottom<HTMLDivElement>(72);
    const prevCaseIdRef = useRef(caseId);
    const prevMessageCountRef = useRef(messages.length);
    const [hasUnseenMessage, setHasUnseenMessage] = useState(false);

    const messageRows = useMemo(() => {
        let prevDayKey = '';
        return messages.map((message) => {
            const dayKey = getCalendarDayKey(message.created_at);
            const showDateDivider = Boolean(dayKey && dayKey !== prevDayKey);
            const formattedDate = showDateDivider ? formatShortDateVI(message.created_at) : '';
            prevDayKey = dayKey;
            return { message, showDateDivider, formattedDate };
        });
    }, [messages]);

    useEffect(() => {
        if (isTimelinePinned) {
            setHasUnseenMessage(false);
        }
    }, [isTimelinePinned]);

    useEffect(() => {
        if (prevCaseIdRef.current !== caseId) {
            prevCaseIdRef.current = caseId;
            prevMessageCountRef.current = messages.length;
            setHasUnseenMessage(false);
            scrollTimelineToBottom(true);
            return;
        }
        const messageCount = messages.length;
        if (messageCount > prevMessageCountRef.current) {
            const latestMessage = messages[messageCount - 1];
            const isOwnMessage = latestMessage?.sender_role === currentUserRole;
            if (
                latestMessage &&
                !isOwnMessage &&
                typeof document !== 'undefined' &&
                document.visibilityState === 'visible'
            ) {
                playNotificationSound('pop');
            }
            if (isTimelinePinnedRef.current || isOwnMessage) {
                setHasUnseenMessage(false);
                scrollTimelineToBottom(false);
            } else {
                setHasUnseenMessage(true);
            }
        }
        prevMessageCountRef.current = messageCount;
    }, [caseId, currentUserRole, isTimelinePinnedRef, messages, scrollTimelineToBottom]);

    return (
        <div className="case-detail-chat-col" data-scroll-contain>
            <section className="detail-section chat-panel" aria-labelledby="section-chat-heading">
                <div className="detail-section-head">
                    <h3
                        id="section-chat-heading"
                        tabIndex={-1}
                        className="detail-section-title detail-section-title--inline"
                    >
                        <MessageSquare size={16} className="icon-accent" aria-hidden="true" />
                        <span>Nhắn tin ẩn danh</span>
                    </h3>
                    <span className="font-tabular panel-header-count">
                        {messages.length} tin nhắn
                    </span>
                </div>

                {messages.length === 0 ? (
                    <div className="chat-empty-state">
                        <p className="detail-muted-copy">Chưa có tin nhắn.</p>
                    </div>
                ) : (
                    <div className="chat-timeline-wrap">
                        <div
                            ref={setChatTimeline}
                            className="chat-timeline"
                            role="log"
                            aria-live="polite"
                            aria-label="Lịch sử tin nhắn"
                        >
                            {messageRows.map(({ message, showDateDivider, formattedDate }) => (
                                <Fragment key={message.id}>
                                    {showDateDivider ? (
                                        <div className="chat-date-divider" role="separator">
                                            <span className="font-tabular">{formattedDate}</span>
                                        </div>
                                    ) : null}
                                    <CaseChatBubble
                                        message={message}
                                        currentUserRole={currentUserRole}
                                    />
                                </Fragment>
                            ))}
                            <div ref={chatTimelineEndRef} className="chat-timeline-end" aria-hidden="true" />
                        </div>
                        {!isTimelinePinned ? (
                            <button
                                type="button"
                                className="btn btn-primary btn-xs chat-jump-btn"
                                onClick={() => {
                                    setHasUnseenMessage(false);
                                    scrollTimelineToBottom(false);
                                }}
                            >
                                <ArrowDown size={13} aria-hidden="true" />
                                <span>{hasUnseenMessage ? 'Tin nhắn mới' : 'Mới nhất'}</span>
                            </button>
                        ) : null}
                    </div>
                )}

                {isReadOnlyAdmin ? (
                    <p className="policy-inline-note">
                        <Lock size={14} aria-hidden="true" />
                        <span>
                            Quản trị viên chỉ xem, không gửi tin nhắn.
                        </span>
                    </p>
                ) : (
                    <CaseChatComposer
                        key={caseId}
                        caseId={caseId}
                        caseCode={caseCode}
                        initialDraft={initialDraft}
                        onDraftChange={onDraftChange}
                        isCounselor={isCounselor}
                        isClosed={isClosed}
                        client={client}
                        onReloadCase={onReloadCase}
                        onCaseMessageSent={onCaseMessageSent}
                        onCaseMutationStart={onCaseMutationStart}
                        onMutationError={onMutationError}
                        onDetailUpdated={onDetailUpdated}
                    />
                )}
            </section>
        </div>
    );
});

interface CaseEvidenceSectionProps {
    caseCategory: string;
    attachments: CaseAttachment[];
}

const CaseEvidenceSection = memo(function CaseEvidenceSection({
    caseCategory,
    attachments,
}: CaseEvidenceSectionProps) {
    const [copiedHashId, setCopiedHashId] = useState<string | null>(null);
    const [copyErrorId, setCopyErrorId] = useState<string | null>(null);
    const isMountedRef = useRef(true);
    const copyTimerRef = useRef<number | null>(null);

    const clearCopyTimer = () => {
        if (copyTimerRef.current !== null) {
            window.clearTimeout(copyTimerRef.current);
            copyTimerRef.current = null;
        }
    };

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            clearCopyTimer();
        };
    }, []);

    const handleHashCopied = (attachmentId: string) => {
        clearCopyTimer();
        setCopyErrorId((current) => (current === attachmentId ? null : current));
        setCopiedHashId(attachmentId);
        copyTimerRef.current = window.setTimeout(() => {
            copyTimerRef.current = null;
            if (isMountedRef.current) {
                setCopiedHashId((current) => (current === attachmentId ? null : current));
            }
        }, 2000);
    };

    const handleHashCopyError = (attachmentId: string) => {
        clearCopyTimer();
        setCopiedHashId(null);
        setCopyErrorId(attachmentId);
        copyTimerRef.current = window.setTimeout(() => {
            copyTimerRef.current = null;
            if (isMountedRef.current) {
                setCopyErrorId((current) => (current === attachmentId ? null : current));
            }
        }, 2500);
    };

    return (
        <section className="detail-section" aria-labelledby="section-evidence-heading">
            <div className="detail-section-head">
                <h3 id="section-evidence-heading" tabIndex={-1} className="detail-section-title">
                    Bằng chứng
                </h3>
                <span className="font-tabular panel-header-count">
                    {attachments.length} tệp
                </span>
            </div>

            {attachments.length === 0 ? (
                <p className="detail-muted-copy">Chưa có bằng chứng.</p>
            ) : (
                <ul className="evidence-list">
                    {attachments.map((attachment) => {
                        const hasEmptyFilePath = !attachment.file_path || attachment.file_path.trim() === '';
                        const normalizedNote = attachment.metadata_note?.trim().toLowerCase() ?? '';
                        const hasExplicitSensitiveMarker =
                            normalizedNote === 'under-18 sensitive media blocked from disk storage' ||
                            normalizedNote.includes('under-18 sensitive media') ||
                            normalizedNote.includes('tệp nhạy cảm dưới 18 tuổi');
                        const isSensitiveBlocked =
                            attachment.sensitive_under_18 === true ||
                            (attachment.sensitive_under_18 !== false &&
                                hasEmptyFilePath &&
                                (caseCategory === 'sensitive_media' || hasExplicitSensitiveMarker));
                        return (
                            <li key={attachment.id} className="evidence-row">
                                <div className="evidence-row-header">
                                    <span className="evidence-mime font-tabular">
                                        {attachment.mime_type?.trim() || 'Tệp đính kèm'}
                                    </span>
                                    <span className="font-tabular panel-header-count">
                                        {formatDateTimeVI(attachment.created_at)}
                                    </span>
                                </div>

                                {isSensitiveBlocked ? (
                                    <div className="alert alert-warn evidence-sensitive-alert">
                                        <FileWarning size={16} className="alert-icon" aria-hidden="true" />
                                        <span>
                                            <strong>Không lưu ảnh/video trên máy chủ:</strong> Chặn tệp nhạy cảm dưới 18 tuổi. Chỉ giữ mã SHA-256 và mô tả.
                                        </span>
                                    </div>
                                ) : hasEmptyFilePath ? (
                                    <div className="evidence-filepath font-tabular">
                                        Chỉ lưu mã SHA-256 và ghi chú (không có tệp gốc)
                                    </div>
                                ) : (
                                    <div className="evidence-filepath">
                                        Tệp đã lưu an toàn:{' '}
                                        <span className="font-tabular">
                                            {extractFileDisplayName(attachment.file_path)}
                                        </span>
                                    </div>
                                )}

                                <div className="evidence-hash-row">
                                    <code
                                        id={`evidence-hash-${attachment.id}`}
                                        className="evidence-hash"
                                    >
                                        {attachment.sha256_hash}
                                    </code>
                                    <CopyButton
                                        value={attachment.sha256_hash}
                                        label="Chép mã SHA-256"
                                        copiedLabel="Đã sao chép"
                                        size="sm"
                                        variant="outline"
                                        ariaDescribedBy={`evidence-hash-${attachment.id}`}
                                        onCopied={() => handleHashCopied(attachment.id)}
                                        onCopyError={() => handleHashCopyError(attachment.id)}
                                    />
                                </div>

                                {copyErrorId === attachment.id ? (
                                    <p className="field-validation-error" role="status">
                                        Không tự sao chép được. Bôi đen để chép thủ công.
                                    </p>
                                ) : null}

                                {attachment.metadata_note?.trim() &&
                                normalizedNote !== 'under-18 sensitive media blocked from disk storage' ? (
                                    <p className="evidence-note">{attachment.metadata_note}</p>
                                ) : null}
                            </li>
                        );
                    })}
                </ul>
            )}
            <span className="sr-only" aria-live="polite" aria-atomic="true">
                {copiedHashId ? 'Đã sao chép mã SHA-256 vào bộ nhớ tạm.' : ''}
            </span>
        </section>
    );
});

interface TriageFeedback {
    error: string | null;
    reloadRecommended: boolean;
    success: string | null;
}

interface CaseTriageSectionProps {
    caseItem: CaseItem;
    school?: School;
    assigning: boolean;
    triageResetNonce: number;
    detailLoading: boolean;
    loadError: string | null;
    triageBusyRef: { current: boolean };
    client: ApiClient;
    onSavingChange: (saving: boolean) => void;
    onClearAssignFeedback: () => void;
    onReloadTriageConflict: () => void;
    onCaseUpdated: (updated: CaseItem) => void;
    onCaseMutationStart?: (caseId: string) => void;
    onMutationError?: (caseId: string, caseCode: string, message: string) => void;
    onDetailUpdated: (updater: (prev: CaseDetail | null) => CaseDetail | null) => void;
}

const CaseTriageSection = memo(function CaseTriageSection({
    caseItem,
    school,
    assigning,
    triageResetNonce,
    detailLoading,
    loadError,
    triageBusyRef,
    client,
    onSavingChange,
    onClearAssignFeedback,
    onReloadTriageConflict,
    onCaseUpdated,
    onCaseMutationStart,
    onMutationError,
    onDetailUpdated,
}: CaseTriageSectionProps) {
    const isClosed = caseItem.status === 'closed';

    const [draftStatus, setDraftStatus] = useState<CaseStatus>(caseItem.status);
    const [draftLane, setDraftLane] = useState<CaseLane>(caseItem.lane);
    const [draftLaneReason, setDraftLaneReason] = useState('');
    const [draftResolutionNote, setDraftResolutionNote] = useState(caseItem.resolution_note ?? '');
    const [draftEscalated, setDraftEscalated] = useState(caseItem.escalated_to_school);
    const [draftFlaggedUnreliable, setDraftFlaggedUnreliable] = useState(caseItem.flagged_unreliable);
    const [laneReasonTouched, setLaneReasonTouched] = useState(false);
    const [resolutionTouched, setResolutionTouched] = useState(false);
    const [submitAttempted, setSubmitAttempted] = useState(false);

    const [savingTriage, setSavingTriage] = useState(false);
    const [saveFeedback, setSaveFeedback] = useState<TriageFeedback>({
        error: null,
        reloadRecommended: false,
        success: null,
    });
    const cooldown = useRetryCooldown();
    const successTimerRef = useRef<number | null>(null);

    const isMountedRef = useRef(true);
    const prevCaseRef = useRef(caseItem);
    const prevResetNonceRef = useRef(triageResetNonce);
    const prevDetailLoadingRef = useRef(detailLoading);
    const pendingReloadSyncRef = useRef(false);
    const draftsRef = useRef({
        status: draftStatus,
        lane: draftLane,
        laneReason: draftLaneReason,
        resolutionNote: draftResolutionNote,
        escalated: draftEscalated,
        flaggedUnreliable: draftFlaggedUnreliable,
    });

    useLayoutEffect(() => {
        draftsRef.current = {
            status: draftStatus,
            lane: draftLane,
            laneReason: draftLaneReason,
            resolutionNote: draftResolutionNote,
            escalated: draftEscalated,
            flaggedUnreliable: draftFlaggedUnreliable,
        };
    }, [
        draftStatus,
        draftLane,
        draftLaneReason,
        draftResolutionNote,
        draftEscalated,
        draftFlaggedUnreliable,
    ]);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            if (successTimerRef.current !== null) {
                window.clearTimeout(successTimerRef.current);
                successTimerRef.current = null;
            }
        };
    }, []);

    const syncDraftsFromCase = (target: CaseItem) => {
        setDraftStatus(target.status);
        setDraftLane(target.lane);
        setDraftLaneReason('');
        setDraftResolutionNote(target.resolution_note ?? '');
        setDraftEscalated(target.escalated_to_school);
        setDraftFlaggedUnreliable(target.flagged_unreliable);
        setLaneReasonTouched(false);
        setResolutionTouched(false);
        setSubmitAttempted(false);
    };

    useEffect(() => {
        if (triageResetNonce !== prevResetNonceRef.current) {
            prevResetNonceRef.current = triageResetNonce;
            pendingReloadSyncRef.current = true;
            setSaveFeedback({ error: null, reloadRecommended: false, success: null });
        }
    }, [triageResetNonce]);

    useEffect(() => {
        const wasLoading = prevDetailLoadingRef.current;
        prevDetailLoadingRef.current = detailLoading;
        if (loadError) {
            pendingReloadSyncRef.current = false;
            return;
        }
        if (wasLoading && !detailLoading && pendingReloadSyncRef.current) {
            pendingReloadSyncRef.current = false;
            syncDraftsFromCase(caseItem);
        }
    }, [detailLoading, loadError, caseItem]);

    useLayoutEffect(() => {
        const prev = prevCaseRef.current;
        prevCaseRef.current = caseItem;
        if (prev === caseItem) {
            return;
        }

        if (pendingReloadSyncRef.current) {
            pendingReloadSyncRef.current = false;
            syncDraftsFromCase(caseItem);
            return;
        }

        if (caseItem.status === 'closed') {
            syncDraftsFromCase(caseItem);
            return;
        }

        const currentDrafts = draftsRef.current;
        const nextAllowedStatuses = ALLOWED_CASE_TRANSITIONS[caseItem.status] ?? [];
        const statusUntouched = currentDrafts.status === prev.status;
        const draftStatusInvalid =
            currentDrafts.status !== caseItem.status &&
            !nextAllowedStatuses.includes(currentDrafts.status);

        if ((prev.status !== caseItem.status && statusUntouched) || draftStatusInvalid) {
            setDraftStatus(caseItem.status);
        }

        if (prev.lane !== caseItem.lane) {
            const laneUntouched =
                currentDrafts.lane === prev.lane && currentDrafts.laneReason.trim() === '';
            if (laneUntouched) {
                setDraftLane(caseItem.lane);
                setDraftLaneReason('');
            } else if (currentDrafts.lane === caseItem.lane) {
                setDraftLaneReason('');
            }
        }

        if ((prev.resolution_note ?? '') !== (caseItem.resolution_note ?? '')) {
            const resolutionUntouched =
                currentDrafts.resolutionNote.trim() === (prev.resolution_note ?? '').trim();
            if (resolutionUntouched) {
                setDraftResolutionNote(caseItem.resolution_note ?? '');
            }
        }

        if (
            prev.escalated_to_school !== caseItem.escalated_to_school &&
            currentDrafts.escalated === prev.escalated_to_school
        ) {
            setDraftEscalated(caseItem.escalated_to_school);
        }

        if (
            prev.flagged_unreliable !== caseItem.flagged_unreliable &&
            currentDrafts.flaggedUnreliable === prev.flagged_unreliable
        ) {
            setDraftFlaggedUnreliable(caseItem.flagged_unreliable);
        }
    }, [caseItem]);

    const triageSubmitting = assigning || savingTriage;
    const triageSubmitBlocked = triageSubmitting || detailLoading;
    const allowedNextStatuses = ALLOWED_CASE_TRANSITIONS[caseItem.status] ?? [];
    const statusChanged = draftStatus !== caseItem.status;
    const laneChanged = draftLane !== caseItem.lane;
    const trimmedResolution = draftResolutionNote.trim();
    const resolutionChanged = trimmedResolution !== (caseItem.resolution_note ?? '').trim();
    const escalatedChanged = draftEscalated !== caseItem.escalated_to_school;
    const flaggedChanged = draftFlaggedUnreliable !== caseItem.flagged_unreliable;

    const needsResolutionNote = !isClosed && draftStatus === 'closed' && trimmedResolution === '';
    const trimmedLaneReason = draftLaneReason.trim();
    const needsLaneReason = !isClosed && laneChanged && trimmedLaneReason === '';
    const laneReasonTooLong =
        !isClosed &&
        laneChanged &&
        trimmedLaneReason.length > MAX_LANE_REASON_LENGTH &&
        [...trimmedLaneReason].length > MAX_LANE_REASON_LENGTH;
    const resolutionNoteTooLong =
        !isClosed &&
        trimmedResolution.length > MAX_RESOLUTION_NOTE_LENGTH &&
        [...trimmedResolution].length > MAX_RESOLUTION_NOTE_LENGTH;
    const hasPatchChanges =
        statusChanged || laneChanged || resolutionChanged || escalatedChanged || flaggedChanged;

    const clearTriageFeedback = () => {
        pendingReloadSyncRef.current = false;
        if (successTimerRef.current !== null) {
            window.clearTimeout(successTimerRef.current);
            successTimerRef.current = null;
        }
        if (
            !cooldown.isCoolingDown &&
            (saveFeedback.error || saveFeedback.reloadRecommended || saveFeedback.success)
        ) {
            setSaveFeedback({ error: null, reloadRecommended: false, success: null });
        } else if (saveFeedback.success) {
            setSaveFeedback((prev) => ({ ...prev, success: null }));
        }
        onClearAssignFeedback();
    };

    const handleSaveTriage = async (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        if (isClosed || triageBusyRef.current || triageSubmitBlocked || cooldown.isCoolingDown) {
            return;
        }
        setSubmitAttempted(true);

        if (needsResolutionNote) {
            setSaveFeedback({
                error: 'Nhập kết quả xử lý trước khi đóng vụ việc.',
                reloadRecommended: false,
                success: null,
            });
            return;
        }
        if (needsLaneReason) {
            setSaveFeedback({
                error: 'Nhập lý do khi đổi mức ưu tiên.',
                reloadRecommended: false,
                success: null,
            });
            return;
        }
        if (laneReasonTooLong) {
            setSaveFeedback({
                error: 'Lý do đổi mức ưu tiên tối đa 1.000 ký tự.',
                reloadRecommended: false,
                success: null,
            });
            return;
        }
        if (resolutionNoteTooLong) {
            setSaveFeedback({
                error: 'Kết quả xử lý tối đa 4.000 ký tự.',
                reloadRecommended: false,
                success: null,
            });
            return;
        }
        if (!hasPatchChanges) {
            return;
        }

        const patch: CounselorCasePatch = {};
        if (statusChanged) {
            patch.status = draftStatus;
        }
        if (laneChanged) {
            patch.lane = draftLane;
            patch.lane_reason = draftLaneReason.trim();
        }
        if (resolutionChanged || draftStatus === 'closed') {
            patch.resolution_note = trimmedResolution;
        }
        if (escalatedChanged) {
            patch.escalated_to_school = draftEscalated;
        }
        if (flaggedChanged) {
            patch.flagged_unreliable = draftFlaggedUnreliable;
        }

        const targetCaseId = caseItem.id;
        const targetCaseCode = caseItem.case_code;
        triageBusyRef.current = true;
        onCaseMutationStart?.(targetCaseId);
        setSavingTriage(true);
        onSavingChange(true);
        clearTriageFeedback();

        try {
            const updated = await client.patchCounselorCase(targetCaseId, patch);
            onCaseUpdated(updated);
            onDetailUpdated((prev) =>
                !prev || prev.case.id !== targetCaseId ? prev : { ...prev, case: updated },
            );
            if (!isMountedRef.current) {
                return;
            }
            syncDraftsFromCase(updated);
            setSaveFeedback({ error: null, reloadRecommended: false, success: 'Đã lưu cập nhật.' });
            if (successTimerRef.current !== null) {
                window.clearTimeout(successTimerRef.current);
            }
            successTimerRef.current = window.setTimeout(() => {
                successTimerRef.current = null;
                if (isMountedRef.current) {
                    setSaveFeedback((prev) => ({ ...prev, success: null }));
                }
            }, 4000);
        } catch (err) {
            const message = err instanceof ApiError ? err.message : 'Không cập nhật được vụ việc.';
            if (!isMountedRef.current) {
                onMutationError?.(targetCaseId, targetCaseCode, message);
                return;
            }
            cooldown.startCooldownFromError(err);
            setSaveFeedback({
                error: message,
                reloadRecommended: isReloadRecommendedError(err),
                success: null,
            });
        } finally {
            triageBusyRef.current = false;
            if (isMountedRef.current) {
                setSavingTriage(false);
                onSavingChange(false);
            }
        }
    };

    const displayedError = saveFeedback.error
        ? formatCooldownErrorMessage(saveFeedback.error, cooldown.remainingSeconds)
        : cooldown.isCoolingDown
            ? `Thao tác quá nhanh. Thử lại sau ${cooldown.remainingSeconds} giây.`
            : null;
    const displayedReloadRecommended = saveFeedback.reloadRecommended;
    const displayedSuccess = saveFeedback.success;
    const showLaneReasonError = (laneReasonTouched || submitAttempted) && (needsLaneReason || laneReasonTooLong);
    const showResolutionError =
        (resolutionTouched || submitAttempted) && (needsResolutionNote || resolutionNoteTooLong);
    const targetLaneSlaHint = resolveSchoolLaneSLAHint(draftLane, school);
    const highImpactNotes: string[] = [];
    if (!isClosed && draftStatus === 'closed') {
        highImpactNotes.push('Đóng vụ việc sẽ khóa khung nhắn tin với học sinh.');
    }
    if (!isClosed && escalatedChanged) {
        highImpactNotes.push(
            draftEscalated
                ? 'Đầu mối nhà trường sẽ nhìn thấy hồ sơ này (vẫn ẩn danh tính học sinh).'
                : 'Thu hồi quyền xem của đầu mối nhà trường đối với hồ sơ này.',
        );
    }
    if (!isClosed && laneChanged) {
        highImpactNotes.push(
            `Đổi mức ưu tiên từ ${CASE_LANE_LABELS[caseItem.lane]} sang ${CASE_LANE_LABELS[draftLane]}${targetLaneSlaHint ? ` (${targetLaneSlaHint})` : ''}.`,
        );
    }

    return (
        <section className="detail-section" aria-labelledby="section-counselor-actions">
            <div className="detail-section-head">
                <h3 id="section-counselor-actions" tabIndex={-1} className="detail-section-title">
                    Xử lý vụ việc
                </h3>
            </div>

            {displayedError ? (
                <div className="alert alert-danger alert-spacer-sm" role="alert">
                    <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                    <div className="alert-body">
                        <div>{displayedError}</div>
                        {displayedReloadRecommended ? (
                            <button
                                type="button"
                                className="btn btn-sm alert-action-btn"
                                onClick={onReloadTriageConflict}
                            >
                                Tải lại
                            </button>
                        ) : null}
                    </div>
                </div>
            ) : null}

            {displayedSuccess ? (
                <div className="alert alert-info alert-spacer-sm" role="status">
                    <CheckCircle2 size={16} className="alert-icon" aria-hidden="true" />
                    <span>{displayedSuccess}</span>
                </div>
            ) : null}

            <form className="triage-form" onSubmit={handleSaveTriage} noValidate>
                <div className="triage-form-grid">
                    <div className="field">
                        <label htmlFor="case-status-select" className="field-label">
                            Trạng thái
                        </label>
                        <select
                            id="case-status-select"
                            className="select"
                            value={draftStatus}
                            disabled={isClosed || triageSubmitting}
                            onChange={(event) => {
                                setDraftStatus(event.target.value as CaseStatus);
                                clearTriageFeedback();
                            }}
                        >
                            <option value={caseItem.status}>
                                {CASE_STATUS_LABELS[caseItem.status] ?? caseItem.status} (Hiện tại)
                            </option>
                            {allowedNextStatuses.map((nextStatus) => (
                                <option key={nextStatus} value={nextStatus}>
                                    {CASE_STATUS_LABELS[nextStatus]}
                                </option>
                            ))}
                        </select>
                    </div>

                    <div className="field">
                        <label htmlFor="case-lane-select" className="field-label">
                            Mức ưu tiên
                        </label>
                        <select
                            id="case-lane-select"
                            className="select"
                            value={draftLane}
                            disabled={isClosed || triageSubmitting}
                            onChange={(event) => {
                                const nextLane = event.target.value as CaseLane;
                                setDraftLane(nextLane);
                                if (nextLane === caseItem.lane) {
                                    setDraftLaneReason('');
                                }
                                clearTriageFeedback();
                            }}
                        >
                            {CASE_LANE_ORDER.map((lane) => (
                                <option key={lane} value={lane}>
                                    {CASE_LANE_LABELS[lane]}
                                    {lane === caseItem.lane ? ' (Hiện tại)' : ''}
                                </option>
                            ))}
                        </select>
                    </div>
                </div>

                <p className="policy-inline-note">
                    <ShieldAlert size={14} aria-hidden="true" />
                    <span>
                        Không phạt học sinh nếu chọn nhầm mức độ.
                    </span>
                </p>

                {laneChanged && !isClosed ? (
                    <div className="field">
                        <label htmlFor="case-lane-reason" className="field-label">
                            Lý do đổi mức ưu tiên <span className="required-mark">*</span>
                        </label>
                        <input
                            id="case-lane-reason"
                            type="text"
                            className="input"
                            maxLength={MAX_LANE_REASON_LENGTH}
                            placeholder="Lý do đổi mức ưu tiên…"
                            value={draftLaneReason}
                            disabled={triageSubmitting}
                            aria-invalid={showLaneReasonError || undefined}
                            aria-describedby={
                                needsLaneReason || laneReasonTooLong
                                    ? 'case-lane-reason-error'
                                    : undefined
                            }
                            onBlur={() => setLaneReasonTouched(true)}
                            onChange={(event) => {
                                setDraftLaneReason(event.target.value);
                                clearTriageFeedback();
                            }}
                        />
                        {needsLaneReason ? (
                            <p
                                id="case-lane-reason-error"
                                className={
                                    showLaneReasonError
                                        ? 'field-validation-error'
                                        : 'field-helper-hint'
                                }
                                role={showLaneReasonError ? 'alert' : undefined}
                            >
                                Nhập lý do đổi mức ưu tiên.
                            </p>
                        ) : laneReasonTooLong ? (
                            <p id="case-lane-reason-error" className="field-validation-error" role="alert">
                                Lý do đổi mức ưu tiên tối đa 1.000 ký tự.
                            </p>
                        ) : null}
                    </div>
                ) : null}

                <div className="field">
                    <label htmlFor="case-resolution-note" className="field-label">
                        Kết quả xử lý{' '}
                        {draftStatus === 'closed' && !isClosed ? (
                            <span className="required-mark">* Bắt buộc khi đóng</span>
                        ) : null}
                    </label>
                    <textarea
                        id="case-resolution-note"
                        className="textarea"
                        rows={3}
                        maxLength={MAX_RESOLUTION_NOTE_LENGTH}
                        placeholder="Tóm tắt cách hỗ trợ và kết quả…"
                        value={draftResolutionNote}
                        disabled={isClosed || triageSubmitting}
                        aria-invalid={showResolutionError || undefined}
                        aria-describedby={
                            needsResolutionNote || resolutionNoteTooLong
                                ? 'case-resolution-note-error'
                                : undefined
                        }
                        onBlur={() => setResolutionTouched(true)}
                        onChange={(event) => {
                            setDraftResolutionNote(event.target.value);
                            clearTriageFeedback();
                        }}
                    />
                    {needsResolutionNote ? (
                        <p
                            id="case-resolution-note-error"
                            className={
                                showResolutionError
                                    ? 'field-validation-error'
                                    : 'field-helper-hint'
                            }
                            role={showResolutionError ? 'alert' : undefined}
                        >
                            Nhập kết quả xử lý trước khi đóng.
                        </p>
                    ) : resolutionNoteTooLong ? (
                        <p id="case-resolution-note-error" className="field-validation-error" role="alert">
                            Kết quả xử lý tối đa 4.000 ký tự.
                        </p>
                    ) : null}
                </div>

                <div className="triage-toggles">
                    <label className="triage-checkbox-row">
                        <input
                            type="checkbox"
                            checked={draftEscalated}
                            disabled={isClosed || triageSubmitting}
                            onChange={(event) => {
                                setDraftEscalated(event.target.checked);
                                clearTriageFeedback();
                            }}
                        />
                        <span>Chuyển về trường cùng xử lý</span>
                    </label>

                    <label className="triage-checkbox-row">
                        <input
                            type="checkbox"
                            checked={draftFlaggedUnreliable}
                            disabled={isClosed || triageSubmitting}
                            onChange={(event) => {
                                setDraftFlaggedUnreliable(event.target.checked);
                                clearTriageFeedback();
                            }}
                        />
                        <span>Cần xác minh thêm</span>
                    </label>
                </div>

                {highImpactNotes.length > 0 ? (
                    <div className="triage-impact-note" role="status">
                        <AlertTriangle size={14} className="alert-icon" aria-hidden="true" />
                        <ul>
                            {highImpactNotes.map((note) => (
                                <li key={note}>{note}</li>
                            ))}
                        </ul>
                    </div>
                ) : null}

                <div className="triage-form-actions">
                    {hasPatchChanges && !isClosed ? (
                        <button
                            type="button"
                            className="btn btn-ghost"
                            disabled={triageSubmitting}
                            onClick={() => {
                                syncDraftsFromCase(caseItem);
                                clearTriageFeedback();
                            }}
                        >
                            <RotateCcw size={14} aria-hidden="true" />
                            <span>Hủy thay đổi</span>
                        </button>
                    ) : null}
                    <button
                        type="submit"
                        className="btn btn-primary"
                        disabled={
                            isClosed ||
                            triageSubmitBlocked ||
                            cooldown.isCoolingDown ||
                            !hasPatchChanges ||
                            needsResolutionNote ||
                            needsLaneReason ||
                            laneReasonTooLong ||
                            resolutionNoteTooLong
                        }
                    >
                        {savingTriage
                            ? 'Đang lưu…'
                            : cooldown.isCoolingDown
                                ? `Chờ ${cooldown.remainingSeconds}s`
                                : 'Lưu cập nhật'}
                    </button>
                </div>
            </form>
        </section>
    );
});

interface CaseDetailContentProps {
    user: UserProfile;
    activeDetail: CaseDetail;
    caseItem: CaseItem;
    slaClock: SlaClockStore;
    loading: boolean;
    error: string | null;
    schoolsById: Map<string, School>;
    initialChatDraft: string;
    onChatDraftChange?: (caseId: string, value: string, expectedDraft?: string) => void;
    restorativeSteps: Record<string, boolean>;
    isRestorativeSessionPersisted: boolean;
    onToggleRestorativeStep: (caseId: string, stepId: string) => void;
    onRetry: () => void;
    onCaseUpdated: (updated: CaseItem) => void;
    onCaseMessageSent?: (caseId: string, message: CaseMessage) => void;
    onCaseMutationStart?: (caseId: string) => void;
    onMutationError?: (caseId: string, caseCode: string, message: string) => void;
    onDetailUpdated: (updater: (prev: CaseDetail | null) => CaseDetail | null) => void;
    softReloadHandlerRef: { current: (() => void) | null };
    client: ApiClient;
}

const CaseDetailContent = memo(function CaseDetailContent({
    user,
    activeDetail,
    caseItem,
    slaClock,
    loading,
    error,
    schoolsById,
    initialChatDraft,
    onChatDraftChange,
    restorativeSteps,
    isRestorativeSessionPersisted,
    onToggleRestorativeStep,
    onRetry,
    onCaseUpdated,
    onCaseMessageSent,
    onCaseMutationStart,
    onMutationError,
    onDetailUpdated,
    softReloadHandlerRef,
    client,
}: CaseDetailContentProps) {
    const isCounselor = user.role === 'counselor';
    const isReadOnlyAdmin = user.role === 'admin';
    const isClosed = caseItem.status === 'closed';

    const [assigning, setAssigning] = useState(false);
    const [confirmingTakeover, setConfirmingTakeover] = useState(false);
    const [savingTriage, setSavingTriage] = useState(false);
    const [triageResetNonce, setTriageResetNonce] = useState(0);
    const [assignFeedback, setAssignFeedback] = useState<TriageFeedback>({
        error: null,
        reloadRecommended: false,
        success: null,
    });
    const assignCooldown = useRetryCooldown();

    const isMountedRef = useRef(true);
    const triageBusyRef = useRef(false);
    const assignSuccessTimerRef = useRef<number | null>(null);
    const detailHeadingRef = useRef<HTMLHeadingElement | null>(null);
    const assignButtonRef = useRef<HTMLButtonElement | null>(null);
    const takeoverCancelButtonRef = useRef<HTMLButtonElement | null>(null);
    const takeoverFocusTargetRef = useRef<'assignButton' | 'heading' | null>(null);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
            if (assignSuccessTimerRef.current !== null) {
                window.clearTimeout(assignSuccessTimerRef.current);
                assignSuccessTimerRef.current = null;
            }
        };
    }, []);

    useEffect(() => {
        if (confirmingTakeover) {
            takeoverCancelButtonRef.current?.focus();
            return;
        }
        const focusTarget = takeoverFocusTargetRef.current;
        takeoverFocusTargetRef.current = null;
        if (focusTarget === 'assignButton') {
            const assignButton = assignButtonRef.current;
            if (assignButton && assignButton.isConnected && !assignButton.disabled) {
                assignButton.focus();
            } else {
                detailHeadingRef.current?.focus({ preventScroll: true });
            }
        } else if (focusTarget === 'heading') {
            detailHeadingRef.current?.focus({ preventScroll: true });
        }
    }, [confirmingTakeover]);

    const triageBusy = assigning || savingTriage || loading;

    const clearAssignFeedback = useCallback(() => {
        if (assignSuccessTimerRef.current !== null) {
            window.clearTimeout(assignSuccessTimerRef.current);
            assignSuccessTimerRef.current = null;
        }
        setAssignFeedback((prev) =>
            assignCooldown.isCoolingDown
                ? { ...prev, success: null }
                : { error: null, reloadRecommended: false, success: null },
        );
    }, [assignCooldown.isCoolingDown]);

    const handleSoftReloadCase = useCallback(() => {
        takeoverFocusTargetRef.current = confirmingTakeover ? 'heading' : null;
        setConfirmingTakeover(false);
        clearAssignFeedback();
        onRetry();
    }, [clearAssignFeedback, confirmingTakeover, onRetry]);

    useLayoutEffect(() => {
        softReloadHandlerRef.current = handleSoftReloadCase;
        return () => {
            if (softReloadHandlerRef.current === handleSoftReloadCase) {
                softReloadHandlerRef.current = null;
            }
        };
    }, [handleSoftReloadCase, softReloadHandlerRef]);

    const handleTriageConflictReload = useCallback(() => {
        setTriageResetNonce((prev) => prev + 1);
        takeoverFocusTargetRef.current = confirmingTakeover ? 'heading' : null;
        setConfirmingTakeover(false);
        clearAssignFeedback();
        onRetry();
    }, [clearAssignFeedback, confirmingTakeover, onRetry]);

    const handleCancelTakeover = useCallback(() => {
        takeoverFocusTargetRef.current = 'assignButton';
        setConfirmingTakeover(false);
    }, []);

    const handleAssignToSelf = async () => {
        if (
            !isCounselor ||
            isClosed ||
            triageBusyRef.current ||
            triageBusy ||
            assignCooldown.isCoolingDown ||
            caseItem.assigned_to === user.id
        ) {
            return;
        }

        const targetCaseId = caseItem.id;
        const targetCaseCode = caseItem.case_code;
        triageBusyRef.current = true;
        onCaseMutationStart?.(targetCaseId);
        setAssigning(true);
        takeoverFocusTargetRef.current = confirmingTakeover ? 'heading' : null;
        setConfirmingTakeover(false);
        clearAssignFeedback();

        try {
            const updated = await client.patchCounselorCase(targetCaseId, {
                assigned_to: user.id,
            });
            onCaseUpdated(updated);
            onDetailUpdated((prev) =>
                !prev || prev.case.id !== targetCaseId ? prev : { ...prev, case: updated },
            );
            if (!isMountedRef.current) {
                return;
            }
            setAssignFeedback({ error: null, reloadRecommended: false, success: 'Đã nhận xử lý.' });
            assignSuccessTimerRef.current = window.setTimeout(() => {
                assignSuccessTimerRef.current = null;
                if (isMountedRef.current) {
                    setAssignFeedback((prev) => ({ ...prev, success: null }));
                }
            }, 4000);
        } catch (err) {
            const message = err instanceof ApiError ? err.message : 'Không nhận xử lý được.';
            if (!isMountedRef.current) {
                onMutationError?.(targetCaseId, targetCaseCode, message);
                return;
            }
            assignCooldown.startCooldownFromError(err);
            setAssignFeedback({
                error: message,
                reloadRecommended: isReloadRecommendedError(err),
                success: null,
            });
        } finally {
            triageBusyRef.current = false;
            if (isMountedRef.current) {
                setAssigning(false);
            }
        }
    };

    const schoolRecord = schoolsById.get(caseItem.school_id);
    const schoolName = resolveSchoolName(caseItem.school_id, schoolsById, user);
    const schoolDisplay =
        schoolName && schoolName !== caseItem.school_id
            ? `${schoolName} (${caseItem.school_id})`
            : caseItem.school_id;
    const slaDueMs = useMemo(
        () =>
            caseItem.status !== 'closed' &&
            caseItem.sla_due_at &&
            caseItem.sla_due_at.trim() !== ''
                ? Date.parse(caseItem.sla_due_at)
                : Number.NaN,
        [caseItem.sla_due_at, caseItem.status],
    );
    const completedStepsCount = RESTORATIVE_WORKFLOW_STEPS.filter(
        (step) => Boolean(restorativeSteps[step.id]),
    ).length;
    const restorativeProgressPercent = Math.round(
        (completedStepsCount / RESTORATIVE_WORKFLOW_STEPS.length) * 100,
    );
    const assignedToOther = Boolean(caseItem.assigned_to && caseItem.assigned_to !== user.id);
    const otherAssigneeLabel =
        caseItem.assigned_to_name?.trim() ||
        (caseItem.assigned_to ? `tư vấn viên (${caseItem.assigned_to})` : '');
    const assigneeDisplay = caseItem.assigned_to
        ? caseItem.assigned_to === user.id
            ? `Bạn (${user.name?.trim() || user.username || user.id})`
            : caseItem.assigned_to_name?.trim() ||
                `Tư vấn viên khác (${caseItem.assigned_to})`
        : 'Chưa ai nhận';
    const displayedAssignError = assignFeedback.error
        ? formatCooldownErrorMessage(assignFeedback.error, assignCooldown.remainingSeconds)
        : assignCooldown.isCoolingDown
            ? `Thao tác quá nhanh. Thử lại sau ${assignCooldown.remainingSeconds} giây.`
            : null;

    const scrollToSection = (sectionId: string) => {
        const element = document.getElementById(sectionId);
        if (element) {
            if (typeof element.scrollIntoView === 'function') {
                element.scrollIntoView({
                    behavior: prefersReducedMotion() ? 'auto' : 'smooth',
                    block: 'start',
                });
            }
            element.focus({ preventScroll: true });
        }
    };

    const hasHeaderFlags = Boolean(
        caseItem.escalated_to_school || caseItem.flagged_unreliable || caseItem.is_witness,
    );

    return (
        <div className="case-detail-transition">
            {error ? (
                <div className="alert alert-danger detail-top-alert" role="alert">
                    <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                    <span>{error}</span>
                </div>
            ) : null}

            <header className={`case-detail-header case-detail-header--lane-${caseItem.lane}`}>
                <div className="case-detail-title-row">
                    <div className="case-detail-code-group">
                        <h2
                            ref={detailHeadingRef}
                            tabIndex={-1}
                            className="case-detail-code font-tabular"
                        >
                            {caseItem.case_code}
                        </h2>
                        <LaneBadge lane={caseItem.lane} />
                    </div>

                    <div className="case-detail-header-actions">
                        <CaseSlaBadge
                            slaClock={slaClock}
                            slaDueMs={slaDueMs}
                            slaDueAt={caseItem.sla_due_at}
                            status={caseItem.status}
                            variant="pill"
                        />
                        {isCounselor ? (
                            <button
                                ref={assignButtonRef}
                                type="button"
                                className={`btn btn-sm${!caseItem.assigned_to && !isClosed ? ' btn-primary' : ''}`}
                                onClick={() => {
                                    if (assignedToOther) {
                                        setConfirmingTakeover(true);
                                        return;
                                    }
                                    void handleAssignToSelf();
                                }}
                                disabled={
                                    isClosed ||
                                    triageBusy ||
                                    assignCooldown.isCoolingDown ||
                                    caseItem.assigned_to === user.id
                                }
                            >
                                <UserCheck size={14} aria-hidden="true" />
                                <span>
                                    {caseItem.assigned_to === user.id
                                        ? 'Đang phụ trách'
                                        : assigning
                                            ? 'Đang nhận…'
                                            : assignCooldown.isCoolingDown
                                                ? `Chờ ${assignCooldown.remainingSeconds}s`
                                                : assignedToOther
                                                    ? `Tiếp quản từ ${otherAssigneeLabel}`
                                                    : 'Nhận xử lý'}
                                </span>
                            </button>
                        ) : null}
                    </div>
                </div>

                {confirmingTakeover && assignedToOther && !isClosed ? (
                    <div
                        className="detail-takeover-confirm"
                        role="region"
                        aria-label="Xác nhận nhận bàn giao"
                        onKeyDown={(event) => {
                            if (event.key === 'Escape') {
                                event.preventDefault();
                                handleCancelTakeover();
                            }
                        }}
                    >
                        <span>
                            Vụ việc đang do <strong>{otherAssigneeLabel}</strong> phụ trách. Xác nhận tiếp quản?
                        </span>
                        <div className="detail-takeover-actions">
                            <button
                                ref={takeoverCancelButtonRef}
                                type="button"
                                className="btn btn-ghost btn-sm"
                                disabled={triageBusy}
                                onClick={handleCancelTakeover}
                            >
                                Hủy
                            </button>
                            <button
                                type="button"
                                className="btn btn-primary btn-sm"
                                disabled={triageBusy || assignCooldown.isCoolingDown}
                                onClick={() => void handleAssignToSelf()}
                            >
                                {assignCooldown.isCoolingDown
                                    ? `Chờ ${assignCooldown.remainingSeconds}s`
                                    : 'Xác nhận tiếp quản'}
                            </button>
                        </div>
                    </div>
                ) : null}

                {displayedAssignError ? (
                    <div className="alert alert-danger" role="alert">
                        <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                        <div className="alert-body">
                            <div>{displayedAssignError}</div>
                            {assignFeedback.reloadRecommended ? (
                                <button
                                    type="button"
                                    className="btn btn-sm alert-action-btn"
                                    onClick={handleSoftReloadCase}
                                >
                                    Tải lại
                                </button>
                            ) : null}
                        </div>
                    </div>
                ) : null}

                {assignFeedback.success ? (
                    <div className="alert alert-info" role="status">
                        <CheckCircle2 size={16} className="alert-icon" aria-hidden="true" />
                        <span>{assignFeedback.success}</span>
                    </div>
                ) : null}

                <div className="case-detail-status-row">
                    <div className="case-detail-status-left">
                        <CaseLifecycleStepper status={caseItem.status} />

                        {hasHeaderFlags ? (
                            <div className="case-tags-row">
                                {caseItem.escalated_to_school ? (
                                    <span className="case-tag case-tag--escalated">Đã chuyển về trường</span>
                                ) : null}
                                {caseItem.flagged_unreliable ? (
                                    <span className="case-tag case-tag--flagged">Cần xác minh</span>
                                ) : null}
                                {caseItem.is_witness ? (
                                    <span className="case-tag case-tag--witness">Báo giúp bạn</span>
                                ) : null}
                            </div>
                        ) : null}
                    </div>
                </div>

                <nav className="case-detail-jumpbar" aria-label="Đi nhanh tới mục trong hồ sơ">
                    <button
                        type="button"
                        className="filter-chip"
                        onClick={() => scrollToSection('section-chat-heading')}
                    >
                        Nhắn tin ({activeDetail.messages.length})
                    </button>
                    <button
                        type="button"
                        className="filter-chip"
                        onClick={() => scrollToSection('section-evidence-heading')}
                    >
                        Bằng chứng ({activeDetail.attachments.length})
                    </button>
                    {isCounselor ? (
                        <button
                            type="button"
                            className="filter-chip"
                            onClick={() => scrollToSection('section-counselor-actions')}
                        >
                            Xử lý
                        </button>
                    ) : null}
                    <button
                        type="button"
                        className="filter-chip"
                        onClick={() => scrollToSection('section-restorative-heading')}
                    >
                        {isReadOnlyAdmin
                            ? 'Hỗ trợ (tham khảo)'
                            : `Hỗ trợ (${completedStepsCount}/${RESTORATIVE_WORKFLOW_STEPS.length})`}
                    </button>
                </nav>
            </header>

            <div className="case-detail-sections case-detail-grid">
                <div className="case-detail-primary-col">
                    <section className="detail-section detail-meta-section" aria-label="Tóm tắt hồ sơ">
                        <dl className="case-meta-grid">
                            <div className="case-meta-item">
                                <dt>Mã ẩn danh</dt>
                                <dd>
                                    <span className="font-tabular case-meta-strong">
                                        {caseItem.reporter_anon_code}
                                    </span>
                                    <span className="case-meta-hint">Ẩn danh tính</span>
                                </dd>
                            </div>
                            <div className="case-meta-item">
                                <dt>Trường</dt>
                                <dd>{schoolDisplay}</dd>
                            </div>
                            <div className="case-meta-item">
                                <dt>Loại sự việc</dt>
                                <dd>{getCaseCategoryLabel(caseItem.category)}</dd>
                            </div>
                            <div className="case-meta-item">
                                <dt>Phụ trách</dt>
                                <dd>{assigneeDisplay}</dd>
                            </div>
                            <div className="case-meta-item">
                                <dt>Thời điểm gửi</dt>
                                <dd className="font-tabular case-meta-datetime">
                                    <span>{formatDateTimeVI(caseItem.created_at)}</span>
                                    {caseItem.updated_at && caseItem.updated_at !== caseItem.created_at ? (
                                        <span className="case-meta-subdate">
                                            Cập nhật {formatDateTimeVI(caseItem.updated_at)}
                                        </span>
                                    ) : null}
                                </dd>
                            </div>
                            <div className="case-meta-item">
                                <dt>Hạn phản hồi</dt>
                                <dd className="font-tabular case-meta-datetime">
                                    {caseItem.sla_due_at ? formatDateTimeVI(caseItem.sla_due_at) : 'Không đặt hạn'}
                                </dd>
                            </div>
                        </dl>
                    </section>

                    <section className="detail-section" aria-labelledby="section-context-heading">
                        <h3 id="section-context-heading" className="detail-section-title">
                            Thông tin sự việc
                        </h3>

                        <div className="triage-facts-grid">
                            <div className={`triage-fact${caseItem.imminent_danger ? ' triage-fact--alert' : ''}`}>
                                <span className="triage-fact-label">
                                    <ShieldAlert size={14} className="triage-fact-icon" aria-hidden="true" />
                                    <span>Nguy hiểm ngay</span>
                                </span>
                                <strong className="triage-fact-value">
                                    {caseItem.imminent_danger ? 'Có' : 'Không'}
                                </strong>
                            </div>
                            <div className={`triage-fact${caseItem.repeated ? ' triage-fact--warn' : ''}`}>
                                <span className="triage-fact-label">
                                    <Repeat size={14} className="triage-fact-icon" aria-hidden="true" />
                                    <span>Xảy ra nhiều lần</span>
                                </span>
                                <strong className="triage-fact-value">
                                    {caseItem.repeated ? 'Có' : 'Không'}
                                </strong>
                            </div>
                            <div className={`triage-fact${caseItem.sleep_or_school_fear ? ' triage-fact--warn' : ''}`}>
                                <span className="triage-fact-label">
                                    <Moon size={14} className="triage-fact-icon" aria-hidden="true" />
                                    <span>Mất ngủ hoặc sợ đi học</span>
                                </span>
                                <strong className="triage-fact-value">
                                    {caseItem.sleep_or_school_fear ? 'Có' : 'Không'}
                                </strong>
                            </div>
                            <div className={`triage-fact${caseItem.is_witness ? ' triage-fact--info' : ''}`}>
                                <span className="triage-fact-label">
                                    <Users size={14} className="triage-fact-icon" aria-hidden="true" />
                                    <span>Người gửi</span>
                                </span>
                                <strong className="triage-fact-value">
                                    {caseItem.is_witness ? 'Báo giúp bạn' : 'Người gặp sự việc'}
                                </strong>
                            </div>
                        </div>

                        <dl className="context-detail-list">
                            <div>
                                <dt>Địa điểm</dt>
                                <dd>{caseItem.incident_location?.trim() || 'Chưa ghi địa điểm'}</dd>
                            </div>
                            <div>
                                <dt>Thời gian xảy ra</dt>
                                <dd>{formatOccurredAt(caseItem.occurred_at)}</dd>
                            </div>
                        </dl>

                        <div className="case-description-box">
                            <p className="eyebrow eyebrow-spacer">
                                Nội dung báo cáo
                            </p>
                            <p className="case-description-text">
                                {caseItem.description?.trim() || 'Không có mô tả thêm.'}
                            </p>
                        </div>

                        {caseItem.resolution_note?.trim() ? (
                            <div className="resolution-summary-box">
                                <p className="eyebrow eyebrow-spacer-sm">
                                    Kết quả xử lý{caseItem.closed_at ? ` · Đóng lúc ${formatDateTimeVI(caseItem.closed_at)}` : ''}
                                </p>
                                <p className="case-description-text">{caseItem.resolution_note}</p>
                            </div>
                        ) : null}
                    </section>

                    <CaseEvidenceSection
                        caseCategory={caseItem.category}
                        attachments={activeDetail.attachments}
                    />

                    {isCounselor ? (
                        <CaseTriageSection
                            caseItem={caseItem}
                            school={schoolRecord}
                            assigning={assigning}
                            triageResetNonce={triageResetNonce}
                            detailLoading={loading}
                            loadError={error}
                            triageBusyRef={triageBusyRef}
                            client={client}
                            onSavingChange={setSavingTriage}
                            onClearAssignFeedback={clearAssignFeedback}
                            onReloadTriageConflict={handleTriageConflictReload}
                            onCaseUpdated={onCaseUpdated}
                            onCaseMutationStart={onCaseMutationStart}
                            onMutationError={onMutationError}
                            onDetailUpdated={onDetailUpdated}
                        />
                    ) : null}

                    <section className="detail-section" aria-labelledby="section-restorative-heading">
                        <div className="detail-section-head">
                            <h3
                                id="section-restorative-heading"
                                tabIndex={-1}
                                className="detail-section-title detail-section-title--inline"
                            >
                                <ClipboardCheck size={16} className="icon-accent" aria-hidden="true" />
                                <span>4 bước hỗ trợ</span>
                            </h3>
                            <span className="font-tabular panel-header-count">
                                {isReadOnlyAdmin
                                    ? 'Chỉ tham khảo'
                                    : `${completedStepsCount}/${RESTORATIVE_WORKFLOW_STEPS.length} bước`}
                            </span>
                        </div>

                        {!isReadOnlyAdmin ? (
                            <div className="restorative-progress-track" aria-hidden="true">
                                <div
                                    className="restorative-progress-fill"
                                    style={{ transform: `scaleX(${restorativeProgressPercent / 100})` }}
                                />
                            </div>
                        ) : null}

                        <p className="policy-inline-note policy-spacer">
                            <AlertTriangle size={14} aria-hidden="true" />
                            <span>
                                {isReadOnlyAdmin
                                    ? 'Tham khảo quy trình phục hồi. Không lưu tiến độ của tư vấn viên.'
                                    : isRestorativeSessionPersisted
                                        ? 'Chỉ lưu tạm trong tab này (mất khi đóng tab hoặc đăng xuất). Ghi thêm bước theo dõi 2 tuần vào kết quả xử lý.'
                                        : 'Chỉ lưu tạm trên trang này (mất khi tải lại). Ghi thêm bước theo dõi 2 tuần vào kết quả xử lý.'}
                            </span>
                        </p>

                        {isReadOnlyAdmin ? (
                            <ol className="restorative-checklist restorative-checklist--reference">
                                {RESTORATIVE_WORKFLOW_STEPS.map((step, index) => (
                                    <li key={step.id} className="restorative-step restorative-step--reference">
                                        <div className="restorative-step-label restorative-step-label--readonly">
                                            <span className="restorative-step-index font-tabular" aria-hidden="true">
                                                {index + 1}
                                            </span>
                                            <div>
                                                <div className="restorative-step-title">{step.title}</div>
                                                <div className="restorative-step-guidance">{step.guidance}</div>
                                            </div>
                                        </div>
                                    </li>
                                ))}
                            </ol>
                        ) : (
                            <ul className="restorative-checklist">
                                {RESTORATIVE_WORKFLOW_STEPS.map((step) => {
                                    const checked = Boolean(restorativeSteps[step.id]);
                                    return (
                                        <li
                                            key={step.id}
                                            className={`restorative-step${checked ? ' restorative-step--done' : ''}`}
                                        >
                                            <label className="restorative-step-label">
                                                <input
                                                    type="checkbox"
                                                    checked={checked}
                                                    onChange={() => onToggleRestorativeStep(caseItem.id, step.id)}
                                                />
                                                <div>
                                                    <div className="restorative-step-title">{step.title}</div>
                                                    <div className="restorative-step-guidance">{step.guidance}</div>
                                                </div>
                                            </label>
                                        </li>
                                    );
                                })}
                            </ul>
                        )}
                    </section>
                </div>

                <CaseChatSection
                    caseId={caseItem.id}
                    caseCode={caseItem.case_code}
                    messages={activeDetail.messages}
                    currentUserRole={user.role}
                    isCounselor={isCounselor}
                    isReadOnlyAdmin={isReadOnlyAdmin}
                    isClosed={isClosed}
                    initialDraft={initialChatDraft}
                    onDraftChange={onChatDraftChange}
                    client={client}
                    onReloadCase={handleSoftReloadCase}
                    onCaseMessageSent={onCaseMessageSent}
                    onCaseMutationStart={onCaseMutationStart}
                    onMutationError={onMutationError}
                    onDetailUpdated={onDetailUpdated}
                />
            </div>
        </div>
    );
});

export const CaseDetailPanel = memo(function CaseDetailPanel({
    user,
    selectedCaseId,
    detail,
    loading,
    error,
    schoolsById,
    slaClock,
    initialChatDraft = '',
    onChatDraftChange,
    restorativeSteps,
    isRestorativeSessionPersisted = false,
    onToggleRestorativeStep,
    onRetry,
    onBack,
    onCaseUpdated,
    onCaseMessageSent,
    onCaseMutationStart,
    onMutationError,
    onDetailUpdated,
    client,
}: CaseDetailPanelProps) {
    const activeDetail = detail && detail.case.id === selectedCaseId ? detail : null;
    const caseItem = activeDetail?.case ?? null;
    const backButtonRef = useRef<HTMLButtonElement | null>(null);
    const focusedForCaseIdRef = useRef<string | null>(null);
    const softReloadHandlerRef = useRef<(() => void) | null>(null);

    useEffect(() => {
        if (!selectedCaseId) {
            focusedForCaseIdRef.current = null;
            return;
        }
        if (
            focusedForCaseIdRef.current !== selectedCaseId &&
            backButtonRef.current
        ) {
            backButtonRef.current.focus();
            focusedForCaseIdRef.current = selectedCaseId;
        }
    }, [selectedCaseId, loading, error, activeDetail]);

    return (
        <section
            className="panel case-detail-panel"
            aria-label={caseItem ? `Chi tiết vụ việc ${caseItem.case_code}` : 'Chi tiết vụ việc'}
        >
            <div className="case-detail-topbar">
                <button
                    ref={backButtonRef}
                    type="button"
                    className="btn btn-sm detail-back-btn"
                    onClick={onBack}
                >
                    <ArrowLeft size={14} aria-hidden="true" />
                    <span>Quay lại</span>
                </button>

                {caseItem ? (
                    <div className="case-detail-meta-actions">
                        <span className="detail-audit-note">
                            <Lock size={12} aria-hidden="true" />
                            <span>Lượt xem được ghi lại</span>
                        </span>
                        <button
                            type="button"
                            className="btn btn-ghost btn-xs detail-refresh-btn"
                            onClick={() => (softReloadHandlerRef.current ?? onRetry)()}
                            disabled={loading}
                            aria-label="Làm mới hồ sơ"
                        >
                            <RefreshCw
                                size={13}
                                className={loading ? 'icon-spin' : undefined}
                                aria-hidden="true"
                            />
                            <span>{loading ? 'Đang tải…' : 'Làm mới hồ sơ'}</span>
                        </button>
                    </div>
                ) : null}
            </div>

            {error && !caseItem ? (
                <div className="panel-body">
                    <div className="alert alert-danger" role="alert">
                        <AlertCircle size={18} className="alert-icon" aria-hidden="true" />
                        <div className="alert-body">
                            <div>{error}</div>
                            <button
                                type="button"
                                className="btn btn-sm alert-action-btn"
                                onClick={onRetry}
                            >
                                Thử lại
                            </button>
                        </div>
                    </div>
                </div>
            ) : activeDetail && caseItem ? (
                <CaseDetailContent
                    key={caseItem.id}
                    user={user}
                    activeDetail={activeDetail}
                    caseItem={caseItem}
                    slaClock={slaClock}
                    loading={loading}
                    error={error}
                    schoolsById={schoolsById}
                    initialChatDraft={initialChatDraft}
                    onChatDraftChange={onChatDraftChange}
                    restorativeSteps={restorativeSteps}
                    isRestorativeSessionPersisted={isRestorativeSessionPersisted}
                    onToggleRestorativeStep={onToggleRestorativeStep}
                    onRetry={onRetry}
                    onCaseUpdated={onCaseUpdated}
                    onCaseMessageSent={onCaseMessageSent}
                    onCaseMutationStart={onCaseMutationStart}
                    onMutationError={onMutationError}
                    onDetailUpdated={onDetailUpdated}
                    softReloadHandlerRef={softReloadHandlerRef}
                    client={client}
                />
            ) : (
                <div className="panel-body">
                    <Skeleton variant="detail" label="Đang tải chi tiết…" />
                </div>
            )}
        </section>
    );
});
