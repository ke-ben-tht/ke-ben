import { ShieldPose } from '../../../shared/components/ShieldPose';
import {
    forwardRef,
    memo,
    useCallback,
    useEffect,
    useImperativeHandle,
    useMemo,
    useRef,
    useState,
    type FormEvent,
    type KeyboardEvent,
} from 'react';
import {
    ArrowDown,
    ArrowLeft,
    ArrowUp,
    ChevronRight,
    CircleAlert,
    Hand,
    Info,
    OctagonAlert,
    Pencil,
    Plus,
    RotateCcw,
    ShieldAlert,
    SquarePen,
    TriangleAlert,
    MessageSquareText,
    MessagesSquare,
    Wind,
    X,
    type LucideIcon,
} from 'lucide-react';
import { ApiError, apiClient } from '../../../shared/api/client';
import { useDeviceCapabilities } from '../../../shared/device';
import { useStickToBottom } from '../../../shared/useStickToBottom';
import { isCoarsePointerDevice, isImeComposing, syncTextareaHeight } from '../../../shared/ux';
import type { AITurnResponse, UserProfile } from '../../../shared/types/api';
import {
    aiNickname,
    capUnicodeScalars,
    EMPTY_COMPANION_SESSION,
    formatTime,
    type CompanionFailedSendAttempt,
    type CompanionMessage,
    type CompanionRetryAction,
    type CompanionSessionSnapshot,
    type Tone,
    type WHO5ChatHandoff,
} from '../shared/meta';
import { Hotline111Actions } from '../shared/Hotline111Actions';
import { Notice, Sheet } from '../shared/ui';
import { CompanionAvatar } from '../shared/CompanionAvatar';
import './CompanionView.css';
import './CompanionComposer.css';
import './CompanionProfile.css';

export { CompanionAvatar };

export interface CompanionViewProps {
    user: UserProfile;
    sessionState?: CompanionSessionSnapshot;
    onSessionStateChange?: (next: CompanionSessionSnapshot) => void;
    who5Handoff?: WHO5ChatHandoff | null;
    onWHO5HandoffConsumed?: () => void;
    onUserUpdated?: (user: UserProfile) => void;
    onTriggerRedReport: () => void;
    onOpenReport: (prefilledDescription: string) => void;
    onOpenCases: () => void;
    embedded?: boolean;
    onBack?: () => void;
}

interface CompanionFlow {
    id: string;
    title: string;
    hint: string;
    tone: Tone;
    icon: LucideIcon;
    starterMessage: string;
}

const COMPANION_FLOWS: CompanionFlow[] = [
    {
        id: 'breathing',
        title: 'Thở chậm 4-4-6',
        hint: 'Giảm căng thẳng',
        tone: 'blue',
        icon: Wind,
        starterMessage: 'Hướng dẫn thở chậm 4-4-6.',
    },
    {
        id: 'grounding_54321',
        title: '5-4-3-2-1',
        hint: 'Bình tĩnh lại',
        tone: 'green',
        icon: Hand,
        starterMessage: 'Hướng dẫn bài tập 5-4-3-2-1.',
    },
    {
        id: 'draft_message',
        title: 'Soạn tin nhắn',
        hint: 'Gửi thầy cô',
        tone: 'orange',
        icon: SquarePen,
        starterMessage: 'Giúp mình soạn tin nhắn ngắn gửi thầy cô xin hỗ trợ.',
    },
    {
        id: 'practice_reply',
        title: 'Luyện đáp trả',
        hint: 'Khi bị trêu chọc',
        tone: 'yellow',
        icon: MessageSquareText,
        starterMessage: 'Gợi ý vài câu đáp trả bình tĩnh khi bị trêu chọc.',
    },
];

type RetryAction = CompanionRetryAction;
type FailedSendAttempt = CompanionFailedSendAttempt;

const MAX_MESSAGE_LENGTH = 2000;
const MAX_NICKNAME_LENGTH = 40;
const DEFAULT_COMPANION_NICKNAME = aiNickname(undefined);
const COMPANION_ABOUT_TEXT =
    'Đây là AI, không thay thế chuyên gia. Hội thoại tự xóa khi hết phiên. Khi có nguy hiểm, hệ thống ưu tiên kết nối người lớn hoặc gọi 111.';

function newConversationId(): string {
    if (typeof crypto.randomUUID === 'function') return crypto.randomUUID();
    return Array.from(crypto.getRandomValues(new Uint8Array(16)), (byte) => byte.toString(16).padStart(2, '0')).join('');
}

function retryActionFor(error: unknown): RetryAction {
    if (!(error instanceof ApiError) || error.status !== 409) return 'same_turn';
    const serverMessage = error.serverMessage.trim().toLowerCase();
    if (serverMessage === 'chat session interrupted') return 'new_session_and_turn_id';
    if (serverMessage === 'chat turn id already used') return 'fresh_turn_id';
    return 'same_turn';
}

function isRejectedWHO5HandoffError(error: unknown): boolean {
    if (!(error instanceof ApiError) || error.status !== 400) return false;
    const serverMessage = error.serverMessage.trim().toLowerCase();
    return serverMessage === 'invalid json body' || serverMessage.includes('who5_assessment_id');
}

function sendErrorText(error: unknown): string {
    if (error instanceof ApiError) return error.message;
    if (error instanceof Error && error.name === 'AbortError') return 'Đã dừng.';
    return 'Không gửi được. Thử lại.';
}

interface CompanionComposerHandle {
    reset: () => void;
    loadDraft: (text: string, flow: CompanionFlow | null) => void;
}

