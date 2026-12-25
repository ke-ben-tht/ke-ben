import { ShieldHighFive } from '../../../shared/components/ShieldHighFive';
import { ShieldPose } from '../../../shared/components/ShieldPose';
import {
    forwardRef,
    lazy,
    memo,
    Suspense,
    useCallback,
    useEffect,
    useImperativeHandle,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
    type FormEvent,
    type KeyboardEvent,
    type ReactNode,
} from 'react';
import {
    ArrowDown,
    ArrowLeft,
    ArrowUp,
    Check,
    ChevronDown,
    CircleAlert,
    Clock,
    EllipsisVertical,
    Info,
    Loader2,
    Lock,
    MessagesSquare,
    QrCode,
    RefreshCw,
    Reply,
    ScanLine,
    Search,
    ShieldAlert,
    SmilePlus,
    Sparkles,
    TriangleAlert,
    Undo2,
    X,
} from 'lucide-react';
import { ApiError, apiClient } from '../../../shared/api/client';
import { applyPollJitter } from '../../../shared/api/pollJitter';
import { connectFriendEvents } from '../../../shared/api/sse';
import { detectDeviceCapabilities } from '../../../shared/device';
import { playNotificationSound } from '../../../shared/notifications/sound';
import { useStickToBottom } from '../../../shared/useStickToBottom';
import { isCoarsePointerDevice, isImeComposing, syncTextareaHeight } from '../../../shared/ux';
import {
    FRIEND_REACTION_EMOJIS,
    type FriendEntry,
    type FriendMessage,
    type FriendMessageReaction,
    type FriendMessageReply,
    type FriendSSEEvent,
    type UserProfile,
} from '../../../shared/types/api';
import {
    AI_COMPANION_THREAD_ID,
    aiNickname,
    capUnicodeScalars,
    EMPTY_COMPANION_SESSION,
    formatRelative,
    formatTime,
    type CompanionSessionSnapshot,
    type WHO5ChatHandoff,
} from '../shared/meta';
import { SectionErrorBoundary } from '../../errors/AppErrorBoundary';
import { Notice, Sheet, Spinner } from '../shared/ui';
import { CompanionAvatar } from '../shared/CompanionAvatar';
import { parseFriendCodeInput } from '../shared/friendCode';
import { useRelativeTimeTick } from '../shared/relativeTimeClock';
import {
    applyOptimisticReactionToggle,
    areFriendEntriesEqual,
    areFriendListsEqual,
    getCachedMessageDate,
    getCachedTimestampMs,
    isFriendMessageRecalled,
    mergeDeltaFriendMessages,
    mergePeerReactionsIntoConfirmed,
    normalizeMessageReactions,
    patchMessageReactions,
    patchMessageRecalled,
    prependOlderFriendMessages,
    reconcileFriendMessages,
    sortReactionsCanonically,
    upsertFriendEntry,
} from './friendsReconcile';
import { chatTimestamp, startsChatSegment } from './messageTime';
import './FriendsView.css';

const CompanionView = lazy(() =>
    import('../companion/CompanionView').then((module) => ({ default: module.CompanionView })),
);

const FriendProfileSheet = lazy(() =>
    import('./FriendProfileSheet').then((module) => ({ default: module.FriendProfileSheet })),
);

export { AI_COMPANION_THREAD_ID };

const FRIENDS_POLL_STEPS_MS = [4_000, 8_000, 15_000, 30_000] as const;
const SSE_CONNECT_GRACE_MS = 2_500;
const MAX_CACHED_FRIEND_THREADS = 20;
const FRIEND_MESSAGE_MAX_CHARS = 2_000;
const TYPING_THROTTLE_MS = 2_500;
const TYPING_IDLE_STOP_MS = 3_500;
const TYPING_DEFAULT_EXPIRES_MS = 4_500;
const TYPING_MIN_EXPIRES_MS = 500;

type MessagePopoverKind = 'reactions' | 'actions';

interface MessagePopover {
    messageId: string;
    kind: MessagePopoverKind;
    placement: 'above' | 'below';
    offsetTopPx?: number;
}

type OpenMessagePopover = (
    messageId: string,
    kind: MessagePopoverKind,
    wrapRect: DOMRect | null,
    triggerRect?: DOMRect | null,
) => void;
const TYPING_MAX_EXPIRES_MS = 15_000;
const ENTERING_ANIMATION_PRUNE_MS = 320;
const WAKE_RESET_DEDUP_MS = 500;
const FRIEND_MESSAGE_RECALL_WINDOW_MS = 15 * 60 * 1000;
const MAX_RECENT_RECALLED_MESSAGE_IDS = 256;
const RECALLED_MESSAGE_TEXT = 'Tin nhắn đã được thu hồi';
const EMPTY_LOCAL_OUTGOING_LIST: LocalOutgoingMessage[] = [];
const NOOP = (): void => {};
const NOOP_OPEN_REPORT = (_prefilledDescription: string): void => {};

const FRIEND_REACTION_LABELS: Record<string, string> = {
    '👍': 'Thích',
    '❤️': 'Yêu thích',
    '😂': 'Haha',
    '😮': 'Ngạc nhiên',
    '😢': 'Buồn',
    '🙏': 'Cảm ơn',
};

const FRIEND_GREETING_STARTERS: readonly string[] = [
    'Chào cậu!',
    'Hôm nay cậu thế nào?',
    'Cậu đang rảnh không?',
];

function isHumanFriendId(id: string | null): id is string {
    return Boolean(id && id !== AI_COMPANION_THREAD_ID);
}

interface FriendsViewProps {
    user: UserProfile;
    initialFriendId: string | null;
    initialFriendNonce?: number;
    refreshNonce: number;
    onLock: () => void;
    onOpenProfile: () => void;
    onShowMyQR?: () => void;
    onOpenScanner: () => void;
    canScanQR?: boolean;
    onSearchCode: (code: string) => void;
    companionSession?: CompanionSessionSnapshot;
    onCompanionSessionChange?: (next: CompanionSessionSnapshot) => void;
    who5Handoff?: WHO5ChatHandoff | null;
    onWHO5HandoffConsumed?: () => void;
    onUserUpdated?: (user: UserProfile) => void;
    onTriggerRedReport?: () => void;
    onOpenReport?: (prefilledDescription: string) => void;
    onOpenCases?: () => void;
    externalSseEnabled?: boolean;
    externalSseConnected?: boolean;
    externalSseReconnecting?: boolean;
    externalSseGracePending?: boolean;
    registerExternalFriendSse?: (
        listener: { onEvent: (event: FriendSSEEvent) => void; onResync?: () => void } | null,
    ) => void;
    unreadFriendIds?: ReadonlySet<string>;
    onActiveThreadChange?: (threadId: string | null) => void;
    onMobileThreadOpenChange?: (open: boolean) => void;
    closeMobileThreadNonce?: number;
    onFriendRead?: (friendshipId: string) => void;
    onFriendsLoaded?: (friends: FriendEntry[]) => void;
    active?: boolean;
}

interface LocalOutgoingMessage {
    id: string;
    clientKey: string;
    friendshipId: string;
    body: string;
    createdAt: string;
    replyToMessageId?: string;
}

interface FailedSendAttempt {
    message: LocalOutgoingMessage;
    error: string;
    replyUnavailable?: boolean;
}

const EMPTY_FRIEND_MESSAGES: FriendMessage[] = [];

interface DisplayFriendMessage {
    id: string;
    clientKey: string;
    isMine: boolean;
    senderName: string;
    body: string;
    createdAt: string;
    isRecalled: boolean;
    canRecall: boolean;
    reactions?: FriendMessageReaction[];
    replyTo?: FriendMessageReply;
    isPending: boolean;
    isFailed: boolean;
}

const confirmedDisplayMessageCache = new WeakMap<
    FriendMessage,
    { clientKey: string; senderName: string; canRecall: boolean; display: DisplayFriendMessage }
>();

const localDisplayMessageCache = new WeakMap<
    LocalOutgoingMessage,
    {
        isFailed: boolean;
        replySource: FriendMessage | undefined;
        display: DisplayFriendMessage;
    }
>();

function newLocalMessageId(): string {
    if (typeof crypto.randomUUID === 'function') {
        return `local_${crypto.randomUUID()}`;
    }
    const randomPart = Array.from(crypto.getRandomValues(new Uint8Array(8)), (byte) =>
        byte.toString(16).padStart(2, '0'),
    ).join('');
    return `local_${randomPart}`;
}

function errorText(error: unknown, fallback: string): string {
    return error instanceof ApiError ? error.message : fallback;
}

function activityTimestamp(entry: FriendEntry): number {
    const raw = entry.last_message_at || entry.updated_at || entry.created_at;
    const parsed = getCachedTimestampMs(raw);
    return Number.isNaN(parsed) ? 0 : parsed;
}

function avatarInitial(name: string): string {
    return Array.from(name.trim())[0]?.toUpperCase() || '?';
}

function replyPreview(message: FriendMessage): FriendMessageReply {
    const recalled = isFriendMessageRecalled(message);
    return {
        message_id: message.id,
        sender_name: message.is_mine ? 'Bạn' : message.sender_name || 'Bạn bè',
        body: recalled ? '' : capUnicodeScalars(message.body, 160),
        ...(recalled ? { recalled: true } : {}),
    };
}

function isMessageWithinRecallWindow(createdAt: string, nowMs: number): boolean {
    const parsed = getCachedTimestampMs(createdAt);
    if (Number.isNaN(parsed)) {
        return false;
    }
    return nowMs - parsed <= FRIEND_MESSAGE_RECALL_WINDOW_MS;
}

const HAS_VISIBLE_CHAR_RE =
    /[^\s\u034F\u115F\u1160\u17B4\u17B5\u180E\u200B-\u200F\u202A-\u202E\u2060-\u206F\u2800\u3164\uFE00-\uFE0F\uFEFF\uFFA0\p{Mn}]/u;

function localCalendarDayKey(date: Date): string {
    return `${date.getFullYear()}-${date.getMonth()}-${date.getDate()}`;
}

const FRIEND_MESSAGES_PAGE_LIMIT = 100;

interface FriendChatComposerHandle {
    focus: () => void;
    reset: () => void;
    loadDraft: (text: string) => void;
}