export const CompanionView = memo(function CompanionView({
    user,
    sessionState,
    onSessionStateChange,
    who5Handoff = null,
    onWHO5HandoffConsumed,
    onUserUpdated,
    onTriggerRedReport,
    onOpenReport,
    onOpenCases,
    embedded = false,
    onBack,
}: CompanionViewProps) {
    const initialSession = sessionState ?? EMPTY_COMPANION_SESSION;
    const nickname = aiNickname(user.prefs);
    const [messages, setMessages] = useState<CompanionMessage[]>(() => initialSession.messages);
    const [hasDraft, setHasDraft] = useState(() => initialSession.draft.trim() !== '');
    const [pendingMessageId, setPendingMessageId] = useState<string | null>(null);
    const [latestResponse, setLatestResponse] = useState<AITurnResponse | null>(
        () => initialSession.latestResponse,
    );
    const [failedSendAttempt, setFailedSendAttempt] = useState<FailedSendAttempt | null>(
        () => initialSession.failedSendAttempt,
    );
    const [showsProfile, setShowsProfile] = useState(false);
    const [confirmsNewSession, setConfirmsNewSession] = useState(false);

    const previousUserIdRef = useRef(user.id);
    const sessionIdRef = useRef<string | null>(initialSession.sessionId);
    const draftRef = useRef<{ text: string; flowId: string | null }>({
        text: initialSession.draft,
        flowId: initialSession.draftFlowId,
    });
    const messagesRef = useRef(messages);
    messagesRef.current = messages;
    const latestResponseRef = useRef(latestResponse);
    latestResponseRef.current = latestResponse;
    const failedSendAttemptRef = useRef(failedSendAttempt);
    failedSendAttemptRef.current = failedSendAttempt;
    const pendingAttemptRef = useRef<{
        message: CompanionMessage;
        flow: string;
        turnId: string;
        who5AssessmentId?: string;
    } | null>(null);
    const consumedWHO5HandoffRef = useRef<string | null>(null);
    const onWHO5HandoffConsumedRef = useRef(onWHO5HandoffConsumed);
    onWHO5HandoffConsumedRef.current = onWHO5HandoffConsumed;
    const onSessionStateChangeRef = useRef(onSessionStateChange);
    onSessionStateChangeRef.current = onSessionStateChange;
    const lastSyncedSnapshotRef = useRef<CompanionSessionSnapshot>(initialSession);
    const requestRef = useRef<AbortController | null>(null);
    const {
        setContainer: setTranscript,
        endRef: transcriptEndRef,
        isPinned: isNearBottom,
        scrollToBottom: scrollTranscriptToBottom,
    } = useStickToBottom<HTMLDivElement>();
    const composerHandleRef = useRef<CompanionComposerHandle | null>(null);
    const crisisTitleRef = useRef<HTMLHeadingElement>(null);
    const hasDraftRef = useRef(hasDraft);
    hasDraftRef.current = hasDraft;

    const isRedCrisisActive = Boolean(latestResponse && (latestResponse.create_red_case || latestResponse.level === 'red'));
    const isTurnLimitReached =
        latestResponse?.turn_limit_reached === true ||
        (latestResponse !== null &&
            latestResponse.max_turns > 0 &&
            latestResponse.turn >= latestResponse.max_turns);
    const isConversationClosed = isRedCrisisActive || isTurnLimitReached;
    const canSend = !isConversationClosed && pendingMessageId === null && failedSendAttempt === null;
    const hasConversation = messages.length > 0 || latestResponse !== null || hasDraft;
    const isConversationClosedRef = useRef(isConversationClosed);
    isConversationClosedRef.current = isConversationClosed;
    const canSendRef = useRef(canSend);
    canSendRef.current = canSend;
    const nicknameRef = useRef(nickname);
    nicknameRef.current = nickname;

    const emitSessionSnapshot = useCallback((overrides?: Partial<CompanionSessionSnapshot>) => {
        const next: CompanionSessionSnapshot = {
            sessionId: sessionIdRef.current,
            messages: messagesRef.current,
            latestResponse: latestResponseRef.current,
            failedSendAttempt: failedSendAttemptRef.current,
            draft: draftRef.current.text,
            draftFlowId: draftRef.current.flowId,
            ...overrides,
        };
        const prev = lastSyncedSnapshotRef.current;
        if (
            prev.sessionId === next.sessionId &&
            prev.messages === next.messages &&
            prev.latestResponse === next.latestResponse &&
            prev.failedSendAttempt === next.failedSendAttempt &&
            prev.draft === next.draft &&
            prev.draftFlowId === next.draftFlowId
        ) {
            return;
        }
        lastSyncedSnapshotRef.current = next;
        onSessionStateChangeRef.current?.(next);
    }, []);

    const handleDraftSnapshotChange = useCallback((text: string, flowId: string | null) => {
        draftRef.current = { text, flowId };
    }, []);

    useEffect(() => {
        emitSessionSnapshot();
    }, [emitSessionSnapshot, failedSendAttempt, latestResponse, messages]);

    useEffect(
        () => () => {
            const activeRequest = requestRef.current;
            const pendingAttempt = pendingAttemptRef.current;
            if (activeRequest) {
                requestRef.current = null;
                pendingAttemptRef.current = null;
                activeRequest.abort();
            }
            emitSessionSnapshot(
                activeRequest && pendingAttempt
                    ? {
                          failedSendAttempt: {
                              ...pendingAttempt,
                              retryAction: 'same_turn',
                              error: 'Đã dừng.',
                          },
                      }
                    : undefined,
            );
        },
        [emitSessionSnapshot],
    );

    useEffect(() => {
        if (!isRedCrisisActive) return;
        scrollTranscriptToBottom(true);
        crisisTitleRef.current?.focus();
    }, [isRedCrisisActive, scrollTranscriptToBottom]);

    const prefilledReportDraft = useMemo(() => {
        if (latestResponse?.flow !== 'draft_message') return '';
        for (let index = messages.length - 1; index >= 0; index -= 1) {
            if (messages[index].role === 'assistant') return messages[index].text;
        }
        return '';
    }, [latestResponse?.flow, messages]);

    const send = useCallback(
        async (
            message: CompanionMessage,
            flow: string,
            turnId: string = newConversationId(),
            who5AssessmentId?: string,
        ) => {
            if (isConversationClosedRef.current || requestRef.current) return;
            setFailedSendAttempt(null);
            setPendingMessageId(message.id);

            const sessionId = sessionIdRef.current ?? newConversationId();
            sessionIdRef.current = sessionId;
            let activeWHO5AssessmentId = who5AssessmentId?.trim() || undefined;
            pendingAttemptRef.current = {
                message,
                flow,
                turnId,
                who5AssessmentId: activeWHO5AssessmentId,
            };
            const controller = new AbortController();
            requestRef.current = controller;

            const basePayload = {
                session_id: sessionId,
                turn_id: turnId,
                message: message.text,
                flow,
                ai_nickname: nicknameRef.current,
            };

            try {
                let response: AITurnResponse;
                try {
                    response = await apiClient.aiTurn(
                        activeWHO5AssessmentId
                            ? { ...basePayload, who5_assessment_id: activeWHO5AssessmentId }
                            : basePayload,
                        controller.signal,
                    );
                } catch (turnError) {
                    if (
                        !activeWHO5AssessmentId ||
                        !isRejectedWHO5HandoffError(turnError) ||
                        requestRef.current !== controller
                    ) {
                        throw turnError;
                    }
                    activeWHO5AssessmentId = undefined;
                    pendingAttemptRef.current = { message, flow, turnId };
                    response = await apiClient.aiTurn(basePayload, controller.signal);
                }
                if (requestRef.current !== controller) return;
                const isRed = response.create_red_case || response.level === 'red';
                setLatestResponse(response);
                sessionIdRef.current = isRed ? null : response.session_id;
                if (response.reply) {
                    setMessages((current) => [
                        ...current,
                        { id: newConversationId(), role: 'assistant', text: response.reply, createdAt: new Date().toISOString() },
                    ]);
                }
            } catch (error) {
                if (requestRef.current !== controller) return;
                const retryAction = retryActionFor(error);
                if (retryAction === 'new_session_and_turn_id') sessionIdRef.current = null;
                setFailedSendAttempt({
                    message,
                    flow,
                    turnId,
                    who5AssessmentId: activeWHO5AssessmentId,
                    retryAction,
                    error: sendErrorText(error),
                });
            } finally {
                if (requestRef.current === controller) {
                    requestRef.current = null;
                    pendingAttemptRef.current = null;
                    setPendingMessageId(null);
                }
            }
        },
        [],
    );

    const sendUserMessage = useCallback(
        (text: string, flow: string, who5AssessmentId?: string): boolean => {
            if (isConversationClosedRef.current || requestRef.current) return false;
            const message: CompanionMessage = {
                id: newConversationId(),
                role: 'user',
                text,
                createdAt: new Date().toISOString(),
            };
            setMessages((current) => [...current, message]);
            scrollTranscriptToBottom();
            setHasDraft(false);
            composerHandleRef.current?.reset();
            void send(message, flow, newConversationId(), who5AssessmentId);
            return true;
        },
        [scrollTranscriptToBottom, send],
    );

    const startGuidedFlow = useCallback(
        (flow: CompanionFlow): boolean => {
            if (!canSendRef.current || requestRef.current) return false;
            return sendUserMessage(flow.starterMessage, flow.id);
        },
        [sendUserMessage],
    );

    const retry = useCallback(
        (attempt: FailedSendAttempt) => {
            if (isConversationClosedRef.current || requestRef.current) return;
            if (attempt.retryAction === 'new_session_and_turn_id') sessionIdRef.current = null;
            const turnId = attempt.retryAction === 'same_turn' ? attempt.turnId : newConversationId();
            scrollTranscriptToBottom();
            void send(attempt.message, attempt.flow, turnId, attempt.who5AssessmentId);
        },
        [scrollTranscriptToBottom, send],
    );

    const removeFailedMessage = useCallback((attempt: FailedSendAttempt) => {
        setMessages((current) => current.filter((message) => message.id !== attempt.message.id));
        setFailedSendAttempt(null);
    }, []);

    const editFailedMessage = useCallback(
        (attempt: FailedSendAttempt) => {
            if (hasDraftRef.current) return;
            composerHandleRef.current?.loadDraft(
                attempt.message.text,
                COMPANION_FLOWS.find((flow) => flow.id === attempt.flow) ?? null,
            );
            removeFailedMessage(attempt);
        },
        [removeFailedMessage],
    );

    const stopWaiting = useCallback(() => {
        requestRef.current?.abort();
    }, []);

    const startNewSession = useCallback(() => {
        const inFlight = requestRef.current;
        requestRef.current = null;
        pendingAttemptRef.current = null;
        inFlight?.abort();
        sessionIdRef.current = null;
        draftRef.current = { text: '', flowId: null };
        messagesRef.current = [];
        latestResponseRef.current = null;
        failedSendAttemptRef.current = null;
        lastSyncedSnapshotRef.current = EMPTY_COMPANION_SESSION;
        setMessages([]);
        setLatestResponse(null);
        setHasDraft(false);
        composerHandleRef.current?.reset();
        setPendingMessageId(null);
        setFailedSendAttempt(null);
        setShowsProfile(false);
        setConfirmsNewSession(false);
        onSessionStateChangeRef.current?.(EMPTY_COMPANION_SESSION);
    }, []);

    useEffect(() => {
        if (previousUserIdRef.current === user.id) return;
        previousUserIdRef.current = user.id;
        consumedWHO5HandoffRef.current = null;
        startNewSession();
    }, [startNewSession, user.id]);

    useEffect(() => {
        if (!who5Handoff) return;
        const handoffKey = `${who5Handoff.assessmentId}:${who5Handoff.openerMessage}`;
        if (consumedWHO5HandoffRef.current === handoffKey) return;
        consumedWHO5HandoffRef.current = handoffKey;
        const opener = who5Handoff.openerMessage.trim();
        if (!opener) {
            onWHO5HandoffConsumedRef.current?.();
            return;
        }
        startNewSession();
        isConversationClosedRef.current = false;
        sendUserMessage(opener, 'auto', who5Handoff.assessmentId);
        onWHO5HandoffConsumedRef.current?.();
    }, [sendUserMessage, startNewSession, who5Handoff]);

    const openProfile = useCallback(() => {
        setShowsProfile(true);
    }, []);

    const remainingTurns = latestResponse ? latestResponse.max_turns - latestResponse.turn : null;

    return (
        <div className={embedded ? 'st-ai st-ai--embedded' : 'st-page st-ai'}>
            <header className={embedded ? 'st-friends-chat-head st-ai-head' : 'st-page-head st-ai-head'}>
                {embedded && onBack ? (
                    <button
                        type="button"
                        className="st-icon-btn st-friends-mobile-back"
                        aria-label="Quay lại danh sách bạn bè"
                        onClick={onBack}
                    >
                        <ArrowLeft size={18} aria-hidden="true" />
                    </button>
                ) : null}
                <div className="st-ai-identity">
                    <CompanionAvatar size={embedded ? 42 : 44} showsOnlineDot />
                    <div className="st-ai-identity-copy">
                        {embedded ? (
                            <h2 className="st-friends-chat-name st-ai-identity-name">{nickname}</h2>
                        ) : (
                            <h1 className="st-page-title st-ai-identity-name">{nickname}</h1>
                        )}
                        <p
                            className={embedded ? 'st-friends-chat-subtitle' : 'st-page-subtitle'}
                            id="st-ai-identity-subtitle"
                        >
                            AI đồng hành · Tự xóa khi hết phiên
                        </p>
                    </div>
                </div>
                <div className="st-ai-head-actions">
                    {!isConversationClosed && remainingTurns !== null && remainingTurns > 0 && remainingTurns <= 3 ? (
                        <span className="st-ai-turn-pill st-mono">Còn {remainingTurns} lượt</span>
                    ) : null}
                    <button
                        type="button"
                        className="st-icon-btn st-ai-info-btn"
                        onClick={openProfile}
                        aria-label="Thông tin AI"
                        aria-haspopup="dialog"
                        title="Thông tin AI"
                    >
                        <Info size={20} aria-hidden="true" />
                    </button>
                </div>
            </header>

            <div className="st-ai-stage">
                <div className="st-ai-transcript-wrap">
                    <div
                        ref={setTranscript}
                        className="st-ai-transcript"
                        data-scroll-contain={embedded ? true : undefined}
                    >
                        {messages.length === 0 && pendingMessageId === null && !isConversationClosed ? (
                            <div className="st-ai-welcome">
                                <ShieldPose pose="listen" size={88} />
                                <p className="st-ai-welcome-title">Hôm nay bạn thế nào?</p>
                                <FlowStarters disabled={!canSend} onSelect={startGuidedFlow} />
                            </div>
                        ) : (
                            <CompanionMessageLog
                                messages={messages}
                                nickname={nickname}
                                failedSendAttempt={failedSendAttempt}
                                editFailedDisabled={failedSendAttempt !== null ? hasDraft : false}
                                onRemoveFailed={removeFailedMessage}
                                onEditFailed={editFailedMessage}
                                onRetry={retry}
                            />
                        )}

                        {pendingMessageId !== null ? (
                            <div className="st-ai-typing">
                                <span className="sr-only" role="status" aria-live="polite">
                                    {`${nickname} đang trả lời…`}
                                </span>
                                <ShieldPose pose="listen" size={32} />
                                <span className="st-ai-typing-dots" aria-hidden="true">
                                    <span />
                                    <span />
                                    <span />
                                </span>
                                <button type="button" className="st-btn st-btn--ghost st-ai-stop" onClick={stopWaiting}>
                                    Dừng
                                </button>
                            </div>
                        ) : null}

                        {pendingMessageId === null && failedSendAttempt === null && latestResponse ? (
                            isRedCrisisActive ? (
                                <section className="st-ai-crisis st-tone-red" role="alert" aria-labelledby="st-ai-crisis-title">
                                    <h2 className="st-ai-crisis-title" id="st-ai-crisis-title" ref={crisisTitleRef} tabIndex={-1}>
                                        <OctagonAlert size={24} aria-hidden="true" />
                                        Cần hỗ trợ ngay
                                    </h2>
                                    <p>Gọi 111 hoặc tìm người lớn gần nhất ngay.</p>
                                    <CrisisActions hotline={latestResponse.hotline} onTriggerRedReport={onTriggerRedReport} />
                                </section>
                            ) : isTurnLimitReached ? (
                                <section className="st-ai-card st-tone-blue" aria-labelledby="st-ai-limit-title">
                                    <h2 className="st-section-title" id="st-ai-limit-title">
                                        Hết lượt phiên này
                                    </h2>
                                    <div className="st-well-actions">
                                        <button
                                            type="button"
                                            className="st-btn st-btn--primary"
                                            onClick={() => onOpenReport(prefilledReportDraft)}
                                        >
                                            Nhắn tư vấn viên
                                        </button>
                                        <button type="button" className="st-btn" onClick={() => setConfirmsNewSession(true)}>
                                            Phiên mới
                                        </button>
                                    </div>
                                </section>
                            ) : latestResponse.suggest_counselor ? (
                                <div className="st-well-actions st-ai-counselor">
                                    <button
                                        type="button"
                                        className="st-btn st-btn--primary"
                                        onClick={() => onOpenReport(prefilledReportDraft)}
                                    >
                                        <MessagesSquare size={16} aria-hidden="true" />
                                        Nhắn tư vấn viên
                                    </button>
                                    <button type="button" className="st-btn st-btn--ghost" onClick={onOpenCases}>
                                        Xem hồ sơ
                                    </button>
                                </div>
                            ) : null
                        ) : null}

                        <div ref={transcriptEndRef} className="st-ai-end" aria-hidden="true" />
                    </div>
                    {!isNearBottom && messages.length > 0 ? (
                        <button
                            type="button"
                            className="st-btn st-btn--primary st-btn--sm st-ai-jump"
                            aria-label="Đến tin nhắn mới nhất"
                            onClick={() => scrollTranscriptToBottom(false)}
                        >
                            <ArrowDown size={14} aria-hidden="true" />
                            Mới nhất
                        </button>
                    ) : null}
                </div>

                {!isConversationClosed ? (
                    <CompanionComposer
                        ref={composerHandleRef}
                        initialDraft={draftRef.current.text}
                        initialDraftFlowId={draftRef.current.flowId}
                        canSend={canSend}
                        onSendText={sendUserMessage}
                        onStartGuidedFlow={startGuidedFlow}
                        onHasDraftChange={setHasDraft}
                        onDraftSnapshotChange={handleDraftSnapshotChange}
                    />
                ) : null}
            </div>

            {showsProfile ? (
                <CompanionProfileSheet
                    user={user}
                    isSending={pendingMessageId !== null}
                    hasConversation={hasConversation}
                    onClose={() => setShowsProfile(false)}
                    onUserUpdated={onUserUpdated}
                    onStartNewSession={startNewSession}
                />
            ) : null}

            {confirmsNewSession ? (
                <Sheet
                    title="Tạo phiên mới?"
                    onClose={() => setConfirmsNewSession(false)}
                    footer={
                        <>
                            <button type="button" className="st-btn" onClick={() => setConfirmsNewSession(false)}>
                                Hủy
                            </button>
                            <button type="button" className="st-btn st-btn--primary" onClick={startNewSession}>
                                Phiên mới
                            </button>
                        </>
                    }
                >
                    <p>Xóa tin nhắn và bản nháp hiện tại.</p>
                </Sheet>
            ) : null}
        </div>
    );
});