export const FriendsView = memo(function FriendsView({
    user,
    initialFriendId,
    initialFriendNonce = 0,
    refreshNonce,
    onLock,
    onOpenProfile,
    onShowMyQR,
    onOpenScanner,
    canScanQR = detectDeviceCapabilities().supportsQRScanning,
    onSearchCode,
    companionSession,
    onCompanionSessionChange,
    who5Handoff = null,
    onWHO5HandoffConsumed,
    onUserUpdated,
    onTriggerRedReport = NOOP,
    onOpenReport = NOOP_OPEN_REPORT,
    onOpenCases = NOOP,
    externalSseEnabled = false,
    externalSseConnected = false,
    externalSseReconnecting = false,
    externalSseGracePending = false,
    registerExternalFriendSse,
    unreadFriendIds,
    onActiveThreadChange,
    onMobileThreadOpenChange,
    closeMobileThreadNonce = 0,
    onFriendRead,
    onFriendsLoaded,
    active = true,
}: FriendsViewProps) {
    const onFriendsLoadedRef = useRef(onFriendsLoaded);
    onFriendsLoadedRef.current = onFriendsLoaded;
    const [friends, setFriends] = useState<FriendEntry[]>([]);
    const [friendsLoading, setFriendsLoading] = useState(true);
    const [friendsError, setFriendsError] = useState<string | null>(null);
    const [selectedFriendId, setSelectedFriendId] = useState<string | null>(initialFriendId);
    const [mobileThreadOpen, setMobileThreadOpen] = useState<boolean>(Boolean(initialFriendId));

    const [messages, setMessages] = useState<FriendMessage[]>([]);
    const [messagesLoading, setMessagesLoading] = useState(false);
    const [messagesError, setMessagesError] = useState<string | null>(null);
    const [hasMoreMessages, setHasMoreMessages] = useState(false);
    const [loadingOlderMessages, setLoadingOlderMessages] = useState(false);
    const [olderMessagesError, setOlderMessagesError] = useState<string | null>(null);
    const [threadUnavailable, setThreadUnavailable] = useState(false);

    const [hasDraft, setHasDraft] = useState(false);
    const [pendingByFriend, setPendingByFriend] = useState<
        Record<string, LocalOutgoingMessage[]>
    >({});
    const [failedByFriend, setFailedByFriend] = useState<Record<string, FailedSendAttempt>>({});
    const [replyTargetByFriend, setReplyTargetByFriend] = useState<Record<string, string>>({});
    const [sendCooldownByFriend, setSendCooldownByFriend] = useState<Record<string, number>>({});
    const [blockedNoticeByFriend, setBlockedNoticeByFriend] = useState<Record<string, string>>({});
    const [composerShakeNonce, setComposerShakeNonce] = useState(0);
    const [typingByFriend, setTypingByFriend] = useState<Record<string, number>>({});
    const [unavailableFriendSnapshot, setUnavailableFriendSnapshot] = useState<FriendEntry | null>(
        null,
    );
    const [enteringKeys, setEnteringKeys] = useState<ReadonlySet<string>>(() => new Set());
    const [messagePopover, setMessagePopover] = useState<MessagePopover | null>(null);
    const [sseConnected, setSseConnected] = useState(externalSseEnabled ? externalSseConnected : false);
    const [sseReconnecting, setSseReconnecting] = useState(
        externalSseEnabled ? externalSseReconnecting : false,
    );
    const [sseGracePending, setSseGracePending] = useState(() =>
        externalSseEnabled ? externalSseGracePending : Boolean(apiClient.getToken()),
    );
    const [isNarrowViewport, setIsNarrowViewport] = useState(() =>
        typeof window !== 'undefined' && typeof window.matchMedia === 'function'
            ? window.matchMedia('(max-width: 959px)').matches
            : false,
    );
    const [reactionError, setReactionError] = useState<string | null>(null);
    const [pendingRecall, setPendingRecall] = useState<{
        friendshipId: string;
        messageId: string;
    } | null>(null);
    const [recallingMessageId, setRecallingMessageId] = useState<string | null>(null);
    const [recallError, setRecallError] = useState<string | null>(null);
    const [recallClockMs, setRecallClockMs] = useState(() => Date.now());
    const [localCompanionSession, setLocalCompanionSession] = useState<CompanionSessionSnapshot>(
        EMPTY_COMPANION_SESSION,
    );
    const [liveAnnouncement, setLiveAnnouncement] = useState<{
        seq: number;
        text: string;
    } | null>(null);

    const [hasUnseenReply, setHasUnseenReply] = useState(false);

    const [showsFriendProfile, setShowsFriendProfile] = useState(false);
    const [pendingExpanded, setPendingExpanded] = useState(true);
    const [pendingActionsById, setPendingActionsById] = useState<
        Record<string, 'accept' | 'remove'>
    >({});
    const [pendingActionError, setPendingActionError] = useState<string | null>(null);
    const [newFriend, setNewFriend] = useState<FriendEntry | null>(null);
    const [unfriending, setUnfriending] = useState(false);

    const unmountedRef = useRef(false);
    const friendsAbortRef = useRef<AbortController | null>(null);
    const friendsForegroundPendingRef = useRef(false);
    const friendsDeferredRefreshRef = useRef(false);
    const messagesAbortRef = useRef<AbortController | null>(null);
    const messagesForegroundPendingRef = useRef<string | null>(null);
    const messagesDeferredRefreshRef = useRef<string | null>(null);
    const olderMessagesAbortRef = useRef<AbortController | null>(null);
    const userIdRef = useRef(user.id);
    userIdRef.current = user.id;
    const previousUserIdRef = useRef(user.id);
    const friendsRef = useRef<FriendEntry[]>(friends);
    friendsRef.current = friends;
    const messagesRef = useRef<FriendMessage[]>(messages);
    const messagesOwnerIdRef = useRef<string | null>(
        isHumanFriendId(initialFriendId) ? initialFriendId : null,
    );
    const messagesByFriendRef = useRef<Map<string, FriendMessage[]>>(new Map());
    const hasMoreByFriendRef = useRef<Map<string, boolean>>(new Map());
    const exhaustedHistoryByFriendRef = useRef<Set<string>>(new Set());
    const hydratedFriendsRef = useRef<Set<string>>(new Set());
    const pendingPrependAnchorRef = useRef<{
        friendshipId: string;
        prevScrollHeight: number;
        prevScrollTop: number;
    } | null>(null);
    const clientKeyByServerIdRef = useRef<Map<string, string>>(new Map());
    const claimedClientKeysRef = useRef<Set<string>>(new Set());
    const recentRecalledMessageIdsRef = useRef(new Set<string>());
    const pendingByFriendRef = useRef<Record<string, LocalOutgoingMessage[]>>(pendingByFriend);
    pendingByFriendRef.current = pendingByFriend;
    const outgoingQueueByFriendRef = useRef<Map<string, LocalOutgoingMessage[]>>(new Map());
    const inFlightOutgoingByFriendRef = useRef<Map<string, LocalOutgoingMessage>>(new Map());
    const drainingFriendshipsRef = useRef<Set<string>>(new Set());
    const sendCooldownTimersRef = useRef<Map<string, number>>(new Map());
    const typingTimersRef = useRef<Map<string, number>>(new Map());
    const enteringExpiryByKeyRef = useRef<Map<string, number>>(new Map());
    const enteringPruneTimerRef = useRef<number | null>(null);
    const pendingReactionsByMessageRef = useRef<Map<string, number>>(new Map());
    const confirmedReactionsByMessageRef = useRef<Map<string, FriendMessageReaction[]>>(new Map());
    const desiredReactionByMessageRef = useRef<
        Map<string, { friendshipId: string; desiredEmoji: string | null }>
    >(new Map());
    const reactionIntentVersionRef = useRef<Map<string, number>>(new Map());
    const reactionEpochByMessageRef = useRef<Map<string, number>>(new Map());
    const inFlightReactionDrainsRef = useRef<Map<string, number>>(new Map());
    const nextReactionEpochRef = useRef(0);
    const reactionSessionEpochRef = useRef(0);
    const drainingReactionMessagesRef = useRef<Set<string>>(new Set());
    const sseReactionDuringPendingRef = useRef<Map<string, FriendMessageReaction[]>>(new Map());
    const focusComposerAfterRecallRef = useRef(false);
    const sseConnectedRef = useRef(false);
    const sseSessionEpochRef = useRef(0);
    const syncedSseEpochByFriendRef = useRef<Map<string, number>>(new Map());
    const pendingSSEResyncRef = useRef<{ friends: boolean; messages: boolean }>({
        friends: false,
        messages: false,
    });
    const lastWakeResetAtRef = useRef(0);
    const unavailableSnapshotRef = useRef<FriendEntry | null>(unavailableFriendSnapshot);
    unavailableSnapshotRef.current = unavailableFriendSnapshot;
    const selectedFriendIdRef = useRef<string | null>(selectedFriendId);
    selectedFriendIdRef.current = selectedFriendId;
    const previousSelectedFriendIdRef = useRef<string | null>(selectedFriendId);
    const threadUnavailableRef = useRef(false);
    threadUnavailableRef.current = threadUnavailable;
    const pendingInitialFriendIdRef = useRef<string | null>(initialFriendId);
    const friendsMutationEpochRef = useRef(0);
    const messageMutationEpochByFriendRef = useRef<Map<string, number>>(new Map());
    const activeFetchLiveIdsRef = useRef<{ friendshipId: string; ids: Set<string> } | null>(null);
    const locallyUnfriendedIdsRef = useRef<Set<string>>(new Set());
    const prevMobileThreadOpenRef = useRef(mobileThreadOpen);
    const pendingActionIdsRef = useRef<Set<string>>(new Set());
    const unfriendingRef = useRef(false);
    const recallingRef = useRef(false);
    const shouldSnapToBottomRef = useRef(true);
    const {
        containerRef: timelineRef,
        setContainer: setTimeline,
        endRef: chatEndRef,
        isPinned: isNearBottom,
        isPinnedRef: isNearBottomRef,
        scrollToBottom,
    } = useStickToBottom<HTMLDivElement>();
    const composerHandleRef = useRef<FriendChatComposerHandle | null>(null);
    const draftsByFriendRef = useRef<Map<string, string>>(new Map());
    const reactionErrorTimerRef = useRef<number | null>(null);
    const hasDraftRef = useRef(hasDraft);
    hasDraftRef.current = hasDraft;
    const pollStepIndexRef = useRef(0);
    const resetPollScheduleRef = useRef<(() => void) | null>(null);

    const { acceptedFriends, incomingRequests, outgoingRequests } = useMemo(() => {
        const accepted: Array<{ entry: FriendEntry; timestamp: number }> = [];
        const incoming: FriendEntry[] = [];
        const outgoing: FriendEntry[] = [];
        for (const entry of friends) {
            if (entry.status === 'accepted') {
                accepted.push({ entry, timestamp: activityTimestamp(entry) });
            } else if (entry.direction === 'incoming') {
                incoming.push(entry);
            } else {
                outgoing.push(entry);
            }
        }
        accepted.sort((left, right) => {
            const timeDiff = right.timestamp - left.timestamp;
            if (timeDiff !== 0) {
                return timeDiff;
            }
            return left.entry.display_name.localeCompare(right.entry.display_name, 'vi');
        });
        return {
            acceptedFriends: accepted.map((item) => item.entry),
            incomingRequests: incoming,
            outgoingRequests: outgoing,
        };
    }, [friends]);

    const isAICompanionSelected = selectedFriendId === AI_COMPANION_THREAD_ID;
    const companionDisplayName = aiNickname(user.prefs);
    const lastCompanionSessionPropRef = useRef<CompanionSessionSnapshot | undefined>(companionSession);
    const latestCompanionSessionRef = useRef<CompanionSessionSnapshot>(
        companionSession ?? localCompanionSession,
    );
    if (companionSession !== lastCompanionSessionPropRef.current) {
        lastCompanionSessionPropRef.current = companionSession;
        latestCompanionSessionRef.current = companionSession ?? EMPTY_COMPANION_SESSION;
    }
    const resolvedCompanionSession =
        companionSession !== undefined ? latestCompanionSessionRef.current : localCompanionSession;
    const resolvedOnCompanionSessionChange = useCallback(
        (next: CompanionSessionSnapshot) => {
            latestCompanionSessionRef.current = next;
            if (onCompanionSessionChange) {
                onCompanionSessionChange(next);
            } else {
                setLocalCompanionSession(next);
            }
        },
        [onCompanionSessionChange],
    );
    const activeRef = useRef(active);
    activeRef.current = active;
    const isNarrowViewportRef = useRef(isNarrowViewport);
    isNarrowViewportRef.current = isNarrowViewport;
    const mobileThreadOpenRef = useRef(mobileThreadOpen);
    mobileThreadOpenRef.current = mobileThreadOpen;
    const isViewingHumanThread = useCallback((friendshipId: string) => {
        return (
            activeRef.current &&
            selectedFriendIdRef.current === friendshipId &&
            (!isNarrowViewportRef.current || mobileThreadOpenRef.current) &&
            (typeof document === 'undefined' || document.visibilityState === 'visible')
        );
    }, []);

    const pendingOutgoingList = isHumanFriendId(selectedFriendId)
        ? (pendingByFriend[selectedFriendId] ?? EMPTY_LOCAL_OUTGOING_LIST)
        : EMPTY_LOCAL_OUTGOING_LIST;
    const failedSendAttempt = isHumanFriendId(selectedFriendId)
        ? (failedByFriend[selectedFriendId] ?? null)
        : null;
    const sendCooldownSeconds = isHumanFriendId(selectedFriendId)
        ? (sendCooldownByFriend[selectedFriendId] ?? 0)
        : 0;
    const replyTargetId = isHumanFriendId(selectedFriendId)
        ? replyTargetByFriend[selectedFriendId]
        : undefined;
    const replyTarget = useMemo(
        () =>
            replyTargetId
                ? messages.find(
                    (message) =>
                        message.id === replyTargetId &&
                        message.friendship_id === selectedFriendId &&
                        !isFriendMessageRecalled(message),
                )
                : undefined,
        [messages, replyTargetId, selectedFriendId],
    );
    const replyTargetPreview = useMemo(
        () => (replyTarget ? replyPreview(replyTarget) : undefined),
        [replyTarget],
    );
    const blockedNotice = isHumanFriendId(selectedFriendId)
        ? (blockedNoticeByFriend[selectedFriendId] ?? null)
        : null;
    const isActiveFriendTyping = Boolean(
        isHumanFriendId(selectedFriendId) && typingByFriend[selectedFriendId],
    );

    const activeFriend = useMemo(() => {
        if (!isHumanFriendId(selectedFriendId)) {
            return null;
        }
        const matched = acceptedFriends.find((entry) => entry.friendship_id === selectedFriendId);
        if (matched) {
            return matched;
        }
        if (unavailableFriendSnapshot?.friendship_id === selectedFriendId) {
            return unavailableFriendSnapshot;
        }
        return null;
    }, [acceptedFriends, selectedFriendId, unavailableFriendSnapshot]);

    const displayMessages = useMemo<DisplayFriendMessage[]>(() => {
        const activeServerMessages =
            messagesOwnerIdRef.current === selectedFriendId ? messages : EMPTY_FRIEND_MESSAGES;
        let messageById: Map<string, FriendMessage> | null = null;
        const findLocalReplySource = (message: LocalOutgoingMessage): FriendMessage | undefined => {
            if (!message.replyToMessageId) {
                return undefined;
            }
            if (!messageById) {
                messageById = new Map(activeServerMessages.map((item) => [item.id, item]));
            }
            return messageById.get(message.replyToMessageId);
        };
        const list: DisplayFriendMessage[] = activeServerMessages.map((item) => {
            const clientKey = clientKeyByServerIdRef.current.get(item.id) ?? item.id;
            const senderName = item.is_mine
                ? 'Bạn'
                : item.sender_name || activeFriend?.display_name || 'Bạn bè';
            const isRecalled = isFriendMessageRecalled(item);
            const canRecall =
                item.is_mine &&
                !isRecalled &&
                isMessageWithinRecallWindow(item.created_at, recallClockMs);
            const cached = confirmedDisplayMessageCache.get(item);
            if (
                cached &&
                cached.clientKey === clientKey &&
                cached.senderName === senderName &&
                cached.canRecall === canRecall
            ) {
                return cached.display;
            }
            const display: DisplayFriendMessage = {
                id: item.id,
                clientKey,
                isMine: item.is_mine,
                senderName,
                body: isRecalled ? '' : item.body,
                createdAt: item.created_at,
                isRecalled,
                canRecall,
                reactions: isRecalled ? undefined : item.reactions,
                replyTo: isRecalled ? undefined : item.reply_to,
                isPending: false,
                isFailed: false,
            };
            confirmedDisplayMessageCache.set(item, { clientKey, senderName, canRecall, display });
            return display;
        });
        if (failedSendAttempt && failedSendAttempt.message.friendshipId === selectedFriendId) {
            const failedMessage = failedSendAttempt.message;
            const replySource = findLocalReplySource(failedMessage);
            const cached = localDisplayMessageCache.get(failedMessage);
            if (cached && cached.isFailed && cached.replySource === replySource) {
                list.push(cached.display);
            } else {
                const display: DisplayFriendMessage = {
                    id: failedMessage.id,
                    clientKey: failedMessage.clientKey,
                    isMine: true,
                    senderName: 'Bạn',
                    body: failedMessage.body,
                    createdAt: failedMessage.createdAt,
                    isRecalled: false,
                    canRecall: false,
                    replyTo: replySource ? replyPreview(replySource) : undefined,
                    isPending: false,
                    isFailed: true,
                };
                localDisplayMessageCache.set(failedMessage, {
                    isFailed: true,
                    replySource,
                    display,
                });
                list.push(display);
            }
        }
        for (const pendingOutgoing of pendingOutgoingList) {
            if (pendingOutgoing.friendshipId === selectedFriendId) {
                const replySource = findLocalReplySource(pendingOutgoing);
                const cached = localDisplayMessageCache.get(pendingOutgoing);
                if (cached && !cached.isFailed && cached.replySource === replySource) {
                    list.push(cached.display);
                } else {
                    const display: DisplayFriendMessage = {
                        id: pendingOutgoing.id,
                        clientKey: pendingOutgoing.clientKey,
                        isMine: true,
                        senderName: 'Bạn',
                        body: pendingOutgoing.body,
                        createdAt: pendingOutgoing.createdAt,
                        isRecalled: false,
                        canRecall: false,
                        replyTo: replySource ? replyPreview(replySource) : undefined,
                        isPending: true,
                        isFailed: false,
                    };
                    localDisplayMessageCache.set(pendingOutgoing, {
                        isFailed: false,
                        replySource,
                        display,
                    });
                    list.push(display);
                }
            }
        }
        return list;
    }, [
        activeFriend?.display_name,
        failedSendAttempt,
        messages,
        pendingOutgoingList,
        recallClockMs,
        selectedFriendId,
    ]);

    useEffect(() => {
        let earliestExpiryMs = Number.POSITIVE_INFINITY;
        for (const item of messages) {
            if (!item.is_mine || isFriendMessageRecalled(item)) {
                continue;
            }
            const parsed = getCachedTimestampMs(item.created_at);
            if (Number.isNaN(parsed)) {
                continue;
            }
            const expiryMs = parsed + FRIEND_MESSAGE_RECALL_WINDOW_MS;
            if (expiryMs > recallClockMs && expiryMs < earliestExpiryMs) {
                earliestExpiryMs = expiryMs;
            }
        }
        if (!Number.isFinite(earliestExpiryMs)) {
            return;
        }
        const delayMs = Math.min(2_147_483_647, Math.max(1_000, earliestExpiryMs - recallClockMs + 500));
        const timerId = window.setTimeout(() => {
            setRecallClockMs(Date.now());
        }, delayMs);
        return () => {
            window.clearTimeout(timerId);
        };
    }, [messages, recallClockMs]);

    const scrollToLatest = useCallback(
        (instant = false) => {
            setHasUnseenReply(false);
            scrollToBottom(instant);
        },
        [scrollToBottom],
    );

    useEffect(() => {
        if (isNearBottom) {
            setHasUnseenReply(false);
        }
    }, [isNearBottom]);

    const clearAllEnteringTimers = useCallback(() => {
        if (enteringPruneTimerRef.current !== null) {
            window.clearTimeout(enteringPruneTimerRef.current);
            enteringPruneTimerRef.current = null;
        }
        enteringExpiryByKeyRef.current.clear();
    }, []);

    const scheduleEnteringPrune = useCallback(() => {
        if (unmountedRef.current || enteringPruneTimerRef.current !== null) {
            return;
        }
        let earliestExpiry = Number.POSITIVE_INFINITY;
        for (const expiresAt of enteringExpiryByKeyRef.current.values()) {
            if (expiresAt < earliestExpiry) {
                earliestExpiry = expiresAt;
            }
        }
        if (!Number.isFinite(earliestExpiry)) {
            return;
        }
        const delayMs = Math.max(0, earliestExpiry - Date.now());
        enteringPruneTimerRef.current = window.setTimeout(() => {
            enteringPruneTimerRef.current = null;
            if (unmountedRef.current) {
                return;
            }
            const now = Date.now();
            const expiredKeys: string[] = [];
            for (const [key, expiresAt] of enteringExpiryByKeyRef.current) {
                if (expiresAt <= now) {
                    expiredKeys.push(key);
                    enteringExpiryByKeyRef.current.delete(key);
                }
            }
            if (expiredKeys.length > 0) {
                setEnteringKeys((current) => {
                    let next: Set<string> | null = null;
                    for (const key of expiredKeys) {
                        if (current.has(key)) {
                            next ??= new Set(current);
                            next.delete(key);
                        }
                    }
                    return next ?? current;
                });
            }
            if (enteringExpiryByKeyRef.current.size > 0) {
                scheduleEnteringPrune();
            }
        }, delayMs);
    }, []);

    const markEnteringKeys = useCallback(
        (keys: readonly string[]) => {
            if (unmountedRef.current || keys.length === 0) {
                return;
            }
            setEnteringKeys((current) => {
                let next: Set<string> | null = null;
                for (const key of keys) {
                    if (!current.has(key)) {
                        next ??= new Set(current);
                        next.add(key);
                    }
                }
                return next ?? current;
            });
            const expiresAt = Date.now() + ENTERING_ANIMATION_PRUNE_MS;
            for (const key of keys) {
                enteringExpiryByKeyRef.current.set(key, expiresAt);
            }
            scheduleEnteringPrune();
        },
        [scheduleEnteringPrune],
    );

    const clearTypingForFriend = useCallback((friendshipId: string) => {
        const timerId = typingTimersRef.current.get(friendshipId);
        if (timerId !== undefined) {
            window.clearTimeout(timerId);
            typingTimersRef.current.delete(friendshipId);
        }
        setTypingByFriend((current) => {
            if (!(friendshipId in current)) {
                return current;
            }
            const next = { ...current };
            delete next[friendshipId];
            return next;
        });
    }, []);

    const clearAllTypingTimers = useCallback(() => {
        for (const timerId of typingTimersRef.current.values()) {
            window.clearTimeout(timerId);
        }
        typingTimersRef.current.clear();
    }, []);

    const clearSendCooldownForFriend = useCallback((friendshipId: string) => {
        const timerId = sendCooldownTimersRef.current.get(friendshipId);
        if (timerId === undefined) {
            return;
        }
        window.clearTimeout(timerId);
        sendCooldownTimersRef.current.delete(friendshipId);
        setSendCooldownByFriend((current) => {
            const next = { ...current };
            delete next[friendshipId];
            return next;
        });
    }, []);

    const clearOutgoingQueues = useCallback(() => {
        outgoingQueueByFriendRef.current.clear();
        inFlightOutgoingByFriendRef.current.clear();
        drainingFriendshipsRef.current.clear();
        for (const timerId of sendCooldownTimersRef.current.values()) {
            window.clearTimeout(timerId);
        }
        sendCooldownTimersRef.current.clear();
    }, []);

    const announceLiveMessage = useCallback((text: string) => {
        setLiveAnnouncement((current) => ({
            seq: (current?.seq ?? 0) + 1,
            text,
        }));
    }, []);

    const abortFriendsLoad = useCallback(() => {
        const active = friendsAbortRef.current;
        friendsAbortRef.current = null;
        friendsForegroundPendingRef.current = false;
        friendsDeferredRefreshRef.current = false;
        active?.abort();
    }, []);

    const abortMessagesLoad = useCallback(() => {
        const active = messagesAbortRef.current;
        messagesAbortRef.current = null;
        messagesForegroundPendingRef.current = null;
        messagesDeferredRefreshRef.current = null;
        active?.abort();
    }, []);

    const getOwnedActiveMessages = useCallback((friendshipId: string): FriendMessage[] => {
        return messagesOwnerIdRef.current === friendshipId ? messagesRef.current : [];
    }, []);

    const setActiveThreadMessages = useCallback(
        (ownerId: string | null, nextMessages: FriendMessage[]) => {
            messagesOwnerIdRef.current = ownerId;
            messagesRef.current = nextMessages;
            setMessages(nextMessages);
        },
        [],
    );

    const clearReactionStateForMessage = useCallback((messageId: string) => {
        if ((inFlightReactionDrainsRef.current.get(messageId) ?? 0) > 0) {
            nextReactionEpochRef.current += 1;
            reactionEpochByMessageRef.current.set(messageId, nextReactionEpochRef.current);
        } else {
            reactionEpochByMessageRef.current.delete(messageId);
        }
        pendingReactionsByMessageRef.current.delete(messageId);
        confirmedReactionsByMessageRef.current.delete(messageId);
        desiredReactionByMessageRef.current.delete(messageId);
        reactionIntentVersionRef.current.delete(messageId);
        drainingReactionMessagesRef.current.delete(messageId);
        sseReactionDuringPendingRef.current.delete(messageId);
    }, []);

    const clearAllReactionStates = useCallback(() => {
        reactionSessionEpochRef.current += 1;
        reactionEpochByMessageRef.current.clear();
        pendingReactionsByMessageRef.current.clear();
        confirmedReactionsByMessageRef.current.clear();
        desiredReactionByMessageRef.current.clear();
        reactionIntentVersionRef.current.clear();
        drainingReactionMessagesRef.current.clear();
        sseReactionDuringPendingRef.current.clear();
    }, []);

    const setPeerTypingState = useCallback(
        (friendshipId: string, isTyping: boolean, expiresInMs?: number) => {
            const existingTimer = typingTimersRef.current.get(friendshipId);
            if (existingTimer !== undefined) {
                window.clearTimeout(existingTimer);
                typingTimersRef.current.delete(friendshipId);
            }
            if (!isTyping) {
                setTypingByFriend((current) => {
                    if (!(friendshipId in current)) {
                        return current;
                    }
                    const next = { ...current };
                    delete next[friendshipId];
                    return next;
                });
                return;
            }
            const ttl = Math.max(
                TYPING_MIN_EXPIRES_MS,
                Math.min(expiresInMs ?? TYPING_DEFAULT_EXPIRES_MS, TYPING_MAX_EXPIRES_MS),
            );
            const expiresAt = Date.now() + ttl;
            setTypingByFriend((current) => ({
                ...current,
                [friendshipId]: expiresAt,
            }));
            const timerId = window.setTimeout(() => {
                typingTimersRef.current.delete(friendshipId);
                setTypingByFriend((current) => {
                    const currentExpiry = current[friendshipId];
                    if (currentExpiry === undefined || currentExpiry > Date.now()) {
                        return current;
                    }
                    const next = { ...current };
                    delete next[friendshipId];
                    return next;
                });
            }, ttl);
            typingTimersRef.current.set(friendshipId, timerId);
        },
        [],
    );

    const patchFriendLastMessage = useCallback(
        (friendshipId: string, body: string, createdAt: string, recalled = false) => {
            setFriends((current) => {
                const index = current.findIndex((entry) => entry.friendship_id === friendshipId);
                if (index === -1) {
                    return current;
                }
                const existing = current[index];
                const nextBody = recalled ? '' : body;
                if (
                    existing.last_message_body === nextBody &&
                    existing.last_message_at === createdAt &&
                    Boolean(existing.last_message_recalled) === recalled &&
                    existing.updated_at === createdAt
                ) {
                    return current;
                }
                const next = current.slice();
                next[index] = {
                    ...existing,
                    last_message_body: nextBody,
                    last_message_at: createdAt,
                    last_message_recalled: recalled || undefined,
                    updated_at: createdAt,
                };
                friendsRef.current = next;
                return next;
            });
        },
        [],
    );

    const patchFriendLastMessageRecalled = useCallback(
        (friendshipId: string, recalledAt?: string) => {
            setFriends((current) => {
                const index = current.findIndex((entry) => entry.friendship_id === friendshipId);
                if (index === -1) {
                    return current;
                }
                const existing = current[index];
                const nextUpdatedAt = recalledAt || existing.updated_at;
                if (
                    existing.last_message_body === '' &&
                    existing.last_message_recalled === true &&
                    existing.updated_at === nextUpdatedAt
                ) {
                    return current;
                }
                const next = current.slice();
                next[index] = {
                    ...existing,
                    last_message_body: '',
                    last_message_recalled: true,
                    updated_at: nextUpdatedAt,
                };
                friendsRef.current = next;
                return next;
            });
        },
        [],
    );

    const removePendingMessage = useCallback((friendshipId: string, localId: string) => {
        setPendingByFriend((current) => {
            const list = current[friendshipId];
            if (!list || !list.some((item) => item.id === localId)) {
                return current;
            }
            const remaining = list.filter((item) => item.id !== localId);
            const next = { ...current };
            if (remaining.length > 0) {
                next[friendshipId] = remaining;
            } else {
                delete next[friendshipId];
            }
            pendingByFriendRef.current = next;
            return next;
        });
    }, []);

    const clearPendingForFriend = useCallback((friendshipId: string) => {
        setPendingByFriend((current) => {
            if (!(friendshipId in current)) {
                return current;
            }
            const next = { ...current };
            delete next[friendshipId];
            pendingByFriendRef.current = next;
            return next;
        });
    }, []);

    const clearFailedForFriend = useCallback((friendshipId: string) => {
        setFailedByFriend((current) => {
            if (!(friendshipId in current)) {
                return current;
            }
            const next = { ...current };
            delete next[friendshipId];
            return next;
        });
    }, []);

    const clearReplyTargetForFriend = useCallback((friendshipId: string, messageId?: string) => {
        setReplyTargetByFriend((current) => {
            const selected = current[friendshipId];
            if (!selected || (messageId && selected !== messageId)) {
                return current;
            }
            const next = { ...current };
            delete next[friendshipId];
            return next;
        });
    }, []);

    const clearBlockedNoticeForFriend = useCallback((friendshipId: string) => {
        setBlockedNoticeByFriend((current) => {
            if (!(friendshipId in current)) {
                return current;
            }
            const next = { ...current };
            delete next[friendshipId];
            return next;
        });
    }, []);

    const getFriendMutationEpoch = useCallback((friendshipId: string) => {
        return messageMutationEpochByFriendRef.current.get(friendshipId) ?? 0;
    }, []);

    const bumpFriendMutationEpoch = useCallback((friendshipId: string) => {
        const next = (messageMutationEpochByFriendRef.current.get(friendshipId) ?? 0) + 1;
        messageMutationEpochByFriendRef.current.set(friendshipId, next);
    }, []);

    const bindServerClientKey = useCallback((serverId: string, candidateClientKey: string) => {
        const existing = clientKeyByServerIdRef.current.get(serverId);
        if (existing) {
            return existing;
        }
        if (claimedClientKeysRef.current.has(candidateClientKey)) {
            claimedClientKeysRef.current.add(serverId);
            clientKeyByServerIdRef.current.set(serverId, serverId);
            return serverId;
        }
        claimedClientKeysRef.current.add(candidateClientKey);
        clientKeyByServerIdRef.current.set(serverId, candidateClientKey);
        return candidateClientKey;
    }, []);

    const pruneMessageRefsForMessages = useCallback((evictedMessages: readonly FriendMessage[]) => {
        for (const msg of evictedMessages) {
            const clientKey = clientKeyByServerIdRef.current.get(msg.id);
            if (clientKey !== undefined) {
                claimedClientKeysRef.current.delete(clientKey);
                clientKeyByServerIdRef.current.delete(msg.id);
            }
            claimedClientKeysRef.current.delete(msg.id);
            clearReactionStateForMessage(msg.id);
        }
    }, [clearReactionStateForMessage]);

    const evictCachedThread = useCallback(
        (friendshipId: string) => {
            const evictedMessages = messagesByFriendRef.current.get(friendshipId);
            if (evictedMessages) {
                pruneMessageRefsForMessages(evictedMessages);
                messagesByFriendRef.current.delete(friendshipId);
            }
            hasMoreByFriendRef.current.delete(friendshipId);
            exhaustedHistoryByFriendRef.current.delete(friendshipId);
            hydratedFriendsRef.current.delete(friendshipId);
            syncedSseEpochByFriendRef.current.delete(friendshipId);
            draftsByFriendRef.current.delete(friendshipId);
            clearReplyTargetForFriend(friendshipId);
        },
        [clearReplyTargetForFriend, pruneMessageRefsForMessages],
    );

    const trimBackgroundCachedThread = useCallback(
        (friendshipId: string | null, nextActiveFriendId: string | null) => {
            if (
                !isHumanFriendId(friendshipId) ||
                friendshipId === nextActiveFriendId ||
                drainingFriendshipsRef.current.has(friendshipId) ||
                outgoingQueueByFriendRef.current.has(friendshipId)
            ) {
                return;
            }
            const cached = messagesByFriendRef.current.get(friendshipId);
            if (!cached || cached.length <= FRIEND_MESSAGES_PAGE_LIMIT) {
                return;
            }
            const splitIndex = cached.length - FRIEND_MESSAGES_PAGE_LIMIT;
            const evictedMessages = cached.slice(0, splitIndex);
            const retainedMessages = cached.slice(splitIndex);
            pruneMessageRefsForMessages(evictedMessages);
            messagesByFriendRef.current.set(friendshipId, retainedMessages);
            hasMoreByFriendRef.current.set(friendshipId, true);
            exhaustedHistoryByFriendRef.current.delete(friendshipId);
        },
        [pruneMessageRefsForMessages],
    );

    const touchCachedThread = useCallback((friendshipId: string) => {
        const cached = messagesByFriendRef.current.get(friendshipId);
        if (cached !== undefined) {
            messagesByFriendRef.current.delete(friendshipId);
            messagesByFriendRef.current.set(friendshipId, cached);
        }
        return cached;
    }, []);

    const setCachedFriendMessages = useCallback(
        (friendshipId: string, nextMessages: FriendMessage[]) => {
            let storedMessages = nextMessages;
            if (
                friendshipId !== selectedFriendIdRef.current &&
                !drainingFriendshipsRef.current.has(friendshipId) &&
                !outgoingQueueByFriendRef.current.has(friendshipId) &&
                nextMessages.length > FRIEND_MESSAGES_PAGE_LIMIT
            ) {
                const splitIndex = nextMessages.length - FRIEND_MESSAGES_PAGE_LIMIT;
                pruneMessageRefsForMessages(nextMessages.slice(0, splitIndex));
                storedMessages = nextMessages.slice(splitIndex);
                hasMoreByFriendRef.current.set(friendshipId, true);
                exhaustedHistoryByFriendRef.current.delete(friendshipId);
            }
            if (messagesByFriendRef.current.has(friendshipId)) {
                messagesByFriendRef.current.delete(friendshipId);
            }
            messagesByFriendRef.current.set(friendshipId, storedMessages);
            if (messagesByFriendRef.current.size > MAX_CACHED_FRIEND_THREADS) {
                for (const candidateId of messagesByFriendRef.current.keys()) {
                    if (messagesByFriendRef.current.size <= MAX_CACHED_FRIEND_THREADS) {
                        break;
                    }
                    if (
                        candidateId === selectedFriendIdRef.current ||
                        drainingFriendshipsRef.current.has(candidateId) ||
                        outgoingQueueByFriendRef.current.has(candidateId)
                    ) {
                        continue;
                    }
                    evictCachedThread(candidateId);
                }
            }
        },
        [evictCachedThread, pruneMessageRefsForMessages],
    );

    const appendConfirmedMessage = useCallback(
        (friendshipId: string, rawConfirmed: FriendMessage, isLiveIncoming = false) => {
            const confirmed = normalizeMessageReactions(rawConfirmed);
            if (activeFetchLiveIdsRef.current?.friendshipId === friendshipId) {
                activeFetchLiveIdsRef.current.ids.add(confirmed.id);
            }
            const isActive = selectedFriendIdRef.current === friendshipId;
            const isHydrated = hydratedFriendsRef.current.has(friendshipId);
            if (
                (isHydrated || isActive) &&
                !pendingReactionsByMessageRef.current.has(confirmed.id)
            ) {
                confirmedReactionsByMessageRef.current.set(
                    confirmed.id,
                    confirmed.reactions ?? [],
                );
            }
            const cached = isHydrated ? messagesByFriendRef.current.get(friendshipId) : undefined;
            if (cached || isActive) {
                const base = cached ?? (isActive ? getOwnedActiveMessages(friendshipId) : []);
                const reply = confirmed.reply_to;
                const originalRecalled = reply && !reply.recalled && (
                    recentRecalledMessageIdsRef.current.has(reply.message_id) ||
                    base.some((message) =>
                        (message.id === reply.message_id && isFriendMessageRecalled(message)) ||
                        (message.reply_to?.message_id === reply.message_id && message.reply_to.recalled),
                    )
                );
                const safeMessage = originalRecalled
                    ? { ...confirmed, reply_to: { ...reply, body: '', recalled: true } }
                    : confirmed;
                const merged = mergeDeltaFriendMessages(base, [safeMessage]);
                if (isHydrated) {
                    setCachedFriendMessages(friendshipId, merged.messages);
                }
                if (isActive && merged.changed) {
                    setActiveThreadMessages(friendshipId, merged.messages);
                    if (isLiveIncoming && merged.addedIds.length > 0) {
                        markEnteringKeys(merged.addedIds);
                        if (!isNearBottomRef.current && !confirmed.is_mine) {
                            setHasUnseenReply(true);
                        }
                    }
                }
            }
        },
        [getOwnedActiveMessages, markEnteringKeys, setActiveThreadMessages, setCachedFriendMessages],
    );

    const updateMessageReactionsInState = useCallback(
        (friendshipId: string, messageId: string, reactions: FriendMessageReaction[]) => {
            const isHydrated = hydratedFriendsRef.current.has(friendshipId);
            const cached = isHydrated ? messagesByFriendRef.current.get(friendshipId) : undefined;
            if (selectedFriendIdRef.current === friendshipId) {
                const currentActive = cached ?? getOwnedActiveMessages(friendshipId);
                const patched = patchMessageReactions(currentActive, messageId, reactions);
                if (patched !== currentActive) {
                    if (isHydrated) {
                        setCachedFriendMessages(friendshipId, patched);
                    }
                    setActiveThreadMessages(friendshipId, patched);
                }
            } else if (cached) {
                const patchedCached = patchMessageReactions(cached, messageId, reactions);
                if (patchedCached !== cached) {
                    setCachedFriendMessages(friendshipId, patchedCached);
                }
            }
        },
        [getOwnedActiveMessages, setActiveThreadMessages, setCachedFriendMessages],
    );

    const applyRecalledMessageInState = useCallback(
        (
            friendshipId: string,
            messageId: string,
            recalledAt?: string,
            isLatestHint?: boolean,
        ) => {
            bumpFriendMutationEpoch(friendshipId);
            clearReplyTargetForFriend(friendshipId, messageId);
            const recalledIds = recentRecalledMessageIdsRef.current;
            recalledIds.add(messageId);
            if (recalledIds.size > MAX_RECENT_RECALLED_MESSAGE_IDS) {
                const oldestId = recalledIds.values().next().value;
                if (oldestId) {
                    recalledIds.delete(oldestId);
                }
            }
            clearReactionStateForMessage(messageId);

            setMessagePopover((current) => (current?.messageId === messageId ? null : current));
            setPendingRecall((current) =>
                current &&
                current.friendshipId === friendshipId &&
                current.messageId === messageId
                    ? null
                    : current,
            );

            let matchesLatestInLoadedThread = false;
            const isHydrated = hydratedFriendsRef.current.has(friendshipId);
            const cached = isHydrated ? messagesByFriendRef.current.get(friendshipId) : undefined;
            if (selectedFriendIdRef.current === friendshipId) {
                const currentActive = cached ?? getOwnedActiveMessages(friendshipId);
                if (
                    currentActive.length > 0 &&
                    currentActive[currentActive.length - 1].id === messageId
                ) {
                    matchesLatestInLoadedThread = true;
                }
                const patched = patchMessageRecalled(currentActive, messageId, recalledAt);
                if (patched !== currentActive) {
                    if (isHydrated) {
                        setCachedFriendMessages(friendshipId, patched);
                    }
                    setActiveThreadMessages(friendshipId, patched);
                }
            } else if (cached) {
                if (cached.length > 0 && cached[cached.length - 1].id === messageId) {
                    matchesLatestInLoadedThread = true;
                }
                const patchedCached = patchMessageRecalled(cached, messageId, recalledAt);
                if (patchedCached !== cached) {
                    setCachedFriendMessages(friendshipId, patchedCached);
                }
            }
            if (isLatestHint || matchesLatestInLoadedThread) {
                patchFriendLastMessageRecalled(friendshipId, recalledAt);
            }
        },
        [
            bumpFriendMutationEpoch,
            clearReactionStateForMessage,
            clearReplyTargetForFriend,
            getOwnedActiveMessages,
            patchFriendLastMessageRecalled,
            setActiveThreadMessages,
            setCachedFriendMessages,
        ],
    );

    const loadFriends = useCallback(
        async (
            mode: 'foreground' | 'background' = 'foreground',
            options?: { isSSEResync?: boolean },
        ): Promise<boolean> => {
            if (mode === 'background' && friendsForegroundPendingRef.current) {
                friendsDeferredRefreshRef.current = true;
                if (options?.isSSEResync && sseConnectedRef.current) {
                    pendingSSEResyncRef.current.friends = true;
                }
                return false;
            }
            friendsAbortRef.current?.abort();
            const controller = new AbortController();
            friendsAbortRef.current = controller;
            const epochAtStart = friendsMutationEpochRef.current;
            let shouldRunDeferredRefresh = false;

            if (mode === 'foreground') {
                friendsForegroundPendingRef.current = true;
                friendsDeferredRefreshRef.current = false;
                setFriendsLoading(true);
                setFriendsError(null);
                pollStepIndexRef.current = 0;
                resetPollScheduleRef.current?.();
            }

            try {
                const loaded = await apiClient.listFriends(controller.signal);
                if (unmountedRef.current || controller.signal.aborted) {
                    return false;
                }
                if (epochAtStart !== friendsMutationEpochRef.current) {
                    if (options?.isSSEResync && sseConnectedRef.current) {
                        pendingSSEResyncRef.current.friends = true;
                    }
                    return false;
                }
                const changed = !areFriendListsEqual(friendsRef.current, loaded);
                if (changed) {
                    friendsRef.current = loaded;
                    setFriends(loaded);
                }
                onFriendsLoadedRef.current?.(loaded);
                pendingInitialFriendIdRef.current = null;
                setFriendsError(null);
                if (mode === 'foreground' && friendsDeferredRefreshRef.current) {
                    shouldRunDeferredRefresh = true;
                }
                return changed;
            } catch (error) {
                if (unmountedRef.current || controller.signal.aborted) {
                    return false;
                }
                if (mode === 'foreground') {
                    setFriendsError(errorText(error, 'Không tải được danh sách bạn bè.'));
                }
                return false;
            } finally {
                if (friendsAbortRef.current === controller) {
                    friendsAbortRef.current = null;
                    if (mode === 'foreground') {
                        friendsForegroundPendingRef.current = false;
                        friendsDeferredRefreshRef.current = false;
                    }
                    if (!unmountedRef.current) {
                        setFriendsLoading(false);
                        if (
                            sseConnectedRef.current &&
                            pendingSSEResyncRef.current.friends &&
                            drainingFriendshipsRef.current.size === 0
                        ) {
                            triggerSSEResyncRef.current({ friends: true });
                        } else if (
                            shouldRunDeferredRefresh &&
                            drainingFriendshipsRef.current.size === 0
                        ) {
                            void loadFriends('background');
                        }
                    }
                }
            }
        },
        [],
    );

    const loadMessages = useCallback(
        async (
            friendshipId: string,
            mode: 'foreground' | 'background' = 'foreground',
            options?: { afterId?: string; skipCache?: boolean; isSSEResync?: boolean },
        ): Promise<boolean> => {
            if (mode === 'background' && messagesForegroundPendingRef.current === friendshipId) {
                messagesDeferredRefreshRef.current = friendshipId;
                if (options?.isSSEResync && sseConnectedRef.current) {
                    pendingSSEResyncRef.current.messages = true;
                }
                return false;
            }
            messagesAbortRef.current?.abort();
            const controller = new AbortController();
            messagesAbortRef.current = controller;
            const epochAtStart = getFriendMutationEpoch(friendshipId);
            const sseEpochAtStart = sseSessionEpochRef.current;
            const receivedDuringFetch = new Set<string>();
            activeFetchLiveIdsRef.current = { friendshipId, ids: receivedDuringFetch };
            let shouldRunDeferredRefresh = false;

            if (mode === 'foreground') {
                messagesForegroundPendingRef.current = friendshipId;
                messagesDeferredRefreshRef.current = null;
                setMessagesLoading(true);
                setMessagesError(null);
                pollStepIndexRef.current = 0;
                resetPollScheduleRef.current?.();
            }

            try {
                const hasOptions = Boolean(options?.afterId || options?.skipCache);
                const fetchOptions: { afterId?: string; skipCache?: boolean } | undefined =
                    hasOptions
                        ? {
                              ...(options?.afterId ? { afterId: options.afterId } : {}),
                              ...(options?.skipCache ? { skipCache: options.skipCache } : {}),
                          }
                        : undefined;
                const response = fetchOptions
                    ? await apiClient.listFriendMessages(
                        friendshipId,
                        100,
                        controller.signal,
                        fetchOptions,
                    )
                    : await apiClient.listFriendMessages(friendshipId, 100, controller.signal);
                if (
                    unmountedRef.current ||
                    controller.signal.aborted ||
                    selectedFriendIdRef.current !== friendshipId
                ) {
                    return false;
                }
                const wasHydrated = hydratedFriendsRef.current.has(friendshipId);
                if (wasHydrated && epochAtStart !== getFriendMutationEpoch(friendshipId)) {
                    if (
                        sseConnectedRef.current &&
                        (options?.isSSEResync ||
                            syncedSseEpochByFriendRef.current.get(friendshipId) !==
                                sseSessionEpochRef.current)
                    ) {
                        pendingSSEResyncRef.current.messages = true;
                    }
                    return false;
                }
                if (
                    !wasHydrated &&
                    (locallyUnfriendedIdsRef.current.has(friendshipId) ||
                        threadUnavailableRef.current)
                ) {
                    return false;
                }
                const existing =
                    (wasHydrated ? messagesByFriendRef.current.get(friendshipId) : undefined) ??
                    getOwnedActiveMessages(friendshipId);
                let existingById: Map<string, FriendMessage> | null = null;
                const incomingMessages = response.messages.map((item) => {
                    const normalized = normalizeMessageReactions(item);
                    if (isFriendMessageRecalled(normalized)) {
                        clearReactionStateForMessage(normalized.id);
                        return normalized;
                    }
                    if (pendingReactionsByMessageRef.current.has(item.id)) {
                        const currentConfirmed =
                            confirmedReactionsByMessageRef.current.get(item.id) ?? [];
                        confirmedReactionsByMessageRef.current.set(
                            item.id,
                            mergePeerReactionsIntoConfirmed(
                                currentConfirmed,
                                normalized.reactions ?? [],
                            ),
                        );
                        if (!existingById) {
                            existingById = new Map<string, FriendMessage>();
                            for (const existingItem of existing) {
                                existingById.set(existingItem.id, existingItem);
                            }
                        }
                        const localItem = existingById.get(item.id);
                        if (localItem) {
                            return { ...normalized, reactions: localItem.reactions };
                        }
                        return normalized;
                    }
                    confirmedReactionsByMessageRef.current.set(
                        normalized.id,
                        normalized.reactions ?? [],
                    );
                    return normalized;
                });
                const prevLength = existing.length;
                const prevLastId = existing[prevLength - 1]?.id;
                const merged = options?.afterId
                    ? mergeDeltaFriendMessages(existing, incomingMessages)
                    : reconcileFriendMessages(existing, incomingMessages, receivedDuringFetch);
                if (!options?.afterId) {
                    hydratedFriendsRef.current.add(friendshipId);
                }
                if (hydratedFriendsRef.current.has(friendshipId)) {
                    setCachedFriendMessages(friendshipId, merged.messages);
                }
                if (sseConnectedRef.current) {
                    syncedSseEpochByFriendRef.current.set(
                        friendshipId,
                        sseEpochAtStart,
                    );
                }
                const nextLast = merged.messages[merged.messages.length - 1];
                if (merged.changed || messagesOwnerIdRef.current !== friendshipId) {
                    setActiveThreadMessages(friendshipId, merged.messages);
                    if (merged.changed && mode === 'background' && prevLength > 0 && merged.addedIds.length > 0) {
                        markEnteringKeys(merged.addedIds);
                    }
                    if (
                        merged.changed &&
                        mode === 'background' &&
                        nextLast &&
                        nextLast.id !== prevLastId
                    ) {
                        if (
                            !sseConnectedRef.current &&
                            !nextLast.is_mine &&
                            !isFriendMessageRecalled(nextLast) &&
                            isViewingHumanThread(friendshipId)
                        ) {
                            playNotificationSound('pop');
                            announceLiveMessage(`${nextLast.sender_name}: ${nextLast.body}`);
                        }
                        if (!isNearBottomRef.current) {
                            setHasUnseenReply(true);
                        }
                    }
                }
                if (isViewingHumanThread(friendshipId)) {
                    onFriendRead?.(friendshipId);
                }
                threadUnavailableRef.current = false;
                setThreadUnavailable(false);
                unavailableSnapshotRef.current = null;
                setUnavailableFriendSnapshot(null);
                setMessagesError(null);
                if (
                    !options?.afterId &&
                    response.has_more !== undefined &&
                    !exhaustedHistoryByFriendRef.current.has(friendshipId) &&
                    (!hasMoreByFriendRef.current.has(friendshipId) || Boolean(response.has_more))
                ) {
                    const nextHasMore = Boolean(response.has_more);
                    hasMoreByFriendRef.current.set(friendshipId, nextHasMore);
                    if (selectedFriendIdRef.current === friendshipId) {
                        setHasMoreMessages(nextHasMore);
                    }
                }
                const existingIndex = friendsRef.current.findIndex(
                    (entry) => entry.friendship_id === response.friendship.friendship_id,
                );
                const friendshipChanged =
                    existingIndex !== -1 &&
                    !areFriendEntriesEqual(friendsRef.current[existingIndex], response.friendship);
                if (friendshipChanged) {
                    setFriends((current) => {
                        const index = current.findIndex(
                            (entry) => entry.friendship_id === response.friendship.friendship_id,
                        );
                        if (
                            index === -1 ||
                            areFriendEntriesEqual(current[index], response.friendship)
                        ) {
                            return current;
                        }
                        const next = current.slice();
                        next[index] = response.friendship;
                        friendsRef.current = next;
                        return next;
                    });
                }
                if (mode === 'foreground' && messagesDeferredRefreshRef.current === friendshipId) {
                    shouldRunDeferredRefresh = true;
                }
                return merged.changed || friendshipChanged;
            } catch (error) {
                if (
                    unmountedRef.current ||
                    controller.signal.aborted ||
                    selectedFriendIdRef.current !== friendshipId
                ) {
                    return false;
                }
                if (error instanceof ApiError && error.status === 404) {
                    const snapshot =
                        friendsRef.current.find((entry) => entry.friendship_id === friendshipId) ??
                        (unavailableSnapshotRef.current?.friendship_id === friendshipId
                            ? unavailableSnapshotRef.current
                            : null);
                    if (snapshot) {
                        unavailableSnapshotRef.current = snapshot;
                        setUnavailableFriendSnapshot(snapshot);
                    }
                    threadUnavailableRef.current = true;
                    setThreadUnavailable(true);
                    setMessagesError('Kết nối bạn bè này không còn tồn tại.');
                    void loadFriends('background');
                    return false;
                }
                if (mode === 'foreground') {
                    setMessagesError(errorText(error, 'Không tải được tin nhắn.'));
                }
                return false;
            } finally {
                if (activeFetchLiveIdsRef.current?.ids === receivedDuringFetch) {
                    activeFetchLiveIdsRef.current = null;
                }
                if (messagesAbortRef.current === controller) {
                    messagesAbortRef.current = null;
                    if (mode === 'foreground') {
                        messagesForegroundPendingRef.current = null;
                        messagesDeferredRefreshRef.current = null;
                    }
                    if (!unmountedRef.current) {
                        setMessagesLoading(false);
                        if (sseConnectedRef.current && pendingSSEResyncRef.current.messages) {
                            const currentFriendId = selectedFriendIdRef.current;
                            if (
                                !isHumanFriendId(currentFriendId) ||
                                threadUnavailableRef.current
                            ) {
                                pendingSSEResyncRef.current.messages = false;
                            } else if (!drainingFriendshipsRef.current.has(currentFriendId)) {
                                triggerSSEResyncRef.current({ messages: true });
                            }
                        } else if (
                            shouldRunDeferredRefresh &&
                            selectedFriendIdRef.current === friendshipId &&
                            !threadUnavailableRef.current &&
                            !drainingFriendshipsRef.current.has(friendshipId)
                        ) {
                            void loadMessages(friendshipId, 'background');
                        }
                    }
                }
            }
        },
        [
            announceLiveMessage,
            clearReactionStateForMessage,
            getFriendMutationEpoch,
            getOwnedActiveMessages,
            isViewingHumanThread,
            loadFriends,
            markEnteringKeys,
            onFriendRead,
            setActiveThreadMessages,
            setCachedFriendMessages,
        ],
    );

    const triggerSSEResync = useCallback(
        (
            targets: { friends?: boolean; messages?: boolean } = {
                friends: true,
                messages: true,
            },
        ) => {
            if (unmountedRef.current || !sseConnectedRef.current) {
                return;
            }
            if (targets.friends) {
                if (!friendsAbortRef.current && drainingFriendshipsRef.current.size === 0) {
                    pendingSSEResyncRef.current.friends = false;
                    void loadFriends('background', { isSSEResync: true });
                } else {
                    pendingSSEResyncRef.current.friends = true;
                }
            }
            if (targets.messages) {
                const currentFriendId = selectedFriendIdRef.current;
                if (!isHumanFriendId(currentFriendId) || threadUnavailableRef.current) {
                    pendingSSEResyncRef.current.messages = false;
                } else if (
                    !messagesAbortRef.current &&
                    !drainingFriendshipsRef.current.has(currentFriendId)
                ) {
                    pendingSSEResyncRef.current.messages = false;
                    void loadMessages(currentFriendId, 'background', { isSSEResync: true });
                } else {
                    pendingSSEResyncRef.current.messages = true;
                }
            }
        },
        [loadFriends, loadMessages],
    );

    const handleFriendSSEEvent = useCallback(
        (event: FriendSSEEvent) => {
            switch (event.type) {
                case 'friend_message': {
                    const targetId = event.friendship_id;
                    clearTypingForFriend(targetId);
                    let matchedPending: LocalOutgoingMessage | undefined;
                    if (event.message.is_mine) {
                        const existingList =
                            (hydratedFriendsRef.current.has(targetId)
                                ? messagesByFriendRef.current.get(targetId)
                                : undefined) ?? getOwnedActiveMessages(targetId);
                        const alreadyStored = existingList.some(
                            (item) => item.id === event.message.id,
                        );
                        if (!alreadyStored) {
                            const inFlightMessage = inFlightOutgoingByFriendRef.current.get(targetId);
                            if (
                                inFlightMessage &&
                                inFlightMessage.body === event.message.body &&
                                inFlightMessage.replyToMessageId ===
                                    event.message.reply_to?.message_id &&
                                !claimedClientKeysRef.current.has(inFlightMessage.clientKey)
                            ) {
                                matchedPending = inFlightMessage;
                                bindServerClientKey(event.message.id, matchedPending.clientKey);
                                removePendingMessage(targetId, matchedPending.id);
                            }
                        }
                    }
                    appendConfirmedMessage(targetId, event.message, !matchedPending);
                    if (
                        !event.message.is_mine &&
                        !isFriendMessageRecalled(event.message) &&
                        isViewingHumanThread(targetId)
                    ) {
                        if (!externalSseEnabled) {
                            playNotificationSound('pop');
                        }
                        announceLiveMessage(`${event.message.sender_name}: ${event.message.body}`);
                    }
                    patchFriendLastMessage(
                        targetId,
                        event.message.body,
                        event.message.created_at,
                        isFriendMessageRecalled(event.message),
                    );
                    break;
                }
                case 'friend_message_recalled': {
                    applyRecalledMessageInState(
                        event.friendship_id,
                        event.message_id,
                        event.recalled_at ?? event.message?.recalled_at ?? event.created_at,
                        event.is_latest_message,
                    );
                    break;
                }
                case 'friend_reaction': {
                    const sorted = sortReactionsCanonically(event.reactions);
                    if (pendingReactionsByMessageRef.current.has(event.message_id)) {
                        sseReactionDuringPendingRef.current.set(event.message_id, sorted);
                        const currentConfirmed =
                            confirmedReactionsByMessageRef.current.get(event.message_id) ?? [];
                        confirmedReactionsByMessageRef.current.set(
                            event.message_id,
                            mergePeerReactionsIntoConfirmed(currentConfirmed, sorted),
                        );
                        break;
                    }
                    const isActive = selectedFriendIdRef.current === event.friendship_id;
                    const isHydrated = hydratedFriendsRef.current.has(event.friendship_id);
                    if (isHydrated || isActive) {
                        confirmedReactionsByMessageRef.current.set(event.message_id, sorted);
                        updateMessageReactionsInState(
                            event.friendship_id,
                            event.message_id,
                            sorted,
                        );
                    }
                    break;
                }
                case 'friend_typing': {
                    setPeerTypingState(event.friendship_id, event.is_typing, event.expires_in_ms);
                    break;
                }
                case 'friendship_updated': {
                    const targetId = event.friendship_id;
                    if (event.action === 'removed') {
                        clearTypingForFriend(targetId);
                        evictCachedThread(targetId);
                        outgoingQueueByFriendRef.current.delete(targetId);
                        clearSendCooldownForFriend(targetId);
                        clearPendingForFriend(targetId);
                        clearFailedForFriend(targetId);
                        clearBlockedNoticeForFriend(targetId);
                        const isLocalUnfriend = locallyUnfriendedIdsRef.current.has(targetId);
                        if (selectedFriendIdRef.current === targetId) {
                            abortMessagesLoad();
                            setPendingRecall(null);
                            setRecallError(null);
                            if (!isLocalUnfriend) {
                                const snapshot =
                                    friendsRef.current.find(
                                        (entry) => entry.friendship_id === targetId,
                                    ) ?? null;
                                if (snapshot) {
                                    unavailableSnapshotRef.current = snapshot;
                                    setUnavailableFriendSnapshot(snapshot);
                                }
                                threadUnavailableRef.current = true;
                                setThreadUnavailable(true);
                                setMessagesError('Kết nối bạn bè này không còn tồn tại.');
                            }
                        }
                        setFriends((current) => {
                            const next = current.filter(
                                (entry) => entry.friendship_id !== targetId,
                            );
                            if (next.length === current.length) {
                                return current;
                            }
                            friendsRef.current = next;
                            return next;
                        });
                    } else if (event.friendship) {
                        const updatedEntry = event.friendship;
                        locallyUnfriendedIdsRef.current.delete(targetId);
                        setFriends((current) => {
                            const next = upsertFriendEntry(current, updatedEntry);
                            if (next !== current) {
                                friendsRef.current = next;
                            }
                            return next;
                        });
                    } else {
                        void loadFriends('background');
                    }
                    break;
                }
                case 'resync': {
                    sseSessionEpochRef.current += 1;
                    syncedSseEpochByFriendRef.current.clear();
                    triggerSSEResync();
                    break;
                }
            }
        },
        [
            appendConfirmedMessage,
            applyRecalledMessageInState,
            bindServerClientKey,
            clearBlockedNoticeForFriend,
            clearFailedForFriend,
            clearPendingForFriend,
            clearSendCooldownForFriend,
            clearTypingForFriend,
            evictCachedThread,
            loadFriends,
            patchFriendLastMessage,
            removePendingMessage,
            setPeerTypingState,
            triggerSSEResync,
            updateMessageReactionsInState,
        ],
    );

    const handleFriendSSEEventRef = useRef(handleFriendSSEEvent);
    handleFriendSSEEventRef.current = handleFriendSSEEvent;
    const triggerSSEResyncRef = useRef(triggerSSEResync);
    triggerSSEResyncRef.current = triggerSSEResync;

    useEffect(() => {
        unmountedRef.current = false;
        return () => {
            unmountedRef.current = true;
            abortFriendsLoad();
            abortMessagesLoad();
            olderMessagesAbortRef.current?.abort();
            clearAllTypingTimers();
            clearAllEnteringTimers();
            clearOutgoingQueues();
            messagesByFriendRef.current.clear();
            hydratedFriendsRef.current.clear();
            clientKeyByServerIdRef.current.clear();
            claimedClientKeysRef.current.clear();
            recentRecalledMessageIdsRef.current.clear();
            syncedSseEpochByFriendRef.current.clear();
            pendingSSEResyncRef.current = { friends: false, messages: false };
            clearAllReactionStates();
            locallyUnfriendedIdsRef.current.clear();
            pendingActionIdsRef.current.clear();
            unfriendingRef.current = false;
            recallingRef.current = false;
            messageMutationEpochByFriendRef.current.clear();
            draftsByFriendRef.current.clear();
            if (reactionErrorTimerRef.current !== null) {
                window.clearTimeout(reactionErrorTimerRef.current);
                reactionErrorTimerRef.current = null;
            }
            activeFetchLiveIdsRef.current = null;
        };
    }, [
        abortFriendsLoad,
        abortMessagesLoad,
        clearAllEnteringTimers,
        clearAllReactionStates,
        clearAllTypingTimers,
        clearOutgoingQueues,
    ]);

    useEffect(() => {
        if (previousUserIdRef.current === user.id) {
            return;
        }
        previousUserIdRef.current = user.id;
        abortFriendsLoad();
        abortMessagesLoad();
        clearAllTypingTimers();
        clearAllEnteringTimers();
        olderMessagesAbortRef.current?.abort();
        olderMessagesAbortRef.current = null;
        messagesByFriendRef.current.clear();
        setActiveThreadMessages(null, []);
        hasMoreByFriendRef.current.clear();
        exhaustedHistoryByFriendRef.current.clear();
        pendingPrependAnchorRef.current = null;
        setHasMoreMessages(false);
        setLoadingOlderMessages(false);
        setOlderMessagesError(null);
        hydratedFriendsRef.current.clear();
        clientKeyByServerIdRef.current.clear();
        claimedClientKeysRef.current.clear();
        recentRecalledMessageIdsRef.current.clear();
        syncedSseEpochByFriendRef.current.clear();
        pendingSSEResyncRef.current = { friends: false, messages: false };
        clearOutgoingQueues();
        setSendCooldownByFriend({});
        clearAllReactionStates();
        locallyUnfriendedIdsRef.current.clear();
        pendingActionIdsRef.current.clear();
        unfriendingRef.current = false;
        recallingRef.current = false;
        setPendingRecall(null);
        setRecallingMessageId(null);
        setRecallError(null);
        setPendingActionsById({});
        setNewFriend(null);
        setLiveAnnouncement(null);
        messageMutationEpochByFriendRef.current.clear();
        draftsByFriendRef.current.clear();
        if (reactionErrorTimerRef.current !== null) {
            window.clearTimeout(reactionErrorTimerRef.current);
            reactionErrorTimerRef.current = null;
        }
        setReactionError(null);
        activeFetchLiveIdsRef.current = null;
        pendingByFriendRef.current = {};
        setPendingByFriend({});
        setFailedByFriend({});
        setReplyTargetByFriend({});
        setBlockedNoticeByFriend({});
        setTypingByFriend({});
        unavailableSnapshotRef.current = null;
        setUnavailableFriendSnapshot(null);
        setEnteringKeys(new Set());
        setMessagePopover(null);
        setLocalCompanionSession(EMPTY_COMPANION_SESSION);
    }, [
        abortFriendsLoad,
        abortMessagesLoad,
        clearAllEnteringTimers,
        clearAllReactionStates,
        clearAllTypingTimers,
        clearOutgoingQueues,
        setActiveThreadMessages,
        user.id,
    ]);

    useEffect(() => {
        if (!externalSseEnabled) {
            return;
        }
        sseConnectedRef.current = externalSseConnected;
        if (!externalSseConnected) {
            pendingSSEResyncRef.current = { friends: false, messages: false };
        }
        setSseConnected(externalSseConnected);
        setSseReconnecting(externalSseReconnecting);
        setSseGracePending(externalSseGracePending);
    }, [
        externalSseConnected,
        externalSseEnabled,
        externalSseGracePending,
        externalSseReconnecting,
    ]);

    useEffect(() => {
        if (!externalSseEnabled || !registerExternalFriendSse) {
            return;
        }
        registerExternalFriendSse({
            onEvent: (event) => {
                handleFriendSSEEventRef.current(event);
            },
            onResync: () => {
                sseConnectedRef.current = true;
                sseSessionEpochRef.current += 1;
                syncedSseEpochByFriendRef.current.clear();
                triggerSSEResyncRef.current();
            },
        });
        return () => {
            registerExternalFriendSse(null);
        };
    }, [externalSseEnabled, registerExternalFriendSse]);

    useEffect(() => {
        if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
            return;
        }
        const mediaQuery = window.matchMedia('(max-width: 959px)');
        const sync = () => setIsNarrowViewport(mediaQuery.matches);
        sync();
        if (typeof mediaQuery.addEventListener === 'function') {
            mediaQuery.addEventListener('change', sync);
            return () => mediaQuery.removeEventListener('change', sync);
        }
        return undefined;
    }, []);

    useEffect(() => {
        if (closeMobileThreadNonce > 0) {
            setMobileThreadOpen(false);
        }
    }, [closeMobileThreadNonce]);

    useEffect(() => {
        if (!pendingRecall && focusComposerAfterRecallRef.current) {
            focusComposerAfterRecallRef.current = false;
            if (composerHandleRef.current) {
                composerHandleRef.current.focus();
            } else {
                timelineRef.current?.focus();
            }
        }
    }, [pendingRecall, timelineRef]);

    useEffect(() => {
        const isViewingThread =
            active && Boolean(selectedFriendId) && (!isNarrowViewport || mobileThreadOpen);
        onActiveThreadChange?.(isViewingThread ? selectedFriendId : null);
        const markVisibleThreadRead = () => {
            if (
                isViewingThread &&
                selectedFriendId &&
                isHumanFriendId(selectedFriendId) &&
                (typeof document === 'undefined' || document.visibilityState === 'visible')
            ) {
                onFriendRead?.(selectedFriendId);
            }
        };
        markVisibleThreadRead();
        document.addEventListener('visibilitychange', markVisibleThreadRead);
        return () => {
            document.removeEventListener('visibilitychange', markVisibleThreadRead);
            onActiveThreadChange?.(null);
        };
    }, [active, isNarrowViewport, mobileThreadOpen, onActiveThreadChange, onFriendRead, selectedFriendId]);

    useEffect(() => {
        if (externalSseEnabled) {
            return;
        }
        const token = apiClient.getToken();
        if (!token) {
            sseConnectedRef.current = false;
            setSseConnected(false);
            setSseGracePending(false);
            return;
        }
        let disposed = false;
        let hasConnectedOnce = false;
        let sawDisruption = false;
        setSseGracePending(true);
        let graceTimerId: number | null = window.setTimeout(() => {
            graceTimerId = null;
            if (!disposed) {
                setSseGracePending(false);
            }
        }, SSE_CONNECT_GRACE_MS);

        const clearGraceTimer = () => {
            if (graceTimerId !== null) {
                window.clearTimeout(graceTimerId);
                graceTimerId = null;
            }
        };

        const disconnect = connectFriendEvents(
            token,
            (event) => {
                if (!disposed) {
                    handleFriendSSEEventRef.current(event);
                }
            },
            (status, reason) => {
                if (disposed) {
                    return;
                }
                if (status === 'unauthorized') {
                    apiClient.expireSession(
                        token,
                        reason === 'account_disabled' ? 'Tài khoản đã bị khóa.' : undefined,
                    );
                }
                const isNowConnected = status === 'connected';
                sseConnectedRef.current = isNowConnected;
                setSseConnected(isNowConnected);
                setSseReconnecting(status === 'reconnecting');
                if (status !== 'connecting') {
                    clearGraceTimer();
                    setSseGracePending(false);
                }
                if (status === 'reconnecting' || status === 'disconnected') {
                    sawDisruption = true;
                    sseSessionEpochRef.current += 1;
                    syncedSseEpochByFriendRef.current.clear();
                    pendingSSEResyncRef.current = { friends: false, messages: false };
                } else if (status === 'connected') {
                    if (hasConnectedOnce || sawDisruption) {
                        sseSessionEpochRef.current += 1;
                        syncedSseEpochByFriendRef.current.clear();
                        triggerSSEResyncRef.current();
                    }
                    hasConnectedOnce = true;
                    sawDisruption = false;
                }
            },
        );

        return () => {
            disposed = true;
            clearGraceTimer();
            sseConnectedRef.current = false;
            setSseConnected(false);
            setSseReconnecting(false);
            setSseGracePending(false);
            pendingSSEResyncRef.current = { friends: false, messages: false };
            disconnect();
        };
    }, [externalSseEnabled, user.id]);

    useEffect(() => {
        void loadFriends('foreground');
        return () => {
            abortFriendsLoad();
        };
    }, [abortFriendsLoad, loadFriends, refreshNonce, user.id]);

    useEffect(() => {
        if (!initialFriendId) {
            return;
        }
        pendingInitialFriendIdRef.current = initialFriendId;
        if (selectedFriendIdRef.current !== initialFriendId) {
            abortMessagesLoad();
            selectedFriendIdRef.current = initialFriendId;
            if (isHumanFriendId(initialFriendId)) {
                const cached = hydratedFriendsRef.current.has(initialFriendId)
                    ? touchCachedThread(initialFriendId)
                    : undefined;
                setActiveThreadMessages(initialFriendId, cached ?? []);
            } else {
                setActiveThreadMessages(null, []);
            }
        }
        setSelectedFriendId(initialFriendId);
        setMobileThreadOpen(true);
    }, [abortMessagesLoad, initialFriendId, initialFriendNonce, setActiveThreadMessages, touchCachedThread]);

    useEffect(() => {
        if (friendsLoading) {
            return;
        }
        const latestSelectedId = selectedFriendIdRef.current;
        if (selectedFriendId === AI_COMPANION_THREAD_ID || latestSelectedId === AI_COMPANION_THREAD_ID) {
            return;
        }
        if (
            threadUnavailableRef.current &&
            unavailableSnapshotRef.current?.friendship_id === selectedFriendId
        ) {
            return;
        }
        if (
            pendingInitialFriendIdRef.current &&
            (selectedFriendId === pendingInitialFriendIdRef.current ||
                latestSelectedId === pendingInitialFriendIdRef.current) &&
            !acceptedFriends.some((entry) => entry.friendship_id === pendingInitialFriendIdRef.current)
        ) {
            return;
        }
        if (acceptedFriends.length === 0) {
            setSelectedFriendId((current) =>
                current === AI_COMPANION_THREAD_ID ? current : AI_COMPANION_THREAD_ID,
            );
            setActiveThreadMessages(null, []);
            setMobileThreadOpen(false);
            return;
        }
        const stillExists =
            selectedFriendId !== null &&
            acceptedFriends.some((entry) => entry.friendship_id === selectedFriendId);
        if (!stillExists) {
            if (isNarrowViewport && !mobileThreadOpen) {
                if (selectedFriendId !== null) {
                    setSelectedFriendId(null);
                }
                return;
            }
            const fallbackFriendId = acceptedFriends[0].friendship_id;
            setSelectedFriendId((current) => {
                if (current === AI_COMPANION_THREAD_ID) {
                    return current;
                }
                if (
                    current !== null &&
                    acceptedFriends.some((entry) => entry.friendship_id === current)
                ) {
                    return current;
                }
                return fallbackFriendId;
            });
            setMobileThreadOpen(false);
        }
    }, [acceptedFriends, friendsLoading, isNarrowViewport, mobileThreadOpen, selectedFriendId]);

    useEffect(() => {
        const previousFriendId = previousSelectedFriendIdRef.current;
        previousSelectedFriendIdRef.current = selectedFriendId;
        if (previousFriendId && previousFriendId !== selectedFriendId) {
            trimBackgroundCachedThread(previousFriendId, selectedFriendId);
        }
        setShowsFriendProfile(false);
        setMessagePopover(null);
        setPendingRecall(null);
        setRecallError(null);
        setRecallClockMs(Date.now());
        setLiveAnnouncement(null);
        clearAllEnteringTimers();
        setEnteringKeys(new Set());
        threadUnavailableRef.current = false;
        setThreadUnavailable(false);
        setUnavailableFriendSnapshot(null);
        setMessagesError(null);
        setReactionError(null);
        if (reactionErrorTimerRef.current !== null) {
            window.clearTimeout(reactionErrorTimerRef.current);
            reactionErrorTimerRef.current = null;
        }
        const restoredDraft = isHumanFriendId(selectedFriendId)
            ? (draftsByFriendRef.current.get(selectedFriendId) ?? '')
            : '';
        setHasDraft(restoredDraft.trim() !== '');
        shouldSnapToBottomRef.current = true;
        scrollToBottom(true);
        setHasUnseenReply(false);
        pendingSSEResyncRef.current.messages = false;
        pollStepIndexRef.current = 0;
        resetPollScheduleRef.current?.();
        if (!isHumanFriendId(selectedFriendId)) {
            abortMessagesLoad();
            setActiveThreadMessages(null, []);
            setMessagesLoading(false);
            return;
        }
        const cached = hydratedFriendsRef.current.has(selectedFriendId)
            ? touchCachedThread(selectedFriendId)
            : undefined;
        if (cached) {
            setActiveThreadMessages(selectedFriendId, cached);
            setMessagesLoading(false);
            const syncedForCurrentSSE =
                sseConnectedRef.current &&
                syncedSseEpochByFriendRef.current.get(selectedFriendId) ===
                    sseSessionEpochRef.current;
            if (!syncedForCurrentSSE) {
                void loadMessages(selectedFriendId, 'background');
            }
        } else {
            if (messagesOwnerIdRef.current !== selectedFriendId) {
                setActiveThreadMessages(selectedFriendId, []);
            }
            void loadMessages(selectedFriendId, 'foreground');
        }
        return () => {
            abortMessagesLoad();
        };
    }, [
        abortMessagesLoad,
        clearAllEnteringTimers,
        loadMessages,
        scrollToBottom,
        selectedFriendId,
        setActiveThreadMessages,
        touchCachedThread,
        trimBackgroundCachedThread,
    ]);

    useEffect(() => {
        if (!active || !messagePopover) {
            return;
        }
        const handleKeyDown = (event: globalThis.KeyboardEvent) => {
            if (event.key === 'Escape') {
                setMessagePopover(null);
            }
        };
        const handlePointerDown = (event: PointerEvent) => {
            if (event.target instanceof Element &&
                event.target.closest('[data-message-popover]')?.getAttribute('data-message-popover') === messagePopover.messageId) {
                return;
            }
            setMessagePopover(null);
        };
        document.addEventListener('keydown', handleKeyDown);
        document.addEventListener('pointerdown', handlePointerDown);
        return () => {
            document.removeEventListener('keydown', handleKeyDown);
            document.removeEventListener('pointerdown', handlePointerDown);
        };
    }, [active, messagePopover]);

    useEffect(() => {
        if (!active || sseConnected || sseGracePending) {
            resetPollScheduleRef.current = null;
            return;
        }
        let cancelled = false;
        let timerId: number | null = null;

        const clearTimer = () => {
            if (timerId !== null) {
                window.clearTimeout(timerId);
                timerId = null;
            }
        };

        const currentDelayMs = () =>
            applyPollJitter(
                FRIENDS_POLL_STEPS_MS[
                    Math.min(pollStepIndexRef.current, FRIENDS_POLL_STEPS_MS.length - 1)
                ],
            );

        const scheduleNext = () => {
            clearTimer();
            if (
                cancelled ||
                sseConnectedRef.current ||
                document.visibilityState !== 'visible' ||
                navigator.onLine === false
            ) {
                return;
            }
            timerId = window.setTimeout(() => {
                timerId = null;
                if (cancelled || sseConnectedRef.current) {
                    return;
                }
                if (
                    document.visibilityState !== 'visible' ||
                    navigator.onLine === false ||
                    pendingActionIdsRef.current.size > 0 ||
                    unfriendingRef.current
                ) {
                    scheduleNext();
                    return;
                }
                const currentFriendId = selectedFriendIdRef.current;
                const tasks: Promise<boolean>[] = [];
                if (!friendsAbortRef.current && drainingFriendshipsRef.current.size === 0) {
                    tasks.push(loadFriends('background'));
                }
                if (
                    isHumanFriendId(currentFriendId) &&
                    !threadUnavailableRef.current &&
                    !messagesAbortRef.current &&
                    !drainingFriendshipsRef.current.has(currentFriendId)
                ) {
                    tasks.push(loadMessages(currentFriendId, 'background'));
                }
                if (tasks.length === 0) {
                    scheduleNext();
                    return;
                }
                void Promise.all(tasks)
                    .then((results) => {
                        if (cancelled) {
                            return;
                        }
                        if (results.some(Boolean)) {
                            pollStepIndexRef.current = 0;
                        } else {
                            pollStepIndexRef.current = Math.min(
                                pollStepIndexRef.current + 1,
                                FRIENDS_POLL_STEPS_MS.length - 1,
                            );
                        }
                    })
                    .finally(() => {
                        if (!cancelled) {
                            scheduleNext();
                        }
                    });
            }, currentDelayMs());
        };

        const resetAndReschedule = () => {
            pollStepIndexRef.current = 0;
            scheduleNext();
        };

        resetPollScheduleRef.current = resetAndReschedule;

        const handleWakeReset = () => {
            if (cancelled || document.visibilityState !== 'visible' || navigator.onLine === false) {
                return;
            }
            const now = Date.now();
            if (now - lastWakeResetAtRef.current < WAKE_RESET_DEDUP_MS) {
                return;
            }
            lastWakeResetAtRef.current = now;
            resetAndReschedule();
        };

        const handleStateChange = () => {
            if (cancelled || document.visibilityState !== 'visible' || navigator.onLine === false) {
                clearTimer();
                if (!friendsForegroundPendingRef.current) {
                    friendsAbortRef.current?.abort();
                }
                if (messagesForegroundPendingRef.current === null) {
                    messagesAbortRef.current?.abort();
                }
                return;
            }
            handleWakeReset();
        };

        const handleFocus = () => {
            handleWakeReset();
        };

        document.addEventListener('visibilitychange', handleStateChange);
        window.addEventListener('focus', handleFocus);
        window.addEventListener('online', handleStateChange);
        window.addEventListener('offline', handleStateChange);
        scheduleNext();

        return () => {
            cancelled = true;
            if (resetPollScheduleRef.current === resetAndReschedule) {
                resetPollScheduleRef.current = null;
            }
            clearTimer();
            document.removeEventListener('visibilitychange', handleStateChange);
            window.removeEventListener('focus', handleFocus);
            window.removeEventListener('online', handleStateChange);
            window.removeEventListener('offline', handleStateChange);
        };
    }, [active, loadFriends, loadMessages, sseConnected, sseGracePending]);

    const lastDisplayMessageKey = displayMessages[displayMessages.length - 1]?.clientKey;
    useEffect(() => {
        if (!lastDisplayMessageKey) {
            return;
        }
        if (shouldSnapToBottomRef.current) {
            shouldSnapToBottomRef.current = false;
            scrollToLatest(true);
        }
    }, [lastDisplayMessageKey, scrollToLatest]);

    useEffect(() => {
        const wasOpen = prevMobileThreadOpenRef.current;
        prevMobileThreadOpenRef.current = mobileThreadOpen;
        if (!wasOpen && mobileThreadOpen && isHumanFriendId(selectedFriendId)) {
            scrollToLatest(true);
        }
    }, [mobileThreadOpen, scrollToLatest, selectedFriendId]);

    useEffect(() => {
        if (!newFriend) return;
        const timer = window.setTimeout(() => setNewFriend(null), 2700);
        return () => window.clearTimeout(timer);
    }, [newFriend]);

    const handleAcceptPending = useCallback(async (friendshipId: string) => {
        if (pendingActionIdsRef.current.has(friendshipId)) {
            return;
        }
        const ownerUserId = userIdRef.current;
        pendingActionIdsRef.current.add(friendshipId);
        friendsMutationEpochRef.current += 1;
        setPendingActionsById((current) => ({ ...current, [friendshipId]: 'accept' }));
        setPendingActionError(null);
        try {
            const accepted = await apiClient.acceptFriendRequest(friendshipId);
            if (unmountedRef.current || userIdRef.current !== ownerUserId) {
                return;
            }
            friendsMutationEpochRef.current += 1;
            setNewFriend(accepted);
            setFriends((current) => {
                const next = upsertFriendEntry(current, accepted);
                friendsRef.current = next;
                return next;
            });
        } catch (error) {
            if (!unmountedRef.current && userIdRef.current === ownerUserId) {
                setPendingActionError(errorText(error, 'Không chấp nhận được lời mời kết bạn.'));
            }
        } finally {
            pendingActionIdsRef.current.delete(friendshipId);
            if (!unmountedRef.current && userIdRef.current === ownerUserId) {
                setPendingActionsById((current) => {
                    if (!(friendshipId in current)) {
                        return current;
                    }
                    const next = { ...current };
                    delete next[friendshipId];
                    return next;
                });
            }
        }
    }, []);

    const handleRemovePending = useCallback(async (friendshipId: string) => {
        if (pendingActionIdsRef.current.has(friendshipId)) {
            return;
        }
        const ownerUserId = userIdRef.current;
        pendingActionIdsRef.current.add(friendshipId);
        friendsMutationEpochRef.current += 1;
        setPendingActionsById((current) => ({ ...current, [friendshipId]: 'remove' }));
        setPendingActionError(null);
        try {
            await apiClient.deleteFriendship(friendshipId);
            if (unmountedRef.current || userIdRef.current !== ownerUserId) {
                return;
            }
            friendsMutationEpochRef.current += 1;
            setFriends((current) => {
                const next = current.filter((entry) => entry.friendship_id !== friendshipId);
                friendsRef.current = next;
                return next;
            });
        } catch (error) {
            if (!unmountedRef.current && userIdRef.current === ownerUserId) {
                setPendingActionError(errorText(error, 'Không thể cập nhật lời mời.'));
            }
        } finally {
            pendingActionIdsRef.current.delete(friendshipId);
            if (!unmountedRef.current && userIdRef.current === ownerUserId) {
                setPendingActionsById((current) => {
                    if (!(friendshipId in current)) {
                        return current;
                    }
                    const next = { ...current };
                    delete next[friendshipId];
                    return next;
                });
            }
        }
    }, []);

    const handleUnfriend = async (): Promise<void> => {
        if (!activeFriend || unfriendingRef.current) {
            return;
        }
        const targetId = activeFriend.friendship_id;
        const ownerUserId = userIdRef.current;
        unfriendingRef.current = true;
        locallyUnfriendedIdsRef.current.add(targetId);
        friendsMutationEpochRef.current += 1;
        bumpFriendMutationEpoch(targetId);
        setUnfriending(true);
        try {
            try {
                await apiClient.deleteFriendship(targetId);
            } catch (error) {
                if (unmountedRef.current || userIdRef.current !== ownerUserId) {
                    return;
                }
                if (!(error instanceof ApiError && error.status === 404)) {
                    locallyUnfriendedIdsRef.current.delete(targetId);
                    throw error;
                }
            }
            if (unmountedRef.current || userIdRef.current !== ownerUserId) {
                return;
            }
            friendsMutationEpochRef.current += 1;
            bumpFriendMutationEpoch(targetId);
            clearTypingForFriend(targetId);
            evictCachedThread(targetId);
            outgoingQueueByFriendRef.current.delete(targetId);
            clearSendCooldownForFriend(targetId);
            setFriends((current) => {
                const next = current.filter((entry) => entry.friendship_id !== targetId);
                friendsRef.current = next;
                return next;
            });
            clearPendingForFriend(targetId);
            clearFailedForFriend(targetId);
            clearBlockedNoticeForFriend(targetId);
            if (selectedFriendIdRef.current === targetId) {
                abortMessagesLoad();
                olderMessagesAbortRef.current?.abort();
                olderMessagesAbortRef.current = null;
                threadUnavailableRef.current = false;
                setThreadUnavailable(false);
                unavailableSnapshotRef.current = null;
                setUnavailableFriendSnapshot(null);
                setMessagesError(null);
                pendingPrependAnchorRef.current = null;
                setHasMoreMessages(false);
                setLoadingOlderMessages(false);
                setOlderMessagesError(null);
                setActiveThreadMessages(null, []);
                setShowsFriendProfile(false);
                setMobileThreadOpen(false);
            }
        } finally {
            if (userIdRef.current === ownerUserId) {
                unfriendingRef.current = false;
                if (!unmountedRef.current) {
                    setUnfriending(false);
                }
            }
        }
    };

    const drainOutgoingQueue = useCallback(
        async (targetId: string): Promise<void> => {
            if (
                unmountedRef.current ||
                drainingFriendshipsRef.current.has(targetId) ||
                sendCooldownTimersRef.current.has(targetId)
            ) {
                return;
            }
            drainingFriendshipsRef.current.add(targetId);
            try {
                while (true) {
                    if (unmountedRef.current || locallyUnfriendedIdsRef.current.has(targetId)) {
                        outgoingQueueByFriendRef.current.delete(targetId);
                        return;
                    }
                    const queue = outgoingQueueByFriendRef.current.get(targetId);
                    if (!queue || queue.length === 0) {
                        outgoingQueueByFriendRef.current.delete(targetId);
                        break;
                    }
                    const localMessage = queue[0];
                    const ownerUserId = userIdRef.current;
                    if (
                        selectedFriendIdRef.current === targetId &&
                        threadUnavailableRef.current
                    ) {
                        outgoingQueueByFriendRef.current.delete(targetId);
                        clearPendingForFriend(targetId);
                        break;
                    }
                    friendsMutationEpochRef.current += 1;
                    bumpFriendMutationEpoch(targetId);
                    pollStepIndexRef.current = 0;
                    resetPollScheduleRef.current?.();

                    try {
                        inFlightOutgoingByFriendRef.current.set(targetId, localMessage);
                        const sent = localMessage.replyToMessageId
                            ? await apiClient.sendFriendMessage(targetId, localMessage.body, localMessage.replyToMessageId)
                            : await apiClient.sendFriendMessage(targetId, localMessage.body);
                        if (inFlightOutgoingByFriendRef.current.get(targetId) === localMessage) {
                            inFlightOutgoingByFriendRef.current.delete(targetId);
                        }
                        if (
                            unmountedRef.current ||
                            userIdRef.current !== ownerUserId ||
                            locallyUnfriendedIdsRef.current.has(targetId) ||
                            outgoingQueueByFriendRef.current.get(targetId) !== queue
                        ) {
                            return;
                        }
                        queue.shift();
                        friendsMutationEpochRef.current += 1;
                        bumpFriendMutationEpoch(targetId);
                        pollStepIndexRef.current = 0;
                        resetPollScheduleRef.current?.();
                        bindServerClientKey(sent.id, localMessage.clientKey);
                        removePendingMessage(targetId, localMessage.id);
                        appendConfirmedMessage(targetId, sent);
                        playNotificationSound('send');
                        patchFriendLastMessage(targetId, sent.body, sent.created_at);
                    } catch (error) {
                        if (inFlightOutgoingByFriendRef.current.get(targetId) === localMessage) {
                            inFlightOutgoingByFriendRef.current.delete(targetId);
                        }
                        if (
                            unmountedRef.current ||
                            userIdRef.current !== ownerUserId ||
                            locallyUnfriendedIdsRef.current.has(targetId) ||
                            outgoingQueueByFriendRef.current.get(targetId) !== queue
                        ) {
                            return;
                        }
                        const isDefinitiveClientRejection =
                            error instanceof ApiError &&
                            error.status >= 400 &&
                            error.status < 500;
                        if (
                            isDefinitiveClientRejection &&
                            claimedClientKeysRef.current.has(localMessage.clientKey)
                        ) {
                            claimedClientKeysRef.current.delete(localMessage.clientKey);
                            for (const [serverId, boundKey] of clientKeyByServerIdRef.current) {
                                if (boundKey === localMessage.clientKey) {
                                    clientKeyByServerIdRef.current.delete(serverId);
                                }
                            }
                        }
                        if (
                            !isDefinitiveClientRejection &&
                            claimedClientKeysRef.current.has(localMessage.clientKey)
                        ) {
                            queue.shift();
                            removePendingMessage(targetId, localMessage.id);
                            friendsMutationEpochRef.current += 1;
                            bumpFriendMutationEpoch(targetId);
                            pollStepIndexRef.current = 0;
                            resetPollScheduleRef.current?.();
                            continue;
                        }
                        if (
                            error instanceof ApiError &&
                            error.status === 429 &&
                            error.serverMessage === 'sending too fast'
                        ) {
                            const retryAt =
                                performance.now() + Math.max(1, error.retryAfterSeconds ?? 1) * 1000;
                            const updateCooldown = () => {
                                if (
                                    unmountedRef.current ||
                                    userIdRef.current !== ownerUserId ||
                                    outgoingQueueByFriendRef.current.get(targetId) !== queue
                                ) {
                                    clearSendCooldownForFriend(targetId);
                                    return;
                                }
                                const remainingMs = retryAt - performance.now();
                                if (remainingMs <= 0) {
                                    clearSendCooldownForFriend(targetId);
                                    void drainOutgoingQueue(targetId);
                                    return;
                                }
                                setSendCooldownByFriend((current) => ({
                                    ...current,
                                    [targetId]: Math.ceil(remainingMs / 1000),
                                }));
                                sendCooldownTimersRef.current.set(
                                    targetId,
                                    window.setTimeout(updateCooldown, remainingMs % 1000 || 1000),
                                );
                            };
                            updateCooldown();
                            break;
                        }
                        queue.shift();
                        removePendingMessage(targetId, localMessage.id);
                        if (error instanceof ApiError && error.code === 'profanity_blocked') {
                            outgoingQueueByFriendRef.current.delete(targetId);
                            clearPendingForFriend(targetId);
                            setBlockedNoticeByFriend((current) => ({
                                ...current,
                                [targetId]: error.message,
                            }));
                            if (selectedFriendIdRef.current === targetId) {
                                setComposerShakeNonce((count) => count + 1);
                                if (!hasDraftRef.current) {
                                    const replyToMessageId = localMessage.replyToMessageId;
                                    if (replyToMessageId) {
                                        setReplyTargetByFriend((current) => ({
                                            ...current,
                                            [targetId]: current[targetId] ?? replyToMessageId,
                                        }));
                                    }
                                    composerHandleRef.current?.loadDraft(localMessage.body);
                                }
                            } else if (!draftsByFriendRef.current.has(targetId)) {
                                draftsByFriendRef.current.set(targetId, localMessage.body);
                                const replyToMessageId = localMessage.replyToMessageId;
                                if (replyToMessageId) {
                                    setReplyTargetByFriend((current) => ({
                                        ...current,
                                        [targetId]: current[targetId] ?? replyToMessageId,
                                    }));
                                }
                            }
                            break;
                        } else if (error instanceof ApiError && error.status === 404) {
                            outgoingQueueByFriendRef.current.delete(targetId);
                            clearPendingForFriend(targetId);
                            clearFailedForFriend(targetId);
                            if (selectedFriendIdRef.current === targetId) {
                                const snapshot =
                                    friendsRef.current.find(
                                        (entry) => entry.friendship_id === targetId,
                                    ) ??
                                    (unavailableSnapshotRef.current?.friendship_id === targetId
                                        ? unavailableSnapshotRef.current
                                        : null);
                                if (snapshot) {
                                    unavailableSnapshotRef.current = snapshot;
                                    setUnavailableFriendSnapshot(snapshot);
                                }
                                threadUnavailableRef.current = true;
                                setThreadUnavailable(true);
                                setMessagesError('Kết nối bạn bè này không còn tồn tại.');
                            }
                            pendingSSEResyncRef.current.friends = false;
                            void loadFriends('background');
                            break;
                        } else {
                            const replyUnavailable = error instanceof ApiError &&
                                error.serverMessage.includes('reply target unavailable');
                            setFailedByFriend((current) => ({
                                ...current,
                                [targetId]: {
                                    message: localMessage,
                                    error: errorText(error, 'Không gửi được tin nhắn. Thử lại.'),
                                    replyUnavailable,
                                },
                            }));
                            break;
                        }
                    }
                }
            } finally {
                drainingFriendshipsRef.current.delete(targetId);
                if (!unmountedRef.current && sseConnectedRef.current) {
                    const pending = pendingSSEResyncRef.current;
                    if (pending.friends || pending.messages) {
                        triggerSSEResyncRef.current({
                            friends: pending.friends,
                            messages: pending.messages,
                        });
                    }
                }
            }
        },
        [
            appendConfirmedMessage,
            bindServerClientKey,
            bumpFriendMutationEpoch,
            clearFailedForFriend,
            clearPendingForFriend,
            clearSendCooldownForFriend,
            loadFriends,
            patchFriendLastMessage,
            removePendingMessage,
        ],
    );

    const enqueueLocalMessage = useCallback(
        (localMessage: LocalOutgoingMessage, prepend = false): boolean => {
            const targetId = localMessage.friendshipId;
            if (selectedFriendIdRef.current === targetId && threadUnavailableRef.current) {
                return false;
            }
            clearFailedForFriend(targetId);
            clearBlockedNoticeForFriend(targetId);
            const queue = outgoingQueueByFriendRef.current.get(targetId) ?? [];
            if (prepend) {
                queue.unshift(localMessage);
            } else {
                queue.push(localMessage);
            }
            outgoingQueueByFriendRef.current.set(targetId, queue);
            setPendingByFriend((current) => {
                const existing = current[targetId] ?? EMPTY_LOCAL_OUTGOING_LIST;
                const nextList = prepend
                    ? [localMessage, ...existing]
                    : [...existing, localMessage];
                const next = {
                    ...current,
                    [targetId]: nextList,
                };
                pendingByFriendRef.current = next;
                return next;
            });
            if (!prepend) {
                markEnteringKeys([localMessage.clientKey]);
            }
            if (selectedFriendIdRef.current === targetId) {
                scrollToLatest();
            }
            void drainOutgoingQueue(targetId);
            return true;
        },
        [
            clearBlockedNoticeForFriend,
            clearFailedForFriend,
            drainOutgoingQueue,
            markEnteringKeys,
            scrollToLatest,
        ],
    );

    const canSend =
        Boolean(activeFriend) &&
        !threadUnavailable &&
        !unfriending &&
        sendCooldownSeconds === 0 &&
        failedSendAttempt === null;
    const activeFriendIdRef = useRef<string | null>(activeFriend?.friendship_id ?? null);
    activeFriendIdRef.current = activeFriend?.friendship_id ?? null;
    const canSendRef = useRef(canSend);
    canSendRef.current = canSend;

    const handleReply = useCallback((messageId: string) => {
        const friendshipId = activeFriendIdRef.current;
        if (!friendshipId || threadUnavailableRef.current || recentRecalledMessageIdsRef.current.has(messageId)) {
            return;
        }
        const source = getOwnedActiveMessages(friendshipId).find((item) =>
            item.id === messageId && item.friendship_id === friendshipId && !isFriendMessageRecalled(item),
        );
        if (source) {
            setReplyTargetByFriend((current) => ({ ...current, [friendshipId]: messageId }));
            composerHandleRef.current?.focus();
        }
    }, [getOwnedActiveMessages]);

    const handleCancelReply = useCallback(() => {
        const friendshipId = activeFriendIdRef.current;
        if (friendshipId) {
            clearReplyTargetForFriend(friendshipId);
            composerHandleRef.current?.focus();
        }
    }, [clearReplyTargetForFriend]);

    const submitText = useCallback(
        (rawText: string): boolean => {
            const targetId = activeFriendIdRef.current;
            const trimmed = rawText.trim();
            if (!targetId || !trimmed || !canSendRef.current || threadUnavailableRef.current) {
                return false;
            }
            const localId = newLocalMessageId();
            const localMessage: LocalOutgoingMessage = {
                id: localId,
                clientKey: localId,
                friendshipId: targetId,
                body: trimmed,
                createdAt: new Date().toISOString(),
                ...(replyTarget?.friendship_id === targetId ? { replyToMessageId: replyTarget.id } : {}),
            };
            if (!enqueueLocalMessage(localMessage)) {
                return false;
            }
            draftsByFriendRef.current.delete(targetId);
            clearReplyTargetForFriend(targetId);
            setHasDraft(false);
            composerHandleRef.current?.reset();
            return true;
        },
        [clearReplyTargetForFriend, enqueueLocalMessage, replyTarget],
    );

    const handleRetryFailed = useCallback(
        (attempt: FailedSendAttempt) => {
            if (
                !activeFriendIdRef.current ||
                attempt.message.friendshipId !== activeFriendIdRef.current
            ) {
                return;
            }
            if (attempt.replyUnavailable) {
                const { replyToMessageId: _omitted, ...withoutReply } = attempt.message;
                enqueueLocalMessage(withoutReply, true);
                return;
            }
            enqueueLocalMessage(attempt.message, true);
        },
        [enqueueLocalMessage],
    );

    const handleDiscardFailed = useCallback(
        (attempt: FailedSendAttempt) => {
            const targetId = attempt.message.friendshipId;
            setFailedByFriend((current) => {
                if (current[targetId]?.message.id !== attempt.message.id) {
                    return current;
                }
                const next = { ...current };
                delete next[targetId];
                return next;
            });
            const remaining = outgoingQueueByFriendRef.current.get(targetId);
            if (remaining && remaining.length > 0) {
                void drainOutgoingQueue(targetId);
            }
        },
        [drainOutgoingQueue],
    );

    const handleEditFailed = useCallback(
        (attempt: FailedSendAttempt) => {
            if (hasDraftRef.current) {
                return;
            }
            handleDiscardFailed(attempt);
            clearReplyTargetForFriend(attempt.message.friendshipId);
            if (attempt.message.replyToMessageId && !attempt.replyUnavailable) {
                handleReply(attempt.message.replyToMessageId);
            }
            composerHandleRef.current?.loadDraft(attempt.message.body);
        },
        [clearReplyTargetForFriend, handleDiscardFailed, handleReply],
    );

    const drainReactionQueue = useCallback(
        async (messageId: string): Promise<void> => {
            if (drainingReactionMessagesRef.current.has(messageId)) {
                return;
            }
            const initialIntent = desiredReactionByMessageRef.current.get(messageId);
            if (!initialIntent) {
                return;
            }
            const targetId = initialIntent.friendshipId;
            const ownerUserId = userIdRef.current;
            const startSessionEpoch = reactionSessionEpochRef.current;
            const startEpoch = reactionEpochByMessageRef.current.get(messageId) ?? 0;
            inFlightReactionDrainsRef.current.set(
                messageId,
                (inFlightReactionDrainsRef.current.get(messageId) ?? 0) + 1,
            );
            drainingReactionMessagesRef.current.add(messageId);
            let lastError: unknown = null;

            const isAborted = () =>
                unmountedRef.current ||
                userIdRef.current !== ownerUserId ||
                reactionSessionEpochRef.current !== startSessionEpoch ||
                (reactionEpochByMessageRef.current.get(messageId) ?? 0) !== startEpoch ||
                recentRecalledMessageIdsRef.current.has(messageId);

            try {
                while (true) {
                    if (isAborted()) {
                        return;
                    }
                    const intent = desiredReactionByMessageRef.current.get(messageId);
                    if (!intent) {
                        break;
                    }
                    const confirmed = confirmedReactionsByMessageRef.current.get(messageId) ?? [];
                    const confirmedMyEmoji =
                        confirmed.find((item) => item.reacted_by_me)?.emoji ?? null;
                    if (intent.desiredEmoji === confirmedMyEmoji) {
                        lastError = null;
                        break;
                    }
                    const emojiToSend = intent.desiredEmoji ?? confirmedMyEmoji;
                    if (!emojiToSend) {
                        lastError = null;
                        break;
                    }
                    const sentVersion = reactionIntentVersionRef.current.get(messageId) ?? 0;
                    sseReactionDuringPendingRef.current.delete(messageId);

                    try {
                        const result = await apiClient.toggleFriendMessageReaction(
                            intent.friendshipId,
                            messageId,
                            emojiToSend,
                        );
                        if (isAborted()) {
                            return;
                        }
                        const serverReactions = sortReactionsCanonically(result.reactions);
                        const sseDuringPending = sseReactionDuringPendingRef.current.get(messageId);
                        sseReactionDuringPendingRef.current.delete(messageId);
                        const reconciledReactions = sseDuringPending
                            ? mergePeerReactionsIntoConfirmed(serverReactions, sseDuringPending)
                            : serverReactions;
                        confirmedReactionsByMessageRef.current.set(messageId, reconciledReactions);
                        lastError = null;
                        if ((reactionIntentVersionRef.current.get(messageId) ?? 0) === sentVersion) {
                            break;
                        }
                    } catch (error) {
                        if (isAborted()) {
                            return;
                        }
                        lastError = error;
                        if ((reactionIntentVersionRef.current.get(messageId) ?? 0) === sentVersion) {
                            break;
                        }
                    }
                }
            } finally {
                const aborted = isAborted();
                const remainingDrains = (inFlightReactionDrainsRef.current.get(messageId) ?? 1) - 1;
                if (remainingDrains <= 0) {
                    inFlightReactionDrainsRef.current.delete(messageId);
                    reactionEpochByMessageRef.current.delete(messageId);
                } else {
                    inFlightReactionDrainsRef.current.set(messageId, remainingDrains);
                }
                if (!aborted) {
                    drainingReactionMessagesRef.current.delete(messageId);
                    pendingReactionsByMessageRef.current.delete(messageId);
                    sseReactionDuringPendingRef.current.delete(messageId);
                    desiredReactionByMessageRef.current.delete(messageId);
                    const finalReactions =
                        confirmedReactionsByMessageRef.current.get(messageId) ?? [];
                    updateMessageReactionsInState(targetId, messageId, finalReactions);
                    if (lastError !== null && activeFriendIdRef.current === targetId) {
                        setReactionError(
                            errorText(lastError, 'Không thể cập nhật biểu cảm. Vui lòng thử lại.'),
                        );
                        if (reactionErrorTimerRef.current !== null) {
                            window.clearTimeout(reactionErrorTimerRef.current);
                        }
                        reactionErrorTimerRef.current = window.setTimeout(() => {
                            reactionErrorTimerRef.current = null;
                            setReactionError(null);
                        }, 4000);
                    }
                }
            }
        },
        [updateMessageReactionsInState],
    );

    const handleToggleReaction = useCallback(
        (messageId: string, emoji: string) => {
            const targetId = activeFriendIdRef.current;
            if (!targetId || threadUnavailableRef.current) {
                return;
            }
            const currentMessages =
                (hydratedFriendsRef.current.has(targetId)
                    ? messagesByFriendRef.current.get(targetId)
                    : undefined) ?? getOwnedActiveMessages(targetId);
            const targetMessage = currentMessages.find((item) => item.id === messageId);
            if (!targetMessage || isFriendMessageRecalled(targetMessage)) {
                return;
            }
            if (!confirmedReactionsByMessageRef.current.has(messageId)) {
                confirmedReactionsByMessageRef.current.set(
                    messageId,
                    sortReactionsCanonically(targetMessage.reactions ?? []),
                );
            }
            const optimisticReactions = applyOptimisticReactionToggle(
                targetMessage.reactions ?? [],
                emoji,
            );
            const desiredEmoji =
                optimisticReactions.find((item) => item.reacted_by_me)?.emoji ?? null;
            reactionIntentVersionRef.current.set(
                messageId,
                (reactionIntentVersionRef.current.get(messageId) ?? 0) + 1,
            );
            desiredReactionByMessageRef.current.set(messageId, {
                friendshipId: targetId,
                desiredEmoji,
            });
            pendingReactionsByMessageRef.current.set(messageId, 1);

            updateMessageReactionsInState(targetId, messageId, optimisticReactions);
            void drainReactionQueue(messageId);
        },
        [drainReactionQueue, getOwnedActiveMessages, updateMessageReactionsInState],
    );

    const handleOpenMessagePopover = useCallback(
        (
            messageId: string,
            kind: MessagePopoverKind,
            wrapRect: DOMRect | null,
            triggerRect?: DOMRect | null,
        ) => {
            setMessagePopover((current) => {
                if (current?.messageId === messageId && current.kind === kind) {
                    return null;
                }
                const timelineRect = timelineRef.current?.getBoundingClientRect();
                const menuHeight = isNarrowViewportRef.current
                    ? kind === 'actions'
                        ? 112
                        : 64
                    : kind === 'actions'
                      ? 94
                      : 58;
                let placement: MessagePopover['placement'] = 'above';
                let offsetTopPx: number | undefined;
                if (wrapRect && timelineRect) {
                    const above = wrapRect.top - timelineRect.top;
                    const below = timelineRect.bottom - wrapRect.bottom;
                    if (above < menuHeight && below < menuHeight && triggerRect) {
                        const triggerAbove = triggerRect.top - timelineRect.top;
                        const triggerBelow = timelineRect.bottom - triggerRect.bottom;
                        const openBelowTrigger = triggerAbove < menuHeight && triggerBelow >= triggerAbove;
                        const desiredTop = openBelowTrigger
                            ? triggerRect.bottom - wrapRect.top + 6
                            : triggerRect.top - wrapRect.top - menuHeight - 6;
                        const minTop = timelineRect.top - wrapRect.top + 8;
                        const maxTop = timelineRect.bottom - wrapRect.top - menuHeight - 8;
                        offsetTopPx = Math.max(minTop, Math.min(desiredTop, maxTop));
                        placement = openBelowTrigger ? 'below' : 'above';
                    } else if (above < menuHeight && below >= above) {
                        placement = 'below';
                    }
                }
                return {
                    messageId,
                    kind,
                    placement,
                    offsetTopPx,
                };
            });
        },
        [],
    );

    const handleCloseMessagePopover = useCallback(() => {
        setMessagePopover(null);
    }, []);

    const handleRequestRecall = useCallback((messageId: string) => {
        const targetId = activeFriendIdRef.current;
        if (!targetId || threadUnavailableRef.current || recallingRef.current) {
            return;
        }
        setMessagePopover(null);
        setRecallError(null);
        setPendingRecall({ friendshipId: targetId, messageId });
    }, []);

    const handleConfirmRecall = useCallback(async () => {
        if (recallingRef.current || !pendingRecall || threadUnavailableRef.current) {
            return;
        }
        const { friendshipId: targetId, messageId } = pendingRecall;
        const ownerUserId = userIdRef.current;
        recallingRef.current = true;
        setRecallingMessageId(messageId);
        setRecallError(null);
        friendsMutationEpochRef.current += 1;
        bumpFriendMutationEpoch(targetId);

        try {
            const recalled = await apiClient.recallFriendMessage(targetId, messageId);
            if (unmountedRef.current || userIdRef.current !== ownerUserId) {
                return;
            }
            friendsMutationEpochRef.current += 1;
            bumpFriendMutationEpoch(targetId);
            applyRecalledMessageInState(targetId, messageId, recalled.recalled_at);
            focusComposerAfterRecallRef.current = true;
            setPendingRecall(null);
            setRecallError(null);
        } catch (error) {
            if (unmountedRef.current || userIdRef.current !== ownerUserId) {
                return;
            }
            if (
                error instanceof ApiError &&
                error.status === 400 &&
                error.serverMessage.toLowerCase().includes('recall window expired')
            ) {
                setRecallClockMs(Date.now());
            }
            setRecallError(errorText(error, 'Không thể thu hồi tin nhắn.'));
        } finally {
            recallingRef.current = false;
            if (!unmountedRef.current) {
                setRecallingMessageId(null);
            }
        }
    }, [applyRecalledMessageInState, bumpFriendMutationEpoch, pendingRecall]);

    const handleTypingActivity = useCallback((friendshipId: string, isTyping: boolean) => {
        if (!apiClient.getToken() || !sseConnectedRef.current) {
            return;
        }
        if (selectedFriendIdRef.current === friendshipId && threadUnavailableRef.current) {
            return;
        }
        void apiClient.sendFriendTyping(friendshipId, isTyping).catch(() => {});
    }, []);

    const handleDismissBlockedNotice = useCallback(() => {
        const targetId = activeFriendIdRef.current;
        if (targetId) {
            clearBlockedNoticeForFriend(targetId);
        }
    }, [clearBlockedNoticeForFriend]);

    const handleDraftChange = useCallback((friendshipId: string, value: string) => {
        if (value) {
            draftsByFriendRef.current.set(friendshipId, value);
        } else {
            draftsByFriendRef.current.delete(friendshipId);
        }
    }, []);

    const loadOlderMessages = useCallback(async () => {
        const friendshipId = selectedFriendIdRef.current;
        if (!friendshipId || loadingOlderMessages || threadUnavailableRef.current) {
            return;
        }
        const currentMessages =
            messagesByFriendRef.current.get(friendshipId) ?? getOwnedActiveMessages(friendshipId);
        const oldestId = currentMessages[0]?.id;
        if (!oldestId) {
            hasMoreByFriendRef.current.set(friendshipId, false);
            setHasMoreMessages(false);
            return;
        }

        olderMessagesAbortRef.current?.abort();
        const controller = new AbortController();
        olderMessagesAbortRef.current = controller;
        setLoadingOlderMessages(true);
        setOlderMessagesError(null);

        try {
            const response = await apiClient.listFriendMessages(
                friendshipId,
                FRIEND_MESSAGES_PAGE_LIMIT,
                controller.signal,
                { beforeId: oldestId },
            );
            if (
                unmountedRef.current ||
                controller.signal.aborted ||
                selectedFriendIdRef.current !== friendshipId ||
                threadUnavailableRef.current
            ) {
                return;
            }
            const incomingOlder = (response.messages ?? []).map(normalizeMessageReactions);
            const latestList =
                messagesByFriendRef.current.get(friendshipId) ??
                getOwnedActiveMessages(friendshipId);
            const prepended = prependOlderFriendMessages(latestList, incomingOlder);
            const nextHasMore = Boolean(response.has_more) && incomingOlder.length > 0 && prepended.changed;
            hasMoreByFriendRef.current.set(friendshipId, nextHasMore);
            if (!nextHasMore) {
                exhaustedHistoryByFriendRef.current.add(friendshipId);
            }
            setHasMoreMessages(nextHasMore);
            if (prepended.changed) {
                const container = timelineRef.current;
                if (container) {
                    pendingPrependAnchorRef.current = {
                        friendshipId,
                        prevScrollHeight: container.scrollHeight,
                        prevScrollTop: container.scrollTop,
                    };
                }
                shouldSnapToBottomRef.current = false;
                hydratedFriendsRef.current.add(friendshipId);
                setCachedFriendMessages(friendshipId, prepended.messages);
                setActiveThreadMessages(friendshipId, prepended.messages);
            }
        } catch (error) {
            if (
                unmountedRef.current ||
                controller.signal.aborted ||
                (error instanceof Error && error.name === 'AbortError') ||
                selectedFriendIdRef.current !== friendshipId
            ) {
                return;
            }
            setOlderMessagesError(
                error instanceof ApiError ? error.message : 'Không tải được tin nhắn cũ hơn.',
            );
        } finally {
            if (olderMessagesAbortRef.current === controller) {
                olderMessagesAbortRef.current = null;
                setLoadingOlderMessages(false);
            }
        }
    }, [
        getOwnedActiveMessages,
        loadingOlderMessages,
        setActiveThreadMessages,
        setCachedFriendMessages,
        timelineRef,
    ]);

    useEffect(() => {
        olderMessagesAbortRef.current?.abort();
        olderMessagesAbortRef.current = null;
        pendingPrependAnchorRef.current = null;
        setLoadingOlderMessages(false);
        setOlderMessagesError(null);
        setHasMoreMessages(Boolean(selectedFriendId && hasMoreByFriendRef.current.get(selectedFriendId)));
    }, [selectedFriendId]);

    useEffect(() => {
        return () => {
            olderMessagesAbortRef.current?.abort();
        };
    }, []);

    useLayoutEffect(() => {
        const anchor = pendingPrependAnchorRef.current;
        if (!anchor || anchor.friendshipId !== selectedFriendId) {
            return;
        }
        pendingPrependAnchorRef.current = null;
        const container = timelineRef.current;
        if (!container) {
            return;
        }
        const delta = container.scrollHeight - anchor.prevScrollHeight;
        if (delta > 0) {
            container.scrollTop = anchor.prevScrollTop + delta;
        }
    }, [messages, selectedFriendId, timelineRef]);

    const handleLock = useCallback(() => {
        abortFriendsLoad();
        abortMessagesLoad();
        clearAllTypingTimers();
        clearAllEnteringTimers();
        clearOutgoingQueues();
        setSendCooldownByFriend({});
        setReplyTargetByFriend({});
        olderMessagesAbortRef.current?.abort();
        olderMessagesAbortRef.current = null;
        messagesByFriendRef.current.clear();
        setActiveThreadMessages(null, []);
        hasMoreByFriendRef.current.clear();
        exhaustedHistoryByFriendRef.current.clear();
        pendingPrependAnchorRef.current = null;
        setHasMoreMessages(false);
        setLoadingOlderMessages(false);
        setOlderMessagesError(null);
        hydratedFriendsRef.current.clear();
        clientKeyByServerIdRef.current.clear();
        claimedClientKeysRef.current.clear();
        recentRecalledMessageIdsRef.current.clear();
        syncedSseEpochByFriendRef.current.clear();
        clearAllReactionStates();
        locallyUnfriendedIdsRef.current.clear();
        pendingActionIdsRef.current.clear();
        unfriendingRef.current = false;
        recallingRef.current = false;
        setPendingRecall(null);
        setRecallingMessageId(null);
        setRecallError(null);
        setPendingActionsById({});
        setNewFriend(null);
        setLiveAnnouncement(null);
        messageMutationEpochByFriendRef.current.clear();
        draftsByFriendRef.current.clear();
        if (reactionErrorTimerRef.current !== null) {
            window.clearTimeout(reactionErrorTimerRef.current);
            reactionErrorTimerRef.current = null;
        }
        setReactionError(null);
        activeFetchLiveIdsRef.current = null;
        onLock();
    }, [
        abortFriendsLoad,
        abortMessagesLoad,
        clearAllEnteringTimers,
        clearAllReactionStates,
        clearAllTypingTimers,
        clearOutgoingQueues,
        onLock,
        setActiveThreadMessages,
    ]);

    const handleSelectThread = useCallback(
        (threadId: string) => {
            if (selectedFriendIdRef.current !== threadId) {
                abortMessagesLoad();
                selectedFriendIdRef.current = threadId;
                if (isHumanFriendId(threadId)) {
                    const cached = hydratedFriendsRef.current.has(threadId)
                        ? touchCachedThread(threadId)
                        : undefined;
                    setActiveThreadMessages(threadId, cached ?? []);
                } else {
                    setActiveThreadMessages(null, []);
                }
            }
            setSelectedFriendId(threadId);
            setMobileThreadOpen(true);
            if (isHumanFriendId(threadId)) {
                onFriendRead?.(threadId);
            }
        },
        [abortMessagesLoad, onFriendRead, setActiveThreadMessages, touchCachedThread],
    );

    const handleBackToList = useCallback(() => {
        setMobileThreadOpen(false);
    }, []);

    const hasPendingRequests = incomingRequests.length > 0 || outgoingRequests.length > 0;
    const isMobileThreadActive = mobileThreadOpen && Boolean(isAICompanionSelected || activeFriend);

    useEffect(() => {
        onMobileThreadOpenChange?.(active && isMobileThreadActive);
        return () => {
            onMobileThreadOpenChange?.(false);
        };
    }, [active, isMobileThreadActive, onMobileThreadOpenChange]);
    const showsWelcomeState =
        activeFriend !== null &&
        !messagesLoading &&
        !messagesError &&
        !threadUnavailable &&
        displayMessages.length === 0 &&
        hydratedFriendsRef.current.has(activeFriend.friendship_id);

    const railTopContent = useMemo(
        () => (
            <div className="st-friends-rail-top">
                <header className="st-friends-rail-head">
                    <div className="st-friends-rail-head-copy">
                        <h1 className="st-friends-rail-title">Bạn bè</h1>
                        <p className="st-friends-rail-subtitle">
                            AI đồng hành &amp; bạn bè
                        </p>
                    </div>
                    <div className="st-friends-head-actions">
                        {canScanQR ? (
                            <button
                                type="button"
                                className="st-btn st-friends-rail-btn st-friends-mobile-only-action"
                                onClick={onOpenScanner}
                            >
                                <ScanLine size={15} aria-hidden="true" />
                                Quét QR
                            </button>
                        ) : null}
                        <button
                            type="button"
                            className="st-btn st-friends-rail-btn st-friends-mobile-only-action"
                            onClick={onShowMyQR ?? onOpenProfile}
                        >
                            <QrCode size={15} aria-hidden="true" />
                            {canScanQR ? 'Hồ sơ & QR của tôi' : 'Hiện QR của tôi'}
                        </button>
                        <button
                            type="button"
                            className="st-btn st-btn--ghost st-friends-rail-btn"
                            onClick={handleLock}
                        >
                            <Lock size={15} aria-hidden="true" />
                            Khóa
                        </button>
                    </div>
                </header>

                <FriendInlineSearchForm resetKey={user.id} onSearchCode={onSearchCode} />

                {friendsError ? (
                    <div className="st-friends-rail-alert">
                        <Notice tone="yellow" icon={TriangleAlert} role="alert">
                            <p>{friendsError}</p>
                            <button
                                type="button"
                                className="st-btn st-btn--ghost st-friends-retry-btn"
                                onClick={() => void loadFriends('foreground')}
                            >
                                <RefreshCw size={15} aria-hidden="true" />
                                Thử lại
                            </button>
                        </Notice>
                    </div>
                ) : null}

                {hasPendingRequests ? (
                    <section
                        className="st-friends-pending"
                        aria-labelledby="st-friends-pending-title"
                    >
                        <div className="st-friends-pending-header">
                            <h2 className="st-friends-pending-heading" id="st-friends-pending-title">
                                Lời mời kết bạn
                                <span className="st-count">
                                    {incomingRequests.length + outgoingRequests.length}
                                </span>
                            </h2>
                            <button
                                type="button"
                                className="st-icon-btn st-friends-pending-toggle"
                                aria-expanded={pendingExpanded}
                                aria-label={
                                    pendingExpanded
                                        ? 'Thu gọn lời mời kết bạn'
                                        : 'Mở rộng lời mời kết bạn'
                                }
                                onClick={() => setPendingExpanded((prev) => !prev)}
                            >
                                <ChevronDown
                                    size={16}
                                    className={pendingExpanded ? 'is-expanded' : ''}
                                    aria-hidden="true"
                                />
                            </button>
                        </div>

                        {pendingExpanded ? (
                            <>
                                {pendingActionError ? (
                                    <Notice tone="red" icon={TriangleAlert} role="alert">
                                        <p>{pendingActionError}</p>
                                    </Notice>
                                ) : null}

                                {incomingRequests.length > 0 ? (
                                    <ul
                                        className="st-friends-pending-list"
                                        aria-label="Lời mời đến"
                                    >
                                        {incomingRequests.map((entry) => {
                                            const rowAction =
                                                pendingActionsById[entry.friendship_id];
                                            const rowBusy = rowAction !== undefined;
                                            const acceptBusy = rowAction === 'accept';
                                            const removeBusy = rowAction === 'remove';
                                            return (
                                                <li
                                                    key={entry.friendship_id}
                                                    className="st-friends-pending-row"
                                                >
                                                    <FriendAvatar
                                                        name={entry.display_name}
                                                        size={34}
                                                    />
                                                    <div className="st-friends-pending-meta">
                                                        <strong className="st-friends-pending-name">
                                                            {entry.display_name}
                                                        </strong>
                                                        <span className="st-hint st-mono">
                                                            {entry.friend_code}
                                                        </span>
                                                    </div>
                                                    <div className="st-friends-pending-actions">
                                                        <button
                                                            type="button"
                                                            className="st-btn st-btn--primary st-friends-compact-btn"
                                                            disabled={rowBusy}
                                                            onClick={() =>
                                                                void handleAcceptPending(
                                                                    entry.friendship_id,
                                                                )
                                                            }
                                                        >
                                                            {acceptBusy ? (
                                                                <Loader2
                                                                    size={14}
                                                                    className="icon-spin"
                                                                    aria-hidden="true"
                                                                />
                                                            ) : (
                                                                <Check size={14} aria-hidden="true" />
                                                            )}
                                                            {acceptBusy ? 'Đang nhận…' : 'Chấp nhận'}
                                                        </button>
                                                        <button
                                                            type="button"
                                                            className="st-btn st-friends-compact-btn"
                                                            disabled={rowBusy}
                                                            onClick={() =>
                                                                void handleRemovePending(
                                                                    entry.friendship_id,
                                                                )
                                                            }
                                                        >
                                                            {removeBusy ? (
                                                                <Loader2
                                                                    size={14}
                                                                    className="icon-spin"
                                                                    aria-hidden="true"
                                                                />
                                                            ) : (
                                                                <X size={14} aria-hidden="true" />
                                                            )}
                                                            {removeBusy ? 'Đang xử lý…' : 'Từ chối'}
                                                        </button>
                                                    </div>
                                                </li>
                                            );
                                        })}
                                    </ul>
                                ) : null}

                                {outgoingRequests.length > 0 ? (
                                    <ul
                                        className="st-friends-pending-list"
                                        aria-label="Lời mời đã gửi"
                                    >
                                        {outgoingRequests.map((entry) => {
                                            const rowAction =
                                                pendingActionsById[entry.friendship_id];
                                            const rowBusy = rowAction !== undefined;
                                            const removeBusy = rowAction === 'remove';
                                            return (
                                                <li
                                                    key={entry.friendship_id}
                                                    className="st-friends-pending-row"
                                                >
                                                    <FriendAvatar
                                                        name={entry.display_name}
                                                        size={34}
                                                    />
                                                    <div className="st-friends-pending-meta">
                                                        <strong className="st-friends-pending-name">
                                                            {entry.display_name}
                                                        </strong>
                                                        <span className="st-hint st-mono">
                                                            {entry.friend_code} · Đã gửi lời mời
                                                        </span>
                                                    </div>
                                                    <div className="st-friends-pending-actions">
                                                        <button
                                                            type="button"
                                                            className="st-btn st-friends-compact-btn"
                                                            disabled={rowBusy}
                                                            onClick={() =>
                                                                void handleRemovePending(
                                                                    entry.friendship_id,
                                                                )
                                                            }
                                                        >
                                                            {removeBusy ? (
                                                                <Loader2
                                                                    size={14}
                                                                    className="icon-spin"
                                                                    aria-hidden="true"
                                                                />
                                                            ) : null}
                                                            {removeBusy ? 'Đang hủy…' : 'Hủy lời mời'}
                                                        </button>
                                                    </div>
                                                </li>
                                            );
                                        })}
                                    </ul>
                                ) : null}
                            </>
                        ) : null}
                    </section>
                ) : null}
            </div>
        ),
        [
            canScanQR,
            friendsError,
            handleAcceptPending,
            handleLock,
            handleRemovePending,
            hasPendingRequests,
            incomingRequests,
            loadFriends,
            onOpenProfile,
            onOpenScanner,
            onSearchCode,
            onShowMyQR,
            outgoingRequests,
            pendingActionError,
            pendingActionsById,
            pendingExpanded,
            user.id,
        ],
    );

    return (
        <div className={`st-friends${isMobileThreadActive ? ' is-thread-open' : ''}`}>
            {newFriend && (
                <div key={newFriend.friendship_id} className="st-friends-accepted" role="status">
                    <ShieldHighFive size={128} />
                    <span>Đã kết bạn với {newFriend.display_name}</span>
                </div>
            )}
            <div
                className={`st-friends-workspace${isMobileThreadActive ? ' is-thread-open' : ''}`}
            >
                <FriendThreadList
                    headerContent={railTopContent}
                    companionDisplayName={companionDisplayName}
                    isAICompanionSelected={isAICompanionSelected}
                    acceptedFriends={acceptedFriends}
                    selectedFriendId={selectedFriendId}
                    unreadFriendIds={unreadFriendIds}
                    typingByFriend={typingByFriend}
                    friendsLoading={friendsLoading}
                    hasAnyFriends={friends.length > 0}
                    loadFailed={friendsError !== null}
                    canScanQR={canScanQR}
                    onSelectThread={handleSelectThread}
                />

                <section
                    className="st-friends-chat-pane"
                    aria-label={
                        isAICompanionSelected
                            ? `Khung chat với ${companionDisplayName}`
                            : 'Khung chat với bạn bè'
                    }
                >
                    {isAICompanionSelected ? (
                        <Suspense fallback={<Spinner label="Đang mở trợ lý AI…" />}>
                            <CompanionView
                                user={user}
                                sessionState={resolvedCompanionSession}
                                onSessionStateChange={resolvedOnCompanionSessionChange}
                                who5Handoff={who5Handoff}
                                onWHO5HandoffConsumed={onWHO5HandoffConsumed}
                                embedded
                                onBack={handleBackToList}
                                onUserUpdated={onUserUpdated}
                                onTriggerRedReport={onTriggerRedReport}
                                onOpenReport={onOpenReport}
                                onOpenCases={onOpenCases}
                            />
                        </Suspense>
                    ) : !activeFriend ? (
                        <div className="st-empty st-friends-chat-placeholder">
                            <span className="st-empty-icon">
                                <MessagesSquare size={22} aria-hidden="true" />
                            </span>
                            <strong>Chọn một cuộc trò chuyện</strong>
                            <span>Tin nhắn với AI đồng hành và bạn bè sẽ hiển thị tại đây.</span>
                        </div>
                    ) : (
                        <>
                            <header className="st-friends-chat-head">
                                <button
                                    type="button"
                                    className="st-icon-btn st-friends-mobile-back"
                                    aria-label="Quay lại danh sách bạn bè"
                                    onClick={() => setMobileThreadOpen(false)}
                                >
                                    <ArrowLeft size={18} aria-hidden="true" />
                                </button>

                                <div className="st-friends-identity">
                                    <FriendAvatar name={activeFriend.display_name} size={42} />
                                    <div className="st-friends-identity-copy">
                                        <h2 className="st-friends-chat-name st-friends-identity-name">
                                            {activeFriend.display_name}
                                        </h2>
                                        <p
                                            className="st-friends-chat-subtitle"
                                            id="st-friends-identity-subtitle"
                                        >
                                            {isActiveFriendTyping ? (
                                                <span className="st-friends-typing-status">
                                                    Đang soạn tin…
                                                </span>
                                            ) : sseReconnecting ? (
                                                <span className="st-friends-reconnecting">
                                                    Đang kết nối lại…
                                                </span>
                                            ) : (
                                                <>
                                                    Bạn bè ·{' '}
                                                    <span className="st-mono">
                                                        {activeFriend.friend_code}
                                                    </span>
                                                </>
                                            )}
                                        </p>
                                    </div>
                                </div>

                                <div className="st-friends-chat-head-actions">
                                    <button
                                        type="button"
                                        className="st-icon-btn st-friends-info-btn"
                                        onClick={handleLock}
                                        aria-label="Khóa nhanh"
                                        title="Khóa phiên riêng tư"
                                    >
                                        <Lock size={18} aria-hidden="true" />
                                    </button>
                                    <button
                                        type="button"
                                        className="st-icon-btn st-friends-info-btn"
                                        onClick={() => setShowsFriendProfile(true)}
                                        aria-label="Thông tin bạn bè"
                                        aria-haspopup="dialog"
                                        title="Thông tin bạn bè"
                                    >
                                        <Info size={20} aria-hidden="true" />
                                    </button>
                                </div>
                            </header>

                            <div className="st-friends-stage">
                                {messagesError ? (
                                    <div className="st-friends-chat-banner">
                                        <Notice tone="yellow" icon={TriangleAlert} role="alert">
                                            <p>{messagesError}</p>
                                            {!threadUnavailable ? (
                                                <button
                                                    type="button"
                                                    className="st-btn st-btn--ghost st-friends-retry-btn"
                                                    onClick={() =>
                                                        void loadMessages(
                                                            activeFriend.friendship_id,
                                                            'foreground',
                                                        )
                                                    }
                                                >
                                                    <RefreshCw size={15} aria-hidden="true" />
                                                    Thử lại
                                                </button>
                                            ) : null}
                                        </Notice>
                                    </div>
                                ) : null}
                                {reactionError ? (
                                    <div className="st-friends-chat-banner">
                                        <Notice tone="yellow" icon={TriangleAlert} role="alert">
                                            <p>{reactionError}</p>
                                        </Notice>
                                    </div>
                                ) : null}
                                {sendCooldownSeconds > 0 ? (
                                    <div className="st-friends-chat-banner">
                                        <Notice tone="yellow" icon={Clock} role="status">
                                            <p>Tin nhắn sẽ tự gửi sau {sendCooldownSeconds} giây.</p>
                                        </Notice>
                                    </div>
                                ) : null}

                                <div className="st-friends-transcript-wrap">
                                    <div
                                        ref={setTimeline}
                                        className="st-friends-timeline"
                                        tabIndex={-1}
                                        data-scroll-contain
                                    >
                                        {messagesLoading && displayMessages.length === 0 ? (
                                            <Spinner label="Đang tải tin nhắn…" />
                                        ) : showsWelcomeState ? (
                                            <div className="st-friends-welcome">
                                                <div className="st-friends-welcome-hero">
                                                    <FriendAvatar
                                                        name={activeFriend.display_name}
                                                        size={76}
                                                    />
                                                    <span className="st-friends-welcome-title">
                                                        {activeFriend.display_name}
                                                    </span>
                                                    <span className="st-friends-welcome-sub">
                                                        Bạn bè · Bảo vệ bằng mã khóa 4 chữ số
                                                    </span>
                                                </div>
                                                <div
                                                    className="st-friends-starters"
                                                    role="group"
                                                    aria-label="Lời chào gợi ý"
                                                >
                                                    {FRIEND_GREETING_STARTERS.map((starter) => (
                                                        <button
                                                            key={starter}
                                                            type="button"
                                                            className="st-friends-starter-chip"
                                                            disabled={!canSend}
                                                            onClick={() => submitText(starter)}
                                                        >
                                                            <Sparkles size={14} aria-hidden="true" />
                                                            {starter}
                                                        </button>
                                                    ))}
                                                </div>
                                            </div>
                                        ) : (
                                            <>
                                                {hasMoreMessages || loadingOlderMessages || olderMessagesError ? (
                                                    <div className="st-friends-load-older">
                                                        {olderMessagesError ? (
                                                            <p className="st-hint st-hint--error" role="alert">
                                                                {olderMessagesError}
                                                            </p>
                                                        ) : null}
                                                        <button
                                                            type="button"
                                                            className="st-btn st-btn--ghost st-friends-load-older-btn"
                                                            disabled={loadingOlderMessages}
                                                            onClick={() => void loadOlderMessages()}
                                                        >
                                                            {loadingOlderMessages ? 'Đang tải tin nhắn cũ…' : 'Tải tin nhắn cũ hơn'}
                                                        </button>
                                                    </div>
                                                ) : null}
                                                <FriendMessageLog
                                                    friendDisplayName={activeFriend.display_name}
                                                    displayMessages={displayMessages}
                                                    enteringKeys={enteringKeys}
                                                    failedSendAttempt={failedSendAttempt}
                                                    editFailedDisabled={
                                                        failedSendAttempt !== null ? hasDraft : false
                                                    }
                                                    messagePopover={messagePopover}
                                                    interactionsDisabled={threadUnavailable}
                                                    onOpenMessagePopover={handleOpenMessagePopover}
                                                    onCloseMessagePopover={handleCloseMessagePopover}
                                                    onToggleReaction={handleToggleReaction}
                                                    onRequestRecall={handleRequestRecall}
                                                    onReply={handleReply}
                                                    onDiscardFailed={handleDiscardFailed}
                                                    onEditFailed={handleEditFailed}
                                                    onRetryFailed={handleRetryFailed}
                                                />
                                            </>
                                        )}
                                        {isActiveFriendTyping && !threadUnavailable ? (
                                            <div
                                                className="st-friends-bubble-row is-incoming is-first is-last st-friends-typing-row"
                                                role="status"
                                                aria-live="polite"
                                            >
                                                <FriendAvatar
                                                    name={activeFriend.display_name}
                                                    size={28}
                                                />
                                                <div className="st-friends-bubble-stack">
                                                    <div className="st-friends-bubble st-friends-typing-bubble">
                                                        <span className="sr-only">
                                                            {activeFriend.display_name} đang soạn
                                                            tin nhắn…
                                                        </span>
                                                        <span
                                                            className="st-friends-typing-dots"
                                                            aria-hidden="true"
                                                        >
                                                            <span className="st-friends-typing-dot" />
                                                            <span className="st-friends-typing-dot" />
                                                            <span className="st-friends-typing-dot" />
                                                        </span>
                                                    </div>
                                                </div>
                                            </div>
                                        ) : null}
                                        <div
                                            ref={chatEndRef}
                                            className="st-friends-end"
                                            aria-hidden="true"
                                        />
                                    </div>

                                    {!showsWelcomeState && !messagesLoading && displayMessages.length > 0 && !isNearBottom ? (
                                        <button
                                            type="button"
                                            className="st-friends-jump"
                                            aria-label={
                                                hasUnseenReply
                                                    ? 'Đọc tin nhắn mới'
                                                    : 'Đến tin nhắn mới nhất'
                                            }
                                            onClick={() => scrollToLatest(false)}
                                        >
                                            <ArrowDown size={16} aria-hidden="true" />
                                            {hasUnseenReply ? <span>Tin nhắn mới</span> : null}
                                        </button>
                                    ) : null}
                                    <div
                                        className="sr-only"
                                        role="status"
                                        aria-live="polite"
                                        aria-atomic="true"
                                    >
                                        {liveAnnouncement ? (
                                            <span key={liveAnnouncement.seq}>
                                                {liveAnnouncement.text}
                                            </span>
                                        ) : null}
                                    </div>
                                </div>

                                {!threadUnavailable ? (
                                    <FriendChatComposer
                                        key={activeFriend.friendship_id}
                                        ref={composerHandleRef}
                                        friendshipId={activeFriend.friendship_id}
                                        initialDraft={
                                            draftsByFriendRef.current.get(
                                                activeFriend.friendship_id,
                                            ) ?? ''
                                        }
                                        canSend={canSend}
                                        unfriending={unfriending}
                                        blockedNotice={blockedNotice}
                                        replyTo={replyTargetPreview}
                                        shakeNonce={composerShakeNonce}
                                        onDismissBlockedNotice={handleDismissBlockedNotice}
                                        onCancelReply={handleCancelReply}
                                        onSend={submitText}
                                        onDraftChange={handleDraftChange}
                                        onHasDraftChange={setHasDraft}
                                        onTypingActivity={handleTypingActivity}
                                    />
                                ) : null}
                            </div>
                        </>
                    )}
                </section>
            </div>

            {showsFriendProfile && activeFriend ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey={activeFriend.friendship_id}
                    label="thông tin bạn bè"
                    onDismiss={() => setShowsFriendProfile(false)}
                >
                    <Suspense
                        fallback={
                            <div className="st-suspense-toast" role="status">
                                Đang tải thông tin…
                            </div>
                        }
                    >
                        <FriendProfileSheet
                            friend={activeFriend}
                            isUnfriending={unfriending}
                            isUnavailable={threadUnavailable}
                            onClose={() => setShowsFriendProfile(false)}
                            onRefresh={() => {
                                setShowsFriendProfile(false);
                                void loadMessages(activeFriend.friendship_id, 'foreground', {
                                    skipCache: true,
                                });
                            }}
                            onUnfriend={handleUnfriend}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : null}

            {pendingRecall ? (
                <Sheet
                    title="Thu hồi tin nhắn?"
                    onClose={() => {
                        if (recallingMessageId === null) {
                            setPendingRecall(null);
                            setRecallError(null);
                        }
                    }}
                    preventClose={recallingMessageId !== null}
                    closeLabel="Đóng"
                >
                    <div className="st-friends-recall-confirm">
                        <p className="st-friends-recall-copy">
                            Tin nhắn sẽ bị thu hồi với cả hai người và không thể khôi phục.
                        </p>
                        {recallError ? (
                            <p className="st-hint st-hint--error" role="alert">
                                {recallError}
                            </p>
                        ) : null}
                        <div className="st-friends-recall-actions">
                            <button
                                type="button"
                                className="st-btn"
                                disabled={recallingMessageId !== null}
                                onClick={() => {
                                    setPendingRecall(null);
                                    setRecallError(null);
                                }}
                            >
                                Giữ lại
                            </button>
                            <button
                                type="button"
                                className="st-btn st-btn--danger"
                                disabled={recallingMessageId !== null}
                                onClick={() => void handleConfirmRecall()}
                            >
                                {recallingMessageId !== null ? 'Đang thu hồi…' : 'Thu hồi'}
                            </button>
                        </div>
                    </div>
                </Sheet>
            ) : null}
        </div>
    );
});