const CompanionMessageItem = memo(function CompanionMessageItem({
    message,
    nickname,
    isGrouped,
    failedSendAttempt,
    editFailedDisabled,
    onRemoveFailed,
    onEditFailed,
    onRetry,
}: {
    message: CompanionMessage;
    nickname: string;
    isGrouped: boolean;
    failedSendAttempt: FailedSendAttempt | null;
    editFailedDisabled: boolean;
    onRemoveFailed: (attempt: FailedSendAttempt) => void;
    onEditFailed: (attempt: FailedSendAttempt) => void;
    onRetry: (attempt: FailedSendAttempt) => void;
}) {
    return (
        <div className={`st-ai-message${isGrouped ? ' is-grouped' : ''}`}>
            <Bubble
                text={message.text}
                sender={message.role === 'user' ? 'Bạn' : nickname}
                time={formatTime(message.createdAt)}
                isOutgoing={message.role === 'user'}
                showHeader={!isGrouped}
            />
            {failedSendAttempt ? (
                <div className="st-ai-failed" role="alert">
                    <p className="st-ai-failed-error">
                        <CircleAlert size={15} aria-hidden="true" />
                        {failedSendAttempt.error}
                    </p>
                    <div className="st-ai-failed-actions">
                        <button
                            type="button"
                            className="st-btn st-btn--ghost"
                            onClick={() => onRemoveFailed(failedSendAttempt)}
                        >
                            Bỏ
                        </button>
                        <button
                            type="button"
                            className="st-btn st-btn--ghost"
                            disabled={editFailedDisabled}
                            onClick={() => onEditFailed(failedSendAttempt)}
                        >
                            Sửa
                        </button>
                        <button
                            type="button"
                            className="st-btn st-btn--tinted"
                            onClick={() => onRetry(failedSendAttempt)}
                        >
                            Gửi lại
                        </button>
                    </div>
                </div>
            ) : null}
        </div>
    );
});