const FriendInlineSearchForm = memo(function FriendInlineSearchForm({
    resetKey,
    onSearchCode,
}: {
    resetKey: string;
    onSearchCode: (code: string) => void;
}) {
    const [searchQuery, setSearchQuery] = useState('');
    const [searchError, setSearchError] = useState<string | null>(null);
    const previousResetKeyRef = useRef(resetKey);

    useEffect(() => {
        if (previousResetKeyRef.current !== resetKey) {
            previousResetKeyRef.current = resetKey;
            setSearchQuery('');
            setSearchError(null);
        }
    }, [resetKey]);

    const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        const parsed = parseFriendCodeInput(searchQuery);
        if (!parsed) {
            setSearchError('Mã kết bạn không hợp lệ.');
            return;
        }
        setSearchError(null);
        setSearchQuery('');
        onSearchCode(parsed);
    };

    return (
        <form className="st-friends-inline-search" onSubmit={handleSubmit} noValidate>
            <div className="st-friends-inline-search-row">
                <div className="st-friends-search-input-wrap">
                    <Search size={16} className="st-friends-search-icon" aria-hidden="true" />
                    <input
                        className="st-input st-friends-search-input"
                        placeholder="Nhập mã kết bạn để tìm…"
                        aria-label="Tìm bạn bằng mã kết bạn"
                        value={searchQuery}
                        autoCapitalize="characters"
                        autoComplete="off"
                        spellCheck={false}
                        onChange={(event) => {
                            setSearchQuery(event.target.value);
                            if (searchError) {
                                setSearchError(null);
                            }
                        }}
                    />
                </div>
                <button type="submit" className="st-btn st-btn--primary">
                    Tìm
                </button>
            </div>
            {searchError ? (
                <p className="st-hint st-hint--error" role="alert">
                    {searchError}
                </p>
            ) : null}
        </form>
    );
});