const CompanionMessageLog = memo(function CompanionMessageLog({
    messages,
    nickname,
    failedSendAttempt,
    editFailedDisabled,
    onRemoveFailed,
    onEditFailed,
    onRetry,
}: {
    messages: CompanionMessage[];
    nickname: string;
    failedSendAttempt: FailedSendAttempt | null;
    editFailedDisabled: boolean;
    onRemoveFailed: (attempt: FailedSendAttempt) => void;
    onEditFailed: (attempt: FailedSendAttempt) => void;
    onRetry: (attempt: FailedSendAttempt) => void;
}) {
    return (
        <div className="st-ai-log" role="log" aria-live="polite" aria-label={`Trò chuyện với ${nickname}`}>
            {messages.map((message, index) => {
                const previous = index > 0 ? messages[index - 1] : null;
                const isGrouped = previous?.role === message.role;
                const isFailed = failedSendAttempt?.message.id === message.id;
                return (
                    <CompanionMessageItem
                        key={message.id}
                        message={message}
                        nickname={nickname}
                        isGrouped={isGrouped}
                        failedSendAttempt={isFailed ? failedSendAttempt : null}
                        editFailedDisabled={editFailedDisabled}
                        onRemoveFailed={onRemoveFailed}
                        onEditFailed={onEditFailed}
                        onRetry={onRetry}
                    />
                );
            })}
        </div>
    );
});