const FriendThreadRelativeTime = memo(function FriendThreadRelativeTime({
    timestamp,
}: {
    timestamp: string;
}) {
    useRelativeTimeTick();
    const timeLabel = formatRelative(timestamp);
    return timeLabel ? <span className="st-friends-thread-time">{timeLabel}</span> : null;
});

const FriendThreadRow = memo(function FriendThreadRow({
    entry,
    isSelected,
    isUnread = false,
    isTyping,
    onSelectThread,
}: {
    entry: FriendEntry;
    isSelected: boolean;
    isUnread?: boolean;
    isTyping: boolean;
    onSelectThread: (threadId: string) => void;
}) {
    const timestamp = entry.last_message_at || entry.updated_at || entry.created_at;
    const handleClick = useCallback(() => {
        onSelectThread(entry.friendship_id);
    }, [entry.friendship_id, onSelectThread]);

    return (
        <li>
            <button
                type="button"
                className={`st-friends-thread-btn${isSelected ? ' is-selected' : ''}${isUnread ? ' is-unread' : ''}`}
                aria-current={isSelected ? 'true' : undefined}
                onClick={handleClick}
            >
                <FriendAvatar name={entry.display_name} size={40} />
                <span className="st-friends-thread-body">
                    <span className="st-friends-thread-top">
                        <span className="st-friends-thread-name">{entry.display_name}</span>
                        {' '}
                        <span className="st-friends-thread-meta">
                            <FriendThreadRelativeTime timestamp={timestamp} />
                            {isUnread ? (
                                <>
                                    {' '}
                                    <span className="st-friends-unread-dot" aria-hidden="true" />
                                    <span className="sr-only">Có tin nhắn chưa đọc</span>
                                </>
                            ) : null}
                        </span>
                    </span>
                    {' '}
                    <span
                        className={`st-friends-thread-preview${
                            isTyping
                                ? ' is-typing'
                                : entry.last_message_recalled
                                  ? ' is-recalled'
                                  : ''
                        }`}
                    >
                        {isTyping
                            ? 'Đang soạn tin…'
                            : entry.last_message_recalled
                              ? RECALLED_MESSAGE_TEXT
                              : entry.last_message_body?.trim() || 'Chưa có tin nhắn'}
                    </span>
                </span>
            </button>
        </li>
    );
});

const FriendThreadList = memo(function FriendThreadList({
    headerContent,
    companionDisplayName,
    isAICompanionSelected,
    acceptedFriends,
    selectedFriendId,
    unreadFriendIds,
    typingByFriend,
    friendsLoading,
    hasAnyFriends,
    loadFailed,
    canScanQR,
    onSelectThread,
}: {
    headerContent?: ReactNode;
    companionDisplayName: string;
    isAICompanionSelected: boolean;
    acceptedFriends: FriendEntry[];
    selectedFriendId: string | null;
    unreadFriendIds?: ReadonlySet<string>;
    typingByFriend: Record<string, number>;
    friendsLoading: boolean;
    hasAnyFriends: boolean;
    loadFailed: boolean;
    canScanQR: boolean;
    onSelectThread: (threadId: string) => void;
}) {
    const handleSelectCompanion = useCallback(() => {
        onSelectThread(AI_COMPANION_THREAD_ID);
    }, [onSelectThread]);

    return (
        <section className="st-friends-list-pane" aria-label="Danh sách trò chuyện">
            {headerContent}
            <div className="st-friends-rail-scroll" data-scroll-contain>
                <ul className="st-friends-threads">
                    <li>
                        <button
                            type="button"
                            className={`st-friends-thread-btn st-friends-thread-btn--ai${
                                isAICompanionSelected ? ' is-selected' : ''
                            }`}
                            aria-current={isAICompanionSelected ? 'true' : undefined}
                            onClick={handleSelectCompanion}
                        >
                            <CompanionAvatar size={40} showsOnlineDot />
                            <span className="st-friends-thread-body">
                                <span className="st-friends-thread-top">
                                    <span className="st-friends-thread-name">
                                        {companionDisplayName}
                                    </span>
                                    {' '}
                                    <span className="st-friends-ai-tag">AI</span>
                                </span>
                                {' '}
                                <span className="st-friends-thread-preview">
                                    Đồng hành · Tự xóa khi hết phiên
                                </span>
                            </span>
                        </button>
                    </li>
                    {acceptedFriends.map((entry) => (
                        <FriendThreadRow
                            key={entry.friendship_id}
                            entry={entry}
                            isSelected={entry.friendship_id === selectedFriendId}
                            isUnread={Boolean(unreadFriendIds?.has(entry.friendship_id))}
                            isTyping={Boolean(typingByFriend[entry.friendship_id])}
                            onSelectThread={onSelectThread}
                        />
                    ))}
                </ul>

                {friendsLoading && !hasAnyFriends ? (
                    <div className="st-friends-list-status">
                        <Spinner label="Đang tải danh sách bạn bè…" />
                    </div>
                ) : !loadFailed && acceptedFriends.length === 0 ? (
                    <div className="st-empty st-friends-empty st-friends-empty--below-ai">
                        <ShieldPose pose="wave" size={84} />
                        <strong>Chưa có bạn bè</strong>
                        <span>
                            {canScanQR
                                ? 'Tìm bằng mã kết bạn hoặc quét mã QR để bắt đầu trò chuyện.'
                                : 'Nhập mã kết bạn hoặc hiện mã QR của bạn để bạn bè quét từ điện thoại.'}
                        </span>
                    </div>
                ) : null}
            </div>
        </section>
    );
});