const CompanionComposer = memo(
    forwardRef<
        CompanionComposerHandle,
        {
            initialDraft: string;
            initialDraftFlowId: string | null;
            canSend: boolean;
            onSendText: (text: string, flow: string) => boolean;
            onStartGuidedFlow: (flow: CompanionFlow) => boolean;
            onHasDraftChange: (hasDraft: boolean) => void;
            onDraftSnapshotChange: (text: string, flowId: string | null) => void;
        }
    >(function CompanionComposer(
        {
            initialDraft,
            initialDraftFlowId,
            canSend,
            onSendText,
            onStartGuidedFlow,
            onHasDraftChange,
            onDraftSnapshotChange,
        },
        ref,
    ) {
        const [draftMessage, setDraftMessage] = useState(initialDraft);
        const [draftFlow, setDraftFlow] = useState<CompanionFlow | null>(
            () => COMPANION_FLOWS.find((flow) => flow.id === initialDraftFlowId) ?? null,
        );
        const [showsFlowPicker, setShowsFlowPicker] = useState(false);
        const composerRef = useRef<HTMLTextAreaElement>(null);
        const prevHasDraftRef = useRef(initialDraft.trim() !== '');

        const syncHasDraft = useCallback(
            (value: string) => {
                const nextHasDraft = value.trim() !== '';
                if (nextHasDraft !== prevHasDraftRef.current) {
                    prevHasDraftRef.current = nextHasDraft;
                    onHasDraftChange(nextHasDraft);
                }
            },
            [onHasDraftChange],
        );

        useImperativeHandle(
            ref,
            () => ({
                reset() {
                    setDraftMessage('');
                    setDraftFlow(null);
                    setShowsFlowPicker(false);
                    syncHasDraft('');
                    onDraftSnapshotChange('', null);
                },
                loadDraft(text: string, flow: CompanionFlow | null) {
                    setDraftMessage(text);
                    setDraftFlow(flow);
                    syncHasDraft(text);
                    onDraftSnapshotChange(text, flow?.id ?? null);
                    composerRef.current?.focus();
                },
            }),
            [onDraftSnapshotChange, syncHasDraft],
        );

        const draftText = draftMessage.trim();
        const draftScalarCount = draftMessage.length > 1600 ? Array.from(draftMessage).length : draftMessage.length;

        useEffect(() => {
            syncTextareaHeight(composerRef.current, 160);
        }, [draftMessage]);

        const sendDraft = () => {
            if (!canSend || !draftText) return;
            const flow = draftFlow && draftFlow.starterMessage === draftText ? draftFlow.id : 'auto';
            if (!onSendText(draftText, flow)) return;
            setDraftMessage('');
            setDraftFlow(null);
            setShowsFlowPicker(false);
            syncHasDraft('');
            onDraftSnapshotChange('', null);
        };

        const handleComposerKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
            if (
                event.key !== 'Enter' ||
                event.shiftKey ||
                event.repeat ||
                isImeComposing(event) ||
                isCoarsePointerDevice()
            ) {
                return;
            }
            event.preventDefault();
            sendDraft();
        };

        return (
            <form
                className="st-ai-composer"
                data-covers-scroll-end
                onSubmit={(event) => {
                    event.preventDefault();
                    sendDraft();
                }}
            >
                <div className="st-ai-composer-inner">
                    {showsFlowPicker ? (
                        <div className="st-ai-flow-chips" role="group" aria-label="Gợi ý nhanh">
                            {COMPANION_FLOWS.map((flow) => (
                                <button
                                    key={flow.id}
                                    type="button"
                                    className="st-ai-flow-chip"
                                    disabled={!canSend}
                                    onClick={() => {
                                        if (!onStartGuidedFlow(flow)) return;
                                        setDraftMessage('');
                                        setDraftFlow(null);
                                        setShowsFlowPicker(false);
                                        syncHasDraft('');
                                        onDraftSnapshotChange('', null);
                                    }}
                                >
                                    <flow.icon size={15} aria-hidden="true" />
                                    {flow.title}
                                </button>
                            ))}
                        </div>
                    ) : null}
                    <div className="st-ai-composer-pill">
                        <button
                            type="button"
                            className={`st-ai-plus${showsFlowPicker ? ' is-open' : ''}`}
                            aria-label="Gợi ý nhanh"
                            aria-expanded={showsFlowPicker}
                            disabled={!canSend}
                            onClick={() => setShowsFlowPicker((current) => !current)}
                        >
                            <Plus size={19} aria-hidden="true" />
                        </button>
                        <textarea
                            ref={composerRef}
                            className="st-ai-input"
                            rows={1}
                            value={draftMessage}
                            placeholder="Nhập tin nhắn…"
                            aria-label="Soạn tin nhắn"
                            onChange={(event) => {
                                const nextValue = capUnicodeScalars(event.target.value, MAX_MESSAGE_LENGTH);
                                const nextFlow = nextValue.trim() ? draftFlow : null;
                                setDraftMessage(nextValue);
                                if (!nextValue.trim()) setDraftFlow(null);
                                syncHasDraft(nextValue);
                                onDraftSnapshotChange(nextValue, nextFlow?.id ?? null);
                            }}
                            onKeyDown={handleComposerKeyDown}
                        />
                        <button
                            type="submit"
                            className="st-ai-send"
                            aria-label="Gửi tin nhắn"
                            disabled={!canSend || !draftText}
                        >
                            <ArrowUp size={18} strokeWidth={2.5} aria-hidden="true" />
                        </button>
                    </div>
                    {draftScalarCount > 1600 ? (
                        <p className="st-hint st-ai-char-count st-mono">
                            {draftScalarCount}/{MAX_MESSAGE_LENGTH}
                        </p>
                    ) : null}
                </div>
            </form>
        );
    }),
);