const FriendMessageRow = memo(function FriendMessageRow({
    message,
    timestamp,
    isEntering,
    isFirstInRun,
    isLastInRun,
    hasReactions,
    previousHasReactions,
    failedSendAttempt,
    editFailedDisabled,
    messagePopover,
    interactionsDisabled,
    onOpenMessagePopover,
    onCloseMessagePopover,
    onToggleReaction,
    onRequestRecall,
    onReply,
    onDiscardFailed,
    onEditFailed,
    onRetryFailed,
}: {
    message: DisplayFriendMessage;
    timestamp: string | null;
    isEntering: boolean;
    isFirstInRun: boolean;
    isLastInRun: boolean;
    hasReactions: boolean;
    previousHasReactions: boolean;
    failedSendAttempt: FailedSendAttempt | null;
    editFailedDisabled: boolean;
    messagePopover: MessagePopover | null;
    interactionsDisabled: boolean;
    onOpenMessagePopover: OpenMessagePopover;
    onCloseMessagePopover: () => void;
    onToggleReaction: (messageId: string, emoji: string) => void;
    onRequestRecall: (messageId: string) => void;
    onReply: (messageId: string) => void;
    onDiscardFailed: (attempt: FailedSendAttempt) => void;
    onEditFailed: (attempt: FailedSendAttempt) => void;
    onRetryFailed: (attempt: FailedSendAttempt) => void;
}) {
    const visiblePopover = interactionsDisabled || message.isRecalled ? null : messagePopover;
    return (
        <div
            className={`st-friends-message${isFirstInRun ? '' : ' is-grouped'}${
                hasReactions ? ' has-reactions' : ''
            }${!isFirstInRun && previousHasReactions ? ' is-after-reactions' : ''}${
                visiblePopover ? ' is-picker-open' : ''
            }`}
        >
            {timestamp ? <time className="st-friends-chat-time" dateTime={message.createdAt}>{timestamp}</time> : null}
            <FriendBubble
                messageId={message.id}
                body={message.body}
                replyTo={message.replyTo}
                sender={message.senderName}
                createdAt={message.createdAt}
                isOutgoing={message.isMine}
                isFirstInRun={isFirstInRun}
                isLastInRun={isLastInRun}
                isPending={message.isPending}
                isFailed={message.isFailed}
                isRecalled={message.isRecalled}
                canRecall={message.canRecall}
                isEntering={isEntering}
                reactions={message.reactions}
                messagePopover={visiblePopover}
                interactionsDisabled={interactionsDisabled}
                onOpenMessagePopover={onOpenMessagePopover}
                onCloseMessagePopover={onCloseMessagePopover}
                onToggleReaction={onToggleReaction}
                onRequestRecall={onRequestRecall}
                onReply={onReply}
            />
            {failedSendAttempt ? (
                <div className="st-friends-failed" role="alert">
                    <p className="st-friends-failed-error">
                        <CircleAlert size={15} aria-hidden="true" />
                        {failedSendAttempt.error}
                    </p>
                    <div className="st-friends-failed-actions">
                        <button
                            type="button"
                            className="st-btn st-btn--ghost"
                            onClick={() => onDiscardFailed(failedSendAttempt)}
                        >
                            Bỏ
                        </button>
                        <button
                            type="button"
                            className="st-btn st-btn--ghost"
                            disabled={editFailedDisabled}
                            title={editFailedDisabled ? 'Xóa nội dung đang soạn để sửa tin nhắn này' : undefined}
                            onClick={() => onEditFailed(failedSendAttempt)}
                        >
                            Sửa
                        </button>
                        <button
                            type="button"
                            className="st-btn st-btn--tinted"
                            onClick={() => onRetryFailed(failedSendAttempt)}
                        >
                            {failedSendAttempt.replyUnavailable ? 'Gửi không kèm trả lời' : 'Gửi lại'}
                        </button>
                    </div>
                </div>
            ) : null}
        </div>
    );
});

const FriendMessageLog = memo(function FriendMessageLog({
    friendDisplayName,
    displayMessages,
    enteringKeys,
    failedSendAttempt,
    editFailedDisabled,
    messagePopover,
    interactionsDisabled,
    onOpenMessagePopover,
    onCloseMessagePopover,
    onToggleReaction,
    onRequestRecall,
    onReply,
    onDiscardFailed,
    onEditFailed,
    onRetryFailed,
}: {
    friendDisplayName: string;
    displayMessages: DisplayFriendMessage[];
    enteringKeys: ReadonlySet<string>;
    failedSendAttempt: FailedSendAttempt | null;
    editFailedDisabled: boolean;
    messagePopover: MessagePopover | null;
    interactionsDisabled: boolean;
    onOpenMessagePopover: OpenMessagePopover;
    onCloseMessagePopover: () => void;
    onToggleReaction: (messageId: string, emoji: string) => void;
    onRequestRecall: (messageId: string) => void;
    onReply: (messageId: string) => void;
    onDiscardFailed: (attempt: FailedSendAttempt) => void;
    onEditFailed: (attempt: FailedSendAttempt) => void;
    onRetryFailed: (attempt: FailedSendAttempt) => void;
}) {
    const [today, setToday] = useState(() => new Date());
    const todayDayKeyRef = useRef(localCalendarDayKey(today));
    useEffect(() => {
        let timeout: number | undefined;
        const scheduleNextMidnight = (reference: Date) => {
            if (timeout !== undefined) {
                window.clearTimeout(timeout);
            }
            const nextDay = new Date(
                reference.getFullYear(),
                reference.getMonth(),
                reference.getDate() + 1,
            );
            timeout = window.setTimeout(checkDayChange, Math.max(1000, nextDay.getTime() - reference.getTime()));
        };
        const checkDayChange = () => {
            const now = new Date();
            const nextDayKey = localCalendarDayKey(now);
            if (nextDayKey !== todayDayKeyRef.current) {
                todayDayKeyRef.current = nextDayKey;
                setToday(now);
            }
            scheduleNextMidnight(now);
        };
        const handleVisibilityChange = () => {
            if (document.visibilityState === 'visible') {
                checkDayChange();
            }
        };
        scheduleNextMidnight(new Date());
        document.addEventListener('visibilitychange', handleVisibilityChange);
        return () => {
            if (timeout !== undefined) {
                window.clearTimeout(timeout);
            }
            document.removeEventListener('visibilitychange', handleVisibilityChange);
        };
    }, []);
    const dates = useMemo(() => displayMessages.map((message) => getCachedMessageDate(message.createdAt)), [displayMessages]);
    const segmentStarts = useMemo(() => dates.map((date, index) => startsChatSegment(date, dates[index - 1])), [dates]);
    const segmentTimestamps = useMemo(
        () => segmentStarts.map((starts, index) => (starts ? chatTimestamp(dates[index], today) : null)),
        [dates, segmentStarts, today],
    );

    return (
        <div
            className="st-friends-log"
            role="log"
            aria-live="off"
            aria-label={`Trò chuyện với ${friendDisplayName}`}
        >
            {displayMessages.map((message, index) => {
                const previous = index > 0 ? displayMessages[index - 1] : null;
                const next =
                    index + 1 < displayMessages.length ? displayMessages[index + 1] : null;
                const isFirstInRun = segmentStarts[index] || previous === null || previous.isMine !== message.isMine;
                const isLastInRun = segmentStarts[index + 1] || next === null || next.isMine !== message.isMine;
                const hasReactions = Boolean(message.reactions && message.reactions.length > 0);
                const previousHasReactions = Boolean(
                    previous?.reactions && previous.reactions.length > 0,
                );
                const isCurrentMessageFailed = failedSendAttempt?.message.id === message.id;
                const isEntering =
                    enteringKeys.has(message.clientKey) || enteringKeys.has(message.id);
                return (
                    <FriendMessageRow
                        key={message.clientKey}
                        message={message}
                        timestamp={segmentTimestamps[index]}
                        isEntering={isEntering}
                        isFirstInRun={isFirstInRun}
                        isLastInRun={isLastInRun}
                        hasReactions={hasReactions}
                        previousHasReactions={previousHasReactions}
                        failedSendAttempt={isCurrentMessageFailed ? failedSendAttempt : null}
                        editFailedDisabled={isCurrentMessageFailed ? editFailedDisabled : false}
                        messagePopover={messagePopover?.messageId === message.id ? messagePopover : null}
                        interactionsDisabled={interactionsDisabled}
                        onOpenMessagePopover={onOpenMessagePopover}
                        onCloseMessagePopover={onCloseMessagePopover}
                        onToggleReaction={onToggleReaction}
                        onRequestRecall={onRequestRecall}
                        onReply={onReply}
                        onDiscardFailed={onDiscardFailed}
                        onEditFailed={onEditFailed}
                        onRetryFailed={onRetryFailed}
                    />
                );
            })}
        </div>
    );
});