function CompanionProfileSheet({
    user,
    isSending,
    hasConversation,
    onClose,
    onUserUpdated,
    onStartNewSession,
}: {
    user: UserProfile;
    isSending: boolean;
    hasConversation: boolean;
    onClose: () => void;
    onUserUpdated?: (user: UserProfile) => void;
    onStartNewSession: () => void;
}) {
    const nickname = aiNickname(user.prefs);
    const savedNickname = user.prefs?.ai_nickname?.trim() ?? '';
    const [mode, setMode] = useState<'overview' | 'rename'>('overview');
    const [nicknameDraft, setNicknameDraft] = useState(user.prefs?.ai_nickname ?? '');
    const [isSavingNickname, setIsSavingNickname] = useState(false);
    const savingRef = useRef(false);
    const isMountedRef = useRef(true);
    const [renameError, setRenameError] = useState<string | null>(null);
    const [confirmingNewSession, setConfirmingNewSession] = useState(false);
    const renameRowBtnRef = useRef<HTMLButtonElement>(null);
    const restoreFocusToRenameRef = useRef(false);

    useEffect(() => {
        if (mode === 'overview' && restoreFocusToRenameRef.current) {
            restoreFocusToRenameRef.current = false;
            renameRowBtnRef.current?.focus();
        }
    }, [mode]);

    useEffect(() => {
        isMountedRef.current = true;
        return () => {
            isMountedRef.current = false;
        };
    }, []);

    const cleanedNickname = nicknameDraft.trim();
    const previewName = cleanedNickname || DEFAULT_COMPANION_NICKNAME;
    const charCount = Array.from(cleanedNickname).length;
    const isTooLong = charCount > MAX_NICKNAME_LENGTH;
    const canSaveNickname = !isSavingNickname && !isTooLong && cleanedNickname !== savedNickname;
    const canStartNewSession = !isSending && hasConversation;

    function openRename() {
        setNicknameDraft(user.prefs?.ai_nickname ?? '');
        setRenameError(null);
        setConfirmingNewSession(false);
        setMode('rename');
    }

    function handleClose() {
        if (isSavingNickname || savingRef.current) return;
        onClose();
    }

    async function handleSaveNickname(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();
        if (!canSaveNickname || savingRef.current) return;
        savingRef.current = true;
        setIsSavingNickname(true);
        setRenameError(null);
        try {
            const updated = await apiClient.updatePreferences({
                ai_nickname: cleanedNickname,
            });
            if (!isMountedRef.current) return;
            onUserUpdated?.(updated);
            setMode('overview');
        } catch (error) {
            if (!isMountedRef.current) return;
            setRenameError(error instanceof ApiError ? error.message : 'Không lưu được tên.');
        } finally {
            savingRef.current = false;
            if (isMountedRef.current) {
                setIsSavingNickname(false);
            }
        }
    }

    if (mode === 'rename') {
        return (
            <Sheet title="Đổi tên AI" onClose={handleClose} closeLabel="Đóng" preventClose={isSavingNickname}>
                <div className="st-ai-profile">
                    <button
                        type="button"
                        className="st-btn st-btn--ghost st-ai-profile-back"
                        onClick={() => {
                            restoreFocusToRenameRef.current = true;
                            setMode('overview');
                        }}
                        disabled={isSavingNickname}
                    >
                        <ArrowLeft size={16} aria-hidden="true" />
                        Quay lại
                    </button>

                    <div className="st-ai-profile-hero">
                        <CompanionAvatar size={72} showsOnlineDot />
                        <h3 className="st-ai-profile-name">{previewName}</h3>
                        <p className="st-ai-profile-status">Trợ lý AI</p>
                    </div>

                    <form className="st-ai-rename-form" onSubmit={handleSaveNickname} noValidate>
                        <div className="st-field">
                            <label className="st-label" htmlFor="st-ai-rename-input">
                                Tên AI
                            </label>
                            <div className={`st-ai-rename-input-wrap${isTooLong ? ' is-error' : ''}`}>
                                <input
                                    id="st-ai-rename-input"
                                    className="st-input st-ai-rename-input"
                                    placeholder={DEFAULT_COMPANION_NICKNAME}
                                    value={nicknameDraft}
                                    disabled={isSavingNickname}
                                    autoFocus
                                    onChange={(event) => {
                                        setNicknameDraft(event.target.value);
                                        setRenameError(null);
                                    }}
                                    aria-invalid={isTooLong}
                                    aria-describedby="st-ai-rename-hint"
                                />
                                {nicknameDraft !== '' && !isSavingNickname ? (
                                    <button
                                        type="button"
                                        className="st-ai-rename-clear"
                                        onClick={() => {
                                            setNicknameDraft('');
                                            setRenameError(null);
                                        }}
                                        aria-label="Xóa tên đang nhập"
                                    >
                                        <X size={16} aria-hidden="true" />
                                    </button>
                                ) : null}
                            </div>
                            <div className="st-ai-rename-meta">
                                <p className={`st-hint${isTooLong ? ' st-hint--error' : ''}`} id="st-ai-rename-hint">
                                    {isTooLong ? `Tối đa ${MAX_NICKNAME_LENGTH} ký tự.` : 'Để trống sẽ dùng tên mặc định.'}
                                </p>
                                <span className={`st-hint st-mono${isTooLong ? ' st-hint--error' : ''}`}>
                                    {charCount}/{MAX_NICKNAME_LENGTH}
                                </span>
                            </div>
                        </div>

                        {renameError ? (
                            <Notice tone="red" icon={TriangleAlert} role="alert">
                                <p>{renameError}</p>
                            </Notice>
                        ) : null}

                        <div className="st-ai-rename-actions">
                            <button
                                type="submit"
                                className="st-btn st-btn--primary st-btn--block"
                                disabled={!canSaveNickname}
                            >
                                {isSavingNickname ? 'Đang lưu…' : 'Lưu tên'}
                            </button>
                            {cleanedNickname !== '' ? (
                                <button
                                    type="button"
                                    className="st-btn st-btn--ghost st-btn--block"
                                    disabled={isSavingNickname}
                                    onClick={() => {
                                        setNicknameDraft('');
                                        setRenameError(null);
                                    }}
                                >
                                    Dùng mặc định
                                </button>
                            ) : null}
                        </div>
                    </form>
                </div>
            </Sheet>
        );
    }

    return (
        <Sheet title="Thông tin AI" onClose={handleClose} closeLabel="Xong">
            <div className="st-ai-profile">
                <div className="st-ai-profile-hero">
                    <CompanionAvatar size={76} showsOnlineDot />
                    <h3 className="st-ai-profile-name">{nickname}</h3>
                    <p className="st-ai-profile-status">AI · Tự xóa khi hết phiên</p>
                </div>

                <section className="st-ai-profile-group" aria-labelledby="st-ai-profile-customize">
                    <h4 className="st-ai-profile-heading" id="st-ai-profile-customize">
                        Tùy chỉnh
                    </h4>
                    <button
                        ref={renameRowBtnRef}
                        type="button"
                        className="st-ai-profile-row"
                        onClick={openRename}
                        disabled={isSending}
                    >
                        <span className="st-ai-profile-badge st-tone-blue" aria-hidden="true">
                            <Pencil size={17} />
                        </span>
                        <span className="st-ai-profile-row-copy">
                            <span className="st-ai-profile-row-title">Đổi tên AI</span>
                            <span className="st-ai-profile-row-sub">{nickname}</span>
                        </span>
                        <ChevronRight size={17} className="st-ai-profile-row-chevron" aria-hidden="true" />
                    </button>
                </section>

                <section className="st-ai-profile-group" aria-labelledby="st-ai-profile-session">
                    <h4 className="st-ai-profile-heading" id="st-ai-profile-session">
                        Phiên chat
                    </h4>
                    {confirmingNewSession ? (
                        <div className="st-ai-profile-confirm" role="group" aria-label="Xác nhận tạo phiên mới">
                            <p>Xóa tin nhắn và bản nháp hiện tại.</p>
                            <div className="st-ai-profile-confirm-actions">
                                <button
                                    type="button"
                                    className="st-btn"
                                    onClick={() => setConfirmingNewSession(false)}
                                >
                                    Hủy
                                </button>
                                <button
                                    type="button"
                                    className="st-btn st-btn--danger"
                                    onClick={onStartNewSession}
                                >
                                    Phiên mới
                                </button>
                            </div>
                        </div>
                    ) : (
                        <button
                            type="button"
                            className={`st-ai-profile-row${canStartNewSession ? ' is-danger' : ''}`}
                            onClick={() => setConfirmingNewSession(true)}
                            disabled={!canStartNewSession}
                        >
                            <span
                                className={`st-ai-profile-badge ${canStartNewSession ? 'st-tone-red' : 'st-tone-neutral'}`}
                                aria-hidden="true"
                            >
                                <RotateCcw size={17} />
                            </span>
                            <span className="st-ai-profile-row-copy">
                                <span className="st-ai-profile-row-title">Phiên mới</span>
                                <span className="st-ai-profile-row-sub">
                                    {hasConversation
                                        ? 'Xóa tin nhắn và bản nháp hiện tại'
                                        : 'Chưa có tin nhắn'}
                                </span>
                            </span>
                        </button>
                    )}
                </section>

                <section className="st-ai-profile-group" aria-labelledby="st-ai-profile-about">
                    <h4 className="st-ai-profile-heading" id="st-ai-profile-about">
                        Lưu ý
                    </h4>
                    <div className="st-ai-profile-about">
                        <span className="st-ai-profile-badge st-tone-blue" aria-hidden="true">
                            <Info size={17} />
                        </span>
                        <p>{COMPANION_ABOUT_TEXT}</p>
                    </div>
                </section>
            </div>
        </Sheet>
    );
}

const Bubble = memo(function Bubble({
    text,
    sender,
    time,
    isOutgoing,
    showHeader,
}: {
    text: string;
    sender: string;
    time: string;
    isOutgoing: boolean;
    showHeader: boolean;
}) {
    return (
        <div className={`st-ai-bubble-row${isOutgoing ? ' is-outgoing' : ''}`}>
            {isOutgoing ? null : <CompanionAvatar size={28} className={showHeader ? undefined : 'is-hidden'} />}
            <div className="st-ai-bubble-stack">
                {showHeader ? (
                    <span className="st-ai-bubble-meta">
                        {!isOutgoing ? <span className="st-ai-bubble-sender">{sender}</span> : null}
                        {time ? <time>{time}</time> : null}
                    </span>
                ) : null}
                <p className="st-ai-bubble">
                    <span className="sr-only">{sender}: </span>
                    {text}
                </p>
            </div>
        </div>
    );
});

function FlowStarters({ disabled, onSelect }: { disabled: boolean; onSelect: (flow: CompanionFlow) => void }) {
    return (
        <div className="st-ai-starters" role="group" aria-label="Gợi ý nhanh">
            {COMPANION_FLOWS.map((flow) => (
                <button
                    key={flow.id}
                    type="button"
                    className={`st-ai-starter st-tone-${flow.tone}`}
                    disabled={disabled}
                    onClick={() => onSelect(flow)}
                >
                    <span className="st-ai-starter-icon" aria-hidden="true">
                        <flow.icon size={17} />
                    </span>
                    <span className="st-ai-starter-copy">
                        <span className="st-ai-starter-title">{flow.title}</span>
                        <span className="st-ai-starter-hint">{flow.hint}</span>
                    </span>
                </button>
            ))}
        </div>
    );
}

function CrisisActions({ hotline, onTriggerRedReport }: { hotline?: string; onTriggerRedReport: () => void }) {
    const { isDesktop } = useDeviceCapabilities();

    return (
        <div className="st-ai-crisis-actions">
            <Hotline111Actions isDesktop={isDesktop} hotline={hotline} variant="companion-crisis" />
            <button type="button" className="st-btn st-btn--lg st-btn--block st-ai-crisis-report" onClick={onTriggerRedReport}>
                <ShieldAlert size={18} aria-hidden="true" />
                Gửi báo khẩn
            </button>
        </div>
    );
}