function FriendReplyQuote({ reply, composing = false }: { reply: FriendMessageReply; composing?: boolean }) {
    const label = reply.sender_name || 'Bạn bè';
    return (
        <span className="st-friends-reply-quote">
            <strong>{composing ? `Đang trả lời ${label === 'Bạn' ? 'chính mình' : label}` : label}</strong>
            <span>{reply.recalled ? RECALLED_MESSAGE_TEXT : reply.body}</span>
        </span>
    );
}

const FriendChatComposer = memo(
    forwardRef<
        FriendChatComposerHandle,
        {
            friendshipId: string;
            initialDraft: string;
            canSend: boolean;
            unfriending: boolean;
            blockedNotice: string | null;
            replyTo?: FriendMessageReply;
            shakeNonce: number;
            onDismissBlockedNotice: () => void;
            onCancelReply: () => void;
            onSend: (text: string) => boolean;
            onDraftChange: (friendshipId: string, value: string) => void;
            onHasDraftChange: (hasDraft: boolean) => void;
            onTypingActivity: (friendshipId: string, isTyping: boolean) => void;
        }
    >(function FriendChatComposer(
        {
            friendshipId,
            initialDraft,
            canSend,
            unfriending,
            blockedNotice,
            replyTo,
            shakeNonce,
            onDismissBlockedNotice,
            onCancelReply,
            onSend,
            onDraftChange,
            onHasDraftChange,
            onTypingActivity,
        },
        ref,
    ) {
        const [draftMessage, setDraftMessage] = useState(initialDraft);
        const [isLaunching, setIsLaunching] = useState(false);
        const [isShaking, setIsShaking] = useState(false);
        const composerRef = useRef<HTMLTextAreaElement | null>(null);
        const prevHasDraftRef = useRef(initialDraft.trim() !== '');
        const isTypingActiveRef = useRef(false);
        const lastTypingSentAtRef = useRef(0);
        const idleStopTimerRef = useRef<number | null>(null);
        const sendLaunchTimerRef = useRef<number | null>(null);
        const shakeTimerRef = useRef<number | null>(null);
        const lastHandledShakeNonceRef = useRef(shakeNonce);

        const clearIdleStopTimer = useCallback(() => {
            if (idleStopTimerRef.current !== null) {
                window.clearTimeout(idleStopTimerRef.current);
                idleStopTimerRef.current = null;
            }
        }, []);

        const stopTypingNow = useCallback(() => {
            clearIdleStopTimer();
            if (isTypingActiveRef.current) {
                isTypingActiveRef.current = false;
                lastTypingSentAtRef.current = 0;
                onTypingActivity(friendshipId, false);
            }
        }, [clearIdleStopTimer, friendshipId, onTypingActivity]);

        const notifyTypingChange = useCallback(
            (value: string) => {
                if (value.trim() === '') {
                    stopTypingNow();
                    return;
                }
                const now = Date.now();
                if (
                    !isTypingActiveRef.current ||
                    now - lastTypingSentAtRef.current >= TYPING_THROTTLE_MS
                ) {
                    isTypingActiveRef.current = true;
                    lastTypingSentAtRef.current = now;
                    onTypingActivity(friendshipId, true);
                }
                clearIdleStopTimer();
                idleStopTimerRef.current = window.setTimeout(() => {
                    idleStopTimerRef.current = null;
                    if (isTypingActiveRef.current) {
                        isTypingActiveRef.current = false;
                        lastTypingSentAtRef.current = 0;
                        onTypingActivity(friendshipId, false);
                    }
                }, TYPING_IDLE_STOP_MS);
            },
            [clearIdleStopTimer, friendshipId, onTypingActivity, stopTypingNow],
        );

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

        useEffect(() => {
            return () => {
                clearIdleStopTimer();
                if (sendLaunchTimerRef.current !== null) {
                    window.clearTimeout(sendLaunchTimerRef.current);
                }
                if (shakeTimerRef.current !== null) {
                    window.clearTimeout(shakeTimerRef.current);
                }
                if (isTypingActiveRef.current) {
                    isTypingActiveRef.current = false;
                    onTypingActivity(friendshipId, false);
                }
            };
        }, [clearIdleStopTimer, friendshipId, onTypingActivity]);

        useEffect(() => {
            if (shakeNonce <= lastHandledShakeNonceRef.current) {
                return;
            }
            lastHandledShakeNonceRef.current = shakeNonce;
            setIsShaking(false);
            const frameId = window.requestAnimationFrame(() => {
                setIsShaking(true);
                if (shakeTimerRef.current !== null) {
                    window.clearTimeout(shakeTimerRef.current);
                }
                shakeTimerRef.current = window.setTimeout(() => {
                    shakeTimerRef.current = null;
                    setIsShaking(false);
                }, 380);
            });
            return () => {
                window.cancelAnimationFrame(frameId);
            };
        }, [shakeNonce]);

        useEffect(() => {
            syncTextareaHeight(composerRef.current, 160);
        }, [draftMessage]);

        useImperativeHandle(
            ref,
            () => ({
                focus() {
                    composerRef.current?.focus();
                },
                reset() {
                    stopTypingNow();
                    setDraftMessage('');
                    onDraftChange(friendshipId, '');
                    syncHasDraft('');
                },
                loadDraft(text: string) {
                    setDraftMessage(text);
                    onDraftChange(friendshipId, text);
                    syncHasDraft(text);
                    composerRef.current?.focus();
                },
            }),
            [friendshipId, onDraftChange, stopTypingNow, syncHasDraft],
        );

        const draftText = draftMessage.trim();
        const hasVisibleDraftText = draftText.length > 0 && HAS_VISIBLE_CHAR_RE.test(draftText);
        const draftScalarCount =
            draftMessage.length > 1600 ? Array.from(draftMessage).length : draftMessage.length;

        const handleSendDraft = () => {
            if (!canSend || !hasVisibleDraftText) {
                return;
            }
            if (!onSend(draftText)) {
                return;
            }
            stopTypingNow();
            setIsLaunching(true);
            if (sendLaunchTimerRef.current !== null) {
                window.clearTimeout(sendLaunchTimerRef.current);
            }
            sendLaunchTimerRef.current = window.setTimeout(() => {
                sendLaunchTimerRef.current = null;
                setIsLaunching(false);
            }, 280);
            setDraftMessage('');
            onDraftChange(friendshipId, '');
            syncHasDraft('');
        };

        const handleComposerKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
            if (
                event.key === 'Enter' &&
                !event.shiftKey &&
                !event.repeat &&
                !isImeComposing(event) &&
                !isCoarsePointerDevice()
            ) {
                event.preventDefault();
                handleSendDraft();
            }
        };

        return (
            <form
                className="st-friends-composer"
                onSubmit={(event) => {
                    event.preventDefault();
                    handleSendDraft();
                }}
            >
                <div className="st-friends-composer-inner">
                    {blockedNotice ? (
                        <div className="st-friends-blocked-notice" role="alert">
                            <ShieldAlert
                                size={16}
                                className="st-friends-blocked-icon"
                                aria-hidden="true"
                            />
                            <p className="st-friends-blocked-text">{blockedNotice}</p>
                            <button
                                type="button"
                                className="st-friends-blocked-dismiss"
                                aria-label="Đóng thông báo"
                                onClick={onDismissBlockedNotice}
                            >
                                <X size={14} aria-hidden="true" />
                            </button>
                        </div>
                    ) : null}
                    {replyTo ? (
                        <div className="st-friends-reply-draft" role="status">
                            <FriendReplyQuote reply={replyTo} composing />
                            <button
                                type="button"
                                className="st-friends-react-trigger"
                                aria-label="Bỏ trả lời"
                                onClick={onCancelReply}
                            >
                                <X size={16} aria-hidden="true" />
                            </button>
                        </div>
                    ) : null}
                    <div
                        className={`st-friends-composer-pill${isShaking ? ' is-shaking' : ''}${
                            blockedNotice ? ' has-error' : ''
                        }`}
                    >
                        <textarea
                            ref={composerRef}
                            className="st-friends-composer-input"
                            rows={1}
                            aria-label="Nhắn tin cho bạn bè"
                            placeholder="Nhập tin nhắn…"
                            value={draftMessage}
                            disabled={unfriending}
                            onChange={(event) => {
                                const nextValue = capUnicodeScalars(
                                    event.target.value,
                                    FRIEND_MESSAGE_MAX_CHARS,
                                );
                                setDraftMessage(nextValue);
                                onDraftChange(friendshipId, nextValue);
                                syncHasDraft(nextValue);
                                notifyTypingChange(nextValue);
                            }}
                            onBlur={stopTypingNow}
                            onKeyDown={handleComposerKeyDown}
                        />
                        <button
                            type="submit"
                            className={`st-friends-send${isLaunching ? ' is-launching' : ''}`}
                            disabled={!canSend || !hasVisibleDraftText}
                            aria-label="Gửi tin nhắn"
                        >
                            <ArrowUp size={18} strokeWidth={2.5} aria-hidden="true" />
                        </button>
                    </div>
                    {draftScalarCount > 1600 ? (
                        <p className="st-hint st-friends-char-count st-mono">
                            {draftScalarCount}/{FRIEND_MESSAGE_MAX_CHARS}
                        </p>
                    ) : null}
                </div>
            </form>
        );
    }),
);

const FriendAvatar = memo(function FriendAvatar({
    name,
    size,
    className,
}: {
    name: string;
    size: number;
    className?: string;
}) {
    const fontSize = Math.max(12, Math.round(size * 0.41));
    return (
        <span
            className={className ? `st-friends-avatar ${className}` : 'st-friends-avatar'}
            style={{ width: size, height: size, fontSize }}
            aria-hidden="true"
        >
            {avatarInitial(name)}
        </span>
    );
});

const FriendBubble = memo(function FriendBubble({
    messageId,
    body,
    replyTo,
    sender,
    createdAt,
    isOutgoing,
    isFirstInRun,
    isLastInRun,
    isPending,
    isFailed,
    isRecalled,
    canRecall,
    isEntering,
    reactions,
    messagePopover,
    interactionsDisabled,
    onOpenMessagePopover,
    onCloseMessagePopover,
    onToggleReaction,
    onRequestRecall,
    onReply,
}: {
    messageId: string;
    body: string;
    replyTo?: FriendMessageReply;
    sender: string;
    createdAt: string;
    isOutgoing: boolean;
    isFirstInRun: boolean;
    isLastInRun: boolean;
    isPending: boolean;
    isFailed: boolean;
    isRecalled: boolean;
    canRecall: boolean;
    isEntering: boolean;
    reactions?: FriendMessageReaction[];
    messagePopover: MessagePopover | null;
    interactionsDisabled: boolean;
    onOpenMessagePopover: OpenMessagePopover;
    onCloseMessagePopover: () => void;
    onToggleReaction: (messageId: string, emoji: string) => void;
    onRequestRecall: (messageId: string) => void;
    onReply: (messageId: string) => void;
}) {
    const bubbleWrapRef = useRef<HTMLDivElement | null>(null);
    const popoverRef = useRef<HTMLDivElement | null>(null);
    const reactionTriggerRef = useRef<HTMLButtonElement | null>(null);
    const optionsTriggerRef = useRef<HTMLButtonElement | null>(null);
    const canReact = !isPending && !isFailed && !isRecalled && !interactionsDisabled;
    const isPickerOpen = canReact && messagePopover?.kind === 'reactions';
    const isActionsOpen = canReact && messagePopover?.kind === 'actions';
    const visibleReactions = !isRecalled && reactions && reactions.length > 0 ? reactions : null;
    const myReactionEmoji = visibleReactions?.find((item) => item.reacted_by_me)?.emoji;

    useEffect(() => {
        if (isActionsOpen || isPickerOpen) {
            popoverRef.current?.querySelector('button')?.focus({ preventScroll: true });
        }
    }, [isActionsOpen, isPickerOpen]);

    const actions = canReact ? (
        <div className="st-friends-bubble-actions">
            <button
                ref={reactionTriggerRef}
                type="button"
                className="st-friends-react-trigger"
                aria-label="Thả biểu cảm"
                aria-expanded={isPickerOpen}
                onClick={(event) =>
                    onOpenMessagePopover(
                        messageId,
                        'reactions',
                        bubbleWrapRef.current?.getBoundingClientRect() ?? null,
                        event.currentTarget.getBoundingClientRect(),
                    )
                }
            >
                <SmilePlus size={16} aria-hidden="true" />
            </button>
            <button
                ref={optionsTriggerRef}
                type="button"
                className="st-friends-react-trigger"
                aria-label="Tùy chọn tin nhắn"
                aria-expanded={isActionsOpen}
                title="Tùy chọn tin nhắn"
                onClick={(event) =>
                    onOpenMessagePopover(
                        messageId,
                        'actions',
                        bubbleWrapRef.current?.getBoundingClientRect() ?? null,
                        event.currentTarget.getBoundingClientRect(),
                    )
                }
            >
                <EllipsisVertical size={16} aria-hidden="true" />
            </button>
        </div>
    ) : null;

    const rowClasses = [
        'st-friends-bubble-row',
        isOutgoing ? 'is-outgoing' : 'is-incoming',
        isFirstInRun ? 'is-first' : '',
        isLastInRun ? 'is-last' : '',
        isPending ? 'is-pending' : '',
        isRecalled ? 'is-recalled' : '',
        isEntering ? 'is-entering' : '',
        visibleReactions ? 'has-reactions' : '',
        isPickerOpen || isActionsOpen ? 'is-picker-open' : '',
    ]
        .filter(Boolean)
        .join(' ');

    return (
        <div className={rowClasses}>
            {isOutgoing ? null : (
                <FriendAvatar
                    name={sender}
                    size={28}
                    className={isLastInRun ? undefined : 'is-hidden'}
                />
            )}
            <div className="st-friends-bubble-stack">
                {isFirstInRun && !isOutgoing ? (
                    <span className="st-friends-bubble-meta">
                        <span className="st-friends-bubble-sender">{sender}</span>
                    </span>
                ) : null}
                <div
                    ref={bubbleWrapRef}
                    className="st-friends-bubble-wrap"
                    data-message-popover={canReact ? messageId : undefined}
                    onKeyDown={(event) => {
                        if (!(isPickerOpen || isActionsOpen)) {
                            return;
                        }
                        if (event.key === 'Escape') {
                            event.stopPropagation();
                            const trigger = isActionsOpen ? optionsTriggerRef : reactionTriggerRef;
                            trigger.current?.focus({ preventScroll: true });
                            onCloseMessagePopover();
                            return;
                        }
                        const popover = popoverRef.current;
                        if (!popover) {
                            return;
                        }
                        const buttons = Array.from(
                            popover.querySelectorAll<HTMLButtonElement>('button:not(:disabled)'),
                        );
                        if (buttons.length === 0) {
                            return;
                        }
                        const currentIndex = buttons.indexOf(
                            document.activeElement as HTMLButtonElement,
                        );
                        let nextIndex = -1;
                        if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
                            nextIndex = currentIndex === -1 ? 0 : (currentIndex + 1) % buttons.length;
                        } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
                            nextIndex = currentIndex <= 0 ? buttons.length - 1 : currentIndex - 1;
                        } else if (event.key === 'Home') {
                            nextIndex = 0;
                        } else if (event.key === 'End') {
                            nextIndex = buttons.length - 1;
                        }
                        if (nextIndex !== -1) {
                            event.preventDefault();
                            event.stopPropagation();
                            buttons[nextIndex].focus({ preventScroll: true });
                        }
                    }}
                    onBlur={(event) => {
                        if ((isActionsOpen || isPickerOpen) && event.relatedTarget && !event.currentTarget.contains(event.relatedTarget)) {
                            onCloseMessagePopover();
                        }
                    }}
                >
                    {isPickerOpen && canReact ? (
                        <div
                            ref={popoverRef}
                            className={`st-friends-reaction-picker is-${messagePopover.placement}`}
                            style={
                                messagePopover.offsetTopPx !== undefined
                                    ? { top: messagePopover.offsetTopPx, bottom: 'auto' }
                                    : undefined
                            }
                            role="toolbar"
                            aria-label="Chọn biểu cảm"
                        >
                            {FRIEND_REACTION_EMOJIS.map((emoji) => {
                                const isSelected = myReactionEmoji === emoji;
                                const label = FRIEND_REACTION_LABELS[emoji] ?? emoji;
                                return (
                                    <button
                                        key={emoji}
                                        type="button"
                                        className={`st-friends-reaction-option${
                                            isSelected ? ' is-selected' : ''
                                        }`}
                                        aria-label={`Thả biểu cảm ${label}`}
                                        aria-pressed={isSelected}
                                        title={label}
                                        onClick={() => {
                                            reactionTriggerRef.current?.focus({ preventScroll: true });
                                            onCloseMessagePopover();
                                            onToggleReaction(messageId, emoji);
                                        }}
                                    >
                                        <span aria-hidden="true">{emoji}</span>
                                    </button>
                                );
                            })}
                        </div>
                    ) : null}
                    {isActionsOpen ? (
                        <div
                            ref={popoverRef}
                            className={`st-friends-reaction-picker st-friends-message-menu is-${messagePopover.placement}`}
                            style={
                                messagePopover.offsetTopPx !== undefined
                                    ? { top: messagePopover.offsetTopPx, bottom: 'auto' }
                                    : undefined
                            }
                            role="group"
                            aria-label="Tùy chọn tin nhắn"
                        >
                            <button type="button" onClick={() => {
                                onCloseMessagePopover();
                                onReply(messageId);
                            }}>
                                <Reply size={16} aria-hidden="true" />
                                Trả lời tin nhắn
                            </button>
                            {isOutgoing && canRecall ? (
                                <button type="button" className="st-friends-recall-trigger" onClick={() => {
                                    optionsTriggerRef.current?.focus({ preventScroll: true });
                                    onRequestRecall(messageId);
                                }}>
                                    <Undo2 size={16} aria-hidden="true" />
                                    Thu hồi tin nhắn
                                </button>
                            ) : null}
                        </div>
                    ) : null}
                    {isOutgoing ? actions : null}
                    <p
                        className={`st-friends-bubble${isRecalled ? ' is-recalled' : ''}`}
                        onDoubleClick={
                            canReact ? () => onToggleReaction(messageId, '❤️') : undefined
                        }
                    >
                        <span className="sr-only">{sender}: </span>
                        <time className="sr-only" dateTime={createdAt}>{formatTime(createdAt)}</time>
                        {replyTo && !isRecalled ? <FriendReplyQuote reply={replyTo} /> : null}
                        {isRecalled ? RECALLED_MESSAGE_TEXT : body}
                    </p>
                    {!isOutgoing ? actions : null}
                </div>
                {isPending && isOutgoing ? (
                    <span className="st-friends-pending-status" aria-live="polite">
                        Đang gửi…
                    </span>
                ) : null}
                {visibleReactions ? (
                    <div
                        className="st-friends-reactions"
                        role="group"
                        aria-label="Biểu cảm tin nhắn"
                    >
                        {visibleReactions.map((reaction) => {
                            const label =
                                FRIEND_REACTION_LABELS[reaction.emoji] ?? reaction.emoji;
                            return (
                                <button
                                    key={reaction.emoji}
                                    type="button"
                                    className={`st-friends-reaction-pill${
                                        reaction.reacted_by_me ? ' is-mine' : ''
                                    }`}
                                    disabled={interactionsDisabled}
                                    aria-pressed={reaction.reacted_by_me}
                                    aria-label={`${label}${
                                        reaction.count > 1 ? `, ${reaction.count}` : ''
                                    }${reaction.reacted_by_me ? ', bạn đã chọn' : ''}`}
                                    onClick={() => onToggleReaction(messageId, reaction.emoji)}
                                >
                                    <span className="st-friends-reaction-emoji" aria-hidden="true">
                                        {reaction.emoji}
                                    </span>
                                    {reaction.count > 1 ? (
                                        <span className="st-friends-reaction-count">
                                            {reaction.count}
                                        </span>
                                    ) : null}
                                </button>
                            );
                        })}
                    </div>
                ) : null}
            </div>
        </div>
    );
});
