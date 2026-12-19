import { ShieldPose } from '../../../shared/components/ShieldPose';
import {
    Suspense,
    lazy,
    memo,
    useCallback,
    useDeferredValue,
    useEffect,
    useMemo,
    useRef,
    useState,
    type KeyboardEvent,
} from 'react';
import { AlertCircle, ArrowRight, RefreshCw, RotateCcw, Search, X } from 'lucide-react';
import { ApiClient, ApiError, apiClient } from '../../../shared/api/client';
import { normalizeSearchVI } from '../../../shared/ux';
import {
    CASE_LANE_ORDER,
    CASE_STATUS_LABELS,
    areCaseItemsEqual,
    formatDateTimeVI,
    formatSLARemainingFromMs,
    getCaseCategoryLabel,
    resolveSchoolName,
    sortCasesByPriority,
    type CaseDetail,
    type CaseItem,
    type CaseLane,
    type CaseMessage,
    type CaseSSEEvent,
    type CaseStatus,
    type SLAState,
    type School,
    type UserProfile,
} from '../../../shared/types/api';
import { type QueueSummary } from './caseWorkbenchShared';
import { CaseSlaBadge, SlaClockStore } from './slaClock';
import { formatCooldownErrorMessage, useRetryCooldown } from '../useRetryCooldown';
import { LaneBadge } from '../../../shared/components/LaneBadge';
import { Skeleton } from '../../../shared/components/ui/Skeleton';
import { SectionErrorBoundary } from '../../errors/AppErrorBoundary';
import './CaseWorkbenchView.css';

const loadCaseDetailPanel = () =>
    import('./CaseDetailPanel').then((module) => ({ default: module.CaseDetailPanel }));

const LazyCaseDetailPanel = lazy(loadCaseDetailPanel);

let caseDetailPrefetched = false;

function prefetchCaseDetailPanel(): void {
    if (caseDetailPrefetched) {
        return;
    }
    caseDetailPrefetched = true;
    void loadCaseDetailPanel().catch(() => {
        caseDetailPrefetched = false;
    });
}

const STATUS_FILTER_ORDER: readonly CaseStatus[] = [
    'new',
    'accepted',
    'in_progress',
    'pending_verification',
    'closed',
];
type StatusFilterValue = CaseStatus | '' | '__open__';
type QueueSortMode = 'priority' | 'updated_desc' | 'created_desc';
const EMPTY_UNREAD_SET: ReadonlySet<string> = new Set();
const EMPTY_DELETED_CASE_EVENTS: ReadonlyArray<{ caseId: string; sequence: number }> = [];
const NO_CASE_OVERRIDES: Record<string, CaseItem> = {};
const EMPTY_RESTORATIVE_STEPS: Record<string, boolean> = {};
const SLA_NEAR_DEADLINE_WINDOW_MS = 40 * 60_000;
const CASE_PAGE_SIZE = 200;
const SCHOOL_CASE_CAP = 500;
const MAX_VISIBLE_RAIL_TAGS = 2;
const RECENT_SENT_MESSAGE_LIMIT = 20;
const SLA_DAY_WINDOW_MS = 24 * 60 * 60_000;
const SLA_TICK_FAST_MS = 30_000;
const SLA_TICK_MINUTE_MS = 60_000;
const SLA_TICK_SLOW_MS = 300_000;
const SLA_CLOCK_REFRESH_THRESHOLD_MS = 15_000;
const RAIL_TIME_CACHE_LIMIT = 512;
const railShortTimeFormatter = new Intl.DateTimeFormat('vi-VN', {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
});
const railShortTimeCache = new Map<string, string>();

function formatRailCreatedAt(isoString: string | undefined): string {
    if (!isoString || isoString.trim() === '') {
        return '—';
    }
    const cached = railShortTimeCache.get(isoString);
    if (cached !== undefined) {
        return cached;
    }
    const parsed = Date.parse(isoString);
    if (Number.isNaN(parsed)) {
        return isoString;
    }
    if (railShortTimeCache.size >= RAIL_TIME_CACHE_LIMIT) {
        const oldestKey = railShortTimeCache.keys().next().value;
        if (oldestKey !== undefined) {
            railShortTimeCache.delete(oldestKey);
        }
    }
    const formatted = railShortTimeFormatter.format(parsed);
    railShortTimeCache.set(isoString, formatted);
    return formatted;
}

function computeSlaTickDelayMs(dueTimes: readonly number[], currentNow: number): number {
    if (dueTimes.length === 0) {
        return 0;
    }
    let delayMs = SLA_TICK_SLOW_MS;
    for (const dueMs of dueTimes) {
        const absDiff = Math.abs(dueMs - currentNow);
        if (absDiff <= SLA_NEAR_DEADLINE_WINDOW_MS) {
            return SLA_TICK_FAST_MS;
        }
        if (absDiff < SLA_DAY_WINDOW_MS && delayMs > SLA_TICK_MINUTE_MS) {
            delayMs = SLA_TICK_MINUTE_MS;
        }
    }
    return delayMs;
}

function hasCasePriorityRankChanged(previous: CaseItem | undefined, next: CaseItem): boolean {
    if (!previous) {
        return false;
    }
    return (
        (previous.status === 'closed') !== (next.status === 'closed') ||
        previous.lane !== next.lane ||
        (previous.sla_due_at ?? '') !== (next.sla_due_at ?? '')
    );
}

function isFreshServerCasesList(prev: readonly CaseItem[], next: readonly CaseItem[]): boolean {
    if (prev.length === 0 || next.length === 0) {
        return true;
    }
    const prevSet = new Set<CaseItem>(prev);
    for (const item of next) {
        if (prevSet.has(item)) {
            return false;
        }
    }
    return true;
}

function isClonedLocalUpdateEcho(
    prev: readonly CaseItem[],
    next: readonly CaseItem[],
    pendingUpdates: ReadonlyMap<string, CaseItem>,
): boolean {
    if (pendingUpdates.size === 0 || prev.length === 0) {
        return false;
    }
    const prevById = new Map<string, CaseItem>();
    for (const item of prev) {
        prevById.set(item.id, item);
    }
    let matchedPending = false;
    for (const item of next) {
        const pending = pendingUpdates.get(item.id);
        if (pending && areCaseItemsEqual(pending, item)) {
            matchedPending = true;
            continue;
        }
        const prevItem = prevById.get(item.id);
        if (!prevItem || !areCaseItemsEqual(prevItem, item)) {
            return false;
        }
    }
    return matchedPending && next.length >= prev.length;
}

interface BaseCaseEntry {
    item: CaseItem;
    isUnassigned: boolean;
    schoolName: string | undefined;
    searchText: string;
    slaDueMs: number;
    updatedAtMs: number;
    createdAtMs: number;
    formattedCreatedAt: string;
    shortCreatedAt: string;
}

interface ComputedCaseEntry extends BaseCaseEntry {
    base: BaseCaseEntry;
    isOverdue: boolean;
    isUrgentSLA: boolean;
}

interface RailTagItem {
    key: string;
    variant: string;
    label: string;
}

interface WorkbenchMutationAlert {
    caseId: string;
    caseCode: string;
    message: string;
}

function pickCursorFromPools(
    primaryPool: readonly CaseItem[],
    fallbackPool: readonly CaseItem[],
    excludedIds: ReadonlySet<string>,
): string | undefined {
    for (let index = primaryPool.length - 1; index >= 0; index -= 1) {
        const candidate = primaryPool[index];
        if (!excludedIds.has(candidate.id)) {
            return candidate.id;
        }
    }
    for (let index = fallbackPool.length - 1; index >= 0; index -= 1) {
        const candidate = fallbackPool[index];
        if (!excludedIds.has(candidate.id)) {
            return candidate.id;
        }
    }
    return undefined;
}

function mergeCaseMessages(
    serverMessages: readonly CaseMessage[],
    previousMessages: readonly CaseMessage[],
    recentSentMessages: readonly CaseMessage[],
): CaseMessage[] {
    if (previousMessages.length === 0 && recentSentMessages.length === 0) {
        return serverMessages as CaseMessage[];
    }
    const seenIds = new Set<string>();
    for (const message of serverMessages) {
        seenIds.add(message.id);
    }
    const extras: CaseMessage[] = [];
    for (const message of previousMessages) {
        if (!seenIds.has(message.id)) {
            seenIds.add(message.id);
            extras.push(message);
        }
    }
    for (const message of recentSentMessages) {
        if (!seenIds.has(message.id)) {
            seenIds.add(message.id);
            extras.push(message);
        }
    }
    if (extras.length === 0) {
        return serverMessages as CaseMessage[];
    }
    return [...serverMessages, ...extras];
}

function isEditableShortcutTarget(target: EventTarget | null): boolean {
    if (!(target instanceof HTMLElement)) {
        return false;
    }
    if (target.isContentEditable) {
        return true;
    }
    const tagName = target.tagName;
    if (tagName === 'INPUT' || tagName === 'TEXTAREA' || tagName === 'SELECT') {
        return true;
    }
    return target.getAttribute('role') === 'textbox';
}

interface CaseRailItemProps {
    entry: ComputedCaseEntry;
    index: number;
    isSelected: boolean;
    isTabStop: boolean;
    isCounselor: boolean;
    currentUserId: string;
    hasUnread: boolean;
    hasDraft: boolean;
    slaClock: SlaClockStore;
    onSelect: (caseId: string) => void;
    onFocusItem: (caseId: string) => void;
    onKeyDown: (event: KeyboardEvent<HTMLButtonElement>, index: number) => void;
    onRegisterRef: (caseId: string, element: HTMLButtonElement | null) => void;
}

const baseCaseEntryCache = new WeakMap<
    CaseItem,
    { schoolName: string | undefined; userId: string; entry: BaseCaseEntry }
>();

const CaseRailItem = memo(function CaseRailItem({
    entry,
    index,
    isSelected,
    isTabStop,
    isCounselor,
    currentUserId,
    hasUnread,
    hasDraft,
    slaClock,
    onSelect,
    onFocusItem,
    onKeyDown,
    onRegisterRef,
}: CaseRailItemProps) {
    const { item, isOverdue, isUnassigned, schoolName, formattedCreatedAt, shortCreatedAt } = entry;
    const isRed = item.lane === 'red' && item.status !== 'closed';
    const isMine = Boolean(item.assigned_to && item.assigned_to === currentUserId);
    const otherAssigneeName =
        item.assigned_to && !isMine ? item.assigned_to_name?.trim() || null : null;

    const railTags: RailTagItem[] = [];
    if (isCounselor) {
        if (isUnassigned) {
            railTags.push({ key: 'unassigned', variant: 'unassigned', label: 'Chưa nhận' });
        } else if (isMine) {
            railTags.push({ key: 'mine', variant: 'mine', label: 'Của bạn' });
        } else if (otherAssigneeName) {
            railTags.push({ key: 'assigned', variant: 'assigned', label: otherAssigneeName });
        }
    }
    if (hasDraft) {
        railTags.push({ key: 'draft', variant: 'draft', label: 'Bản nháp' });
    }
    if (item.escalated_to_school) {
        railTags.push({ key: 'escalated', variant: 'escalated', label: 'Đã chuyển về trường' });
    }
    if (item.flagged_unreliable) {
        railTags.push({ key: 'flagged', variant: 'flagged', label: 'Cần xác minh' });
    }
    if (item.is_witness) {
        railTags.push({ key: 'witness', variant: 'witness', label: 'Báo giúp bạn' });
    }
    const visibleTags = railTags.slice(0, MAX_VISIBLE_RAIL_TAGS);
    const overflowTags = railTags.slice(MAX_VISIBLE_RAIL_TAGS);
    const overflowLabel = overflowTags.map((tag) => tag.label).join(' · ');

    const setButtonRef = useCallback(
        (element: HTMLButtonElement | null) => onRegisterRef(item.id, element),
        [item.id, onRegisterRef],
    );

    return (
        <li className="case-rail-entry">
            <button
                ref={setButtonRef}
                type="button"
                tabIndex={isTabStop ? 0 : -1}
                data-lane={item.lane}
                className={`case-rail-item case-rail-item--lane-${item.lane}${isSelected ? ' case-rail-item--selected' : ''}${isRed ? ' case-rail-item--red' : ''}${isOverdue ? ' case-rail-item--overdue' : ''}`}
                aria-current={isSelected ? 'true' : undefined}
                onClick={() => onSelect(item.id)}
                onPointerEnter={prefetchCaseDetailPanel}
                onFocus={() => {
                    prefetchCaseDetailPanel();
                    onFocusItem(item.id);
                }}
                onKeyDown={(event) => onKeyDown(event, index)}
            >
                <div className="case-rail-item-top">
                    <span className="case-rail-code-wrap">
                        {hasUnread ? (
                            <>
                                <span className="case-rail-unread-dot" aria-hidden="true" title="Có tin nhắn mới" />
                                <span className="sr-only">Có tin nhắn mới, </span>
                            </>
                        ) : null}
                        <span className="font-tabular case-rail-code">{item.case_code}</span>
                        <LaneBadge lane={item.lane} compact />
                    </span>
                    <CaseSlaBadge
                        slaClock={slaClock}
                        slaDueMs={entry.slaDueMs}
                        slaDueAt={item.sla_due_at}
                        status={item.status}
                        variant="inline"
                    />
                </div>

                <div className="case-rail-item-mid">
                    <span className="case-rail-category">{getCaseCategoryLabel(item.category)}</span>
                    <span className="case-rail-status-group">
                        <span className={`status-pill status-pill--${item.status}`}>
                            {CASE_STATUS_LABELS[item.status] ?? item.status}
                        </span>
                        <span className="font-tabular case-rail-date" title={formattedCreatedAt}>
                            {shortCreatedAt}
                        </span>
                    </span>
                </div>

                <div className="case-rail-meta">
                    <span className="case-rail-location-row">
                        <span className="case-rail-school">{schoolName || item.school_id}</span>
                        {item.incident_location?.trim() ? (
                            <>
                                <span className="case-rail-sep" aria-hidden="true">·</span>
                                <span className="case-rail-location">{item.incident_location}</span>
                            </>
                        ) : null}
                    </span>
                    {visibleTags.length > 0 ? (
                        <span className="case-tags-row">
                            {visibleTags.map((tag) => (
                                <span key={tag.key} className={`case-tag case-tag--${tag.variant}`}>
                                    {tag.label}
                                </span>
                            ))}
                            {overflowTags.length > 0 ? (
                                <span
                                    className="case-tag case-tag--more font-tabular"
                                    title={overflowLabel}
                                    aria-label={`Thêm ${overflowTags.length} nhãn: ${overflowLabel}`}
                                >
                                    +{overflowTags.length}
                                </span>
                            ) : null}
                        </span>
                    ) : null}
                </div>
            </button>
        </li>
    );
});

export interface CaseWorkbenchViewProps {
    user: UserProfile;
    cases: CaseItem[];
    schools?: School[];
    selectedSchoolId?: string;
    loading?: boolean;
    error?: string | null;
    selectedCaseId?: string | null;
    onSelectCase?: (caseId: string | null) => void;
    onRefresh?: () => void;
    onCaseUpdated?: (updated: CaseItem) => void;
    onCaseMessageSent?: (caseId: string, message: CaseMessage) => void;
    restorativeByCase?: Record<string, Record<string, boolean>>;
    onToggleRestorativeStep?: (caseId: string, stepId: string) => void;
    liveAlert?: CaseSSEEvent | null;
    unreadCaseIds?: ReadonlySet<string>;
    deletedCaseEvents?: ReadonlyArray<{ caseId: string; sequence: number }>;
    queueResetNonce?: number;
    sseResyncNonce?: number;
    activeCaseSyncNonce?: number;
    active?: boolean;
    client?: ApiClient;
}

export const CaseWorkbenchView = memo(function CaseWorkbenchView({
    user,
    cases,
    schools = [],
    selectedSchoolId = '',
    loading = false,
    error = null,
    selectedCaseId,
    onSelectCase,
    onRefresh,
    onCaseUpdated,
    onCaseMessageSent,
    restorativeByCase,
    onToggleRestorativeStep,
    liveAlert = null,
    unreadCaseIds = EMPTY_UNREAD_SET,
    deletedCaseEvents = EMPTY_DELETED_CASE_EVENTS,
    queueResetNonce = 0,
    sseResyncNonce = 0,
    activeCaseSyncNonce = 0,
    active = true,
    client = apiClient,
}: CaseWorkbenchViewProps) {
    const isCounselor = user.role === 'counselor';
    const isAdmin = user.role === 'admin';

    const [internalSelectedId, setInternalSelectedId] = useState<string | null>(null);
    const [rovingCaseId, setRovingCaseId] = useState<string | null>(null);
    const activeCaseId = selectedCaseId !== undefined ? selectedCaseId : internalSelectedId;

    const setActiveCaseId = useCallback(
        (nextId: string | null) => {
            if (nextId !== null) {
                setRovingCaseId(nextId);
            }
            if (onSelectCase) {
                onSelectCase(nextId);
            } else {
                setInternalSelectedId(nextId);
            }
        },
        [onSelectCase],
    );

    const [localCaseOverrides, setLocalCaseOverrides] = useState<Record<string, CaseItem>>(
        NO_CASE_OVERRIDES,
    );
    const [extraCases, setExtraCases] = useState<CaseItem[]>([]);
    const [extraExhausted, setExtraExhausted] = useState(false);
    const [loadingMoreCases, setLoadingMoreCases] = useState(false);
    const [loadMoreError, setLoadMoreError] = useState<string | null>(null);
    const [loadMoreNotice, setLoadMoreNotice] = useState<string | null>(null);
    const [mutationAlert, setMutationAlert] = useState<WorkbenchMutationAlert | null>(null);
    const loadMoreCooldown = useRetryCooldown();
    const loadMoreAbortRef = useRef<AbortController | null>(null);
    const prevCasesRef = useRef<CaseItem[]>(cases);
    const extraCasesRef = useRef<CaseItem[]>(extraCases);
    extraCasesRef.current = extraCases;
    const mutatedPriorityIdsRef = useRef<Set<string>>(new Set());
    const pendingLocalUpdatedRef = useRef<Map<string, CaseItem>>(new Map());
    const caseMutationEpochRef = useRef<Map<string, number>>(new Map());
    const recentSentMessagesRef = useRef<Map<string, CaseMessage[]>>(new Map());
    const restartCursorFromPage1Ref = useRef(false);
    const page1TailShiftEpochRef = useRef(0);
    const lastHandledDeletedSequenceRef = useRef<number>(
        deletedCaseEvents.reduce((maxSequence, entry) => Math.max(maxSequence, entry.sequence), 0),
    );
    const lastHandledQueueResetNonceRef = useRef<number>(queueResetNonce);
    const preserveNextResetNoticeRef = useRef(false);
    const backgroundDetailSyncRef = useRef(false);
    const pendingBackgroundDetailReloadRef = useRef(false);

    useEffect(() => {
        const previousCases = prevCasesRef.current;
        prevCasesRef.current = cases;
        setLocalCaseOverrides(NO_CASE_OVERRIDES);

        const pendingUpdates = pendingLocalUpdatedRef.current;
        if (!isFreshServerCasesList(previousCases, cases)) {
            const previousById = new Map<string, CaseItem>();
            for (const item of previousCases) {
                previousById.set(item.id, item);
            }
            for (const item of cases) {
                const prevItem = previousById.get(item.id);
                if (prevItem && prevItem !== item && hasCasePriorityRankChanged(prevItem, item)) {
                    mutatedPriorityIdsRef.current.add(item.id);
                }
            }
            pendingUpdates.clear();
            return;
        }

        if (isClonedLocalUpdateEcho(previousCases, cases, pendingUpdates)) {
            pendingUpdates.clear();
            return;
        }

        pendingUpdates.clear();
        const extraIds = new Set<string>();
        for (const item of extraCasesRef.current) {
            extraIds.add(item.id);
        }
        const freshCaseIds = new Set<string>();
        for (const item of cases) {
            freshCaseIds.add(item.id);
        }
        for (const mutatedId of Array.from(mutatedPriorityIdsRef.current)) {
            if (freshCaseIds.has(mutatedId) || !extraIds.has(mutatedId)) {
                mutatedPriorityIdsRef.current.delete(mutatedId);
            }
        }
        setExtraCases((prev) =>
            prev.some((item) => freshCaseIds.has(item.id))
                ? prev.filter((item) => !freshCaseIds.has(item.id))
                : prev,
        );
        const previousTailId =
            previousCases.length > 0 ? (previousCases[previousCases.length - 1]?.id ?? null) : null;
        const nextTailId = cases.length > 0 ? (cases[cases.length - 1]?.id ?? null) : null;
        if (
            cases.length >= CASE_PAGE_SIZE &&
            previousTailId !== null &&
            nextTailId !== null &&
            previousTailId !== nextTailId
        ) {
            if (
                (extraCasesRef.current.length > 0 || loadMoreAbortRef.current !== null) &&
                !freshCaseIds.has(previousTailId) &&
                !extraIds.has(previousTailId)
            ) {
                restartCursorFromPage1Ref.current = true;
                page1TailShiftEpochRef.current += 1;
            }
            setExtraExhausted((wasExhausted) => (wasExhausted ? false : wasExhausted));
        }
    }, [cases]);

    useEffect(() => {
        const previousHandledSequence = lastHandledDeletedSequenceRef.current;
        let nextHandledSequence = previousHandledSequence;
        const deletedIds = new Set<string>();
        for (const eventEntry of deletedCaseEvents) {
            if (eventEntry.sequence > previousHandledSequence) {
                deletedIds.add(eventEntry.caseId);
                if (eventEntry.sequence > nextHandledSequence) {
                    nextHandledSequence = eventEntry.sequence;
                }
            }
        }
        if (deletedIds.size === 0) {
            return;
        }
        lastHandledDeletedSequenceRef.current = nextHandledSequence;
        for (const deletedId of deletedIds) {
            mutatedPriorityIdsRef.current.delete(deletedId);
            pendingLocalUpdatedRef.current.delete(deletedId);
            caseMutationEpochRef.current.delete(deletedId);
            recentSentMessagesRef.current.delete(deletedId);
        }
        setMutationAlert((prev) => (prev && deletedIds.has(prev.caseId) ? null : prev));
        setExtraCases((prev) =>
            prev.some((item) => deletedIds.has(item.id))
                ? prev.filter((item) => !deletedIds.has(item.id))
                : prev,
        );
        setLocalCaseOverrides((prev) => {
            let hasDeletedOverride = false;
            for (const deletedId of deletedIds) {
                if (deletedId in prev) {
                    hasDeletedOverride = true;
                    break;
                }
            }
            if (!hasDeletedOverride) {
                return prev;
            }
            const next = { ...prev };
            for (const deletedId of deletedIds) {
                delete next[deletedId];
            }
            return Object.keys(next).length === 0 ? NO_CASE_OVERRIDES : next;
        });
    }, [deletedCaseEvents]);

    useEffect(() => {
        if (queueResetNonce === lastHandledQueueResetNonceRef.current) {
            return;
        }
        lastHandledQueueResetNonceRef.current = queueResetNonce;
        const shouldPreserveNotice = preserveNextResetNoticeRef.current;
        preserveNextResetNoticeRef.current = false;
        loadMoreAbortRef.current?.abort();
        loadMoreAbortRef.current = null;
        mutatedPriorityIdsRef.current.clear();
        pendingLocalUpdatedRef.current.clear();
        restartCursorFromPage1Ref.current = false;
        setExtraCases((prev) => (prev.length === 0 ? prev : []));
        setExtraExhausted(false);
        setLoadingMoreCases(false);
        setLoadMoreError(null);
        if (!shouldPreserveNotice) {
            setLoadMoreNotice(null);
        }
        loadMoreCooldown.clearCooldown();
    }, [queueResetNonce]);

    useEffect(() => {
        preserveNextResetNoticeRef.current = false;
        loadMoreAbortRef.current?.abort();
        loadMoreAbortRef.current = null;
        mutatedPriorityIdsRef.current.clear();
        pendingLocalUpdatedRef.current.clear();
        restartCursorFromPage1Ref.current = false;
        setExtraCases([]);
        setExtraExhausted(false);
        setLoadingMoreCases(false);
        setLoadMoreError(null);
        setLoadMoreNotice(null);
        loadMoreCooldown.clearCooldown();
    }, [user.id, isCounselor, selectedSchoolId]);

    useEffect(() => {
        if (cases.length < CASE_PAGE_SIZE) {
            loadMoreAbortRef.current?.abort();
            loadMoreAbortRef.current = null;
            restartCursorFromPage1Ref.current = false;
            setExtraCases((prev) => (prev.length === 0 ? prev : []));
            setExtraExhausted(false);
            setLoadingMoreCases(false);
            setLoadMoreError(null);
            setLoadMoreNotice(null);
        }
    }, [cases.length]);

    useEffect(() => {
        return () => {
            loadMoreAbortRef.current?.abort();
        };
    }, []);

    const handleLoadMoreCases = useCallback(async () => {
        if (!isCounselor || loadingMoreCases || extraExhausted || loadMoreCooldown.isCoolingDown) {
            return;
        }
        if (extraCases.length === 0 && cases.length === 0) {
            setExtraExhausted(true);
            return;
        }
        const restartFromPage1 = restartCursorFromPage1Ref.current;
        const shiftEpochAtStart = page1TailShiftEpochRef.current;
        const primaryPool = !restartFromPage1 && extraCases.length > 0 ? extraCases : cases;
        const fallbackPool = !restartFromPage1 && extraCases.length > 0 ? cases : [];
        const mutatedIds = mutatedPriorityIdsRef.current;
        const afterId = pickCursorFromPools(primaryPool, fallbackPool, mutatedIds);

        loadMoreAbortRef.current?.abort();
        const controller = new AbortController();
        loadMoreAbortRef.current = controller;
        preserveNextResetNoticeRef.current = false;
        setLoadingMoreCases(true);
        setLoadMoreError(null);
        setLoadMoreNotice(null);

        const applyLoadedPage = (
            nextPage: CaseItem[],
            isRestartPage: boolean,
            usedAfterId: string | undefined,
        ): boolean => {
            const currentCases = prevCasesRef.current;
            const currentExtra = extraCasesRef.current;
            if (isRestartPage) {
                if (page1TailShiftEpochRef.current === shiftEpochAtStart) {
                    restartCursorFromPage1Ref.current = false;
                }
                const page1Ids = new Set<string>();
                for (const item of currentCases) {
                    page1Ids.add(item.id);
                }
                const freshExtra: CaseItem[] = [];
                const freshExtraIds = new Set<string>();
                for (const item of nextPage) {
                    if (!page1Ids.has(item.id) && !freshExtraIds.has(item.id)) {
                        freshExtraIds.add(item.id);
                        freshExtra.push(item);
                    }
                }
                const trailingExtra = currentExtra.filter(
                    (item) => !page1Ids.has(item.id) && !freshExtraIds.has(item.id),
                );
                setExtraCases([...freshExtra, ...trailingExtra]);
                if (!restartCursorFromPage1Ref.current && nextPage.length < CASE_PAGE_SIZE) {
                    setExtraExhausted(true);
                } else if (nextPage.length >= CASE_PAGE_SIZE && freshExtra.length === 0) {
                    if (usedAfterId) {
                        mutatedPriorityIdsRef.current.add(usedAfterId);
                    }
                    restartCursorFromPage1Ref.current = true;
                    setLoadMoreNotice('Thứ tự ưu tiên vừa thay đổi. Bấm tải thêm lần nữa để tiếp tục.');
                    return true;
                }
                return false;
            }

            const existingIds = new Set<string>();
            for (const item of currentCases) {
                existingIds.add(item.id);
            }
            for (const item of currentExtra) {
                existingIds.add(item.id);
            }
            const appended: CaseItem[] = [];
            for (const item of nextPage) {
                if (!existingIds.has(item.id)) {
                    existingIds.add(item.id);
                    appended.push(item);
                }
            }
            if (appended.length > 0) {
                setExtraCases((prev) => [...prev, ...appended]);
            }
            if (!restartCursorFromPage1Ref.current && nextPage.length < CASE_PAGE_SIZE) {
                setExtraExhausted(true);
            } else if (nextPage.length >= CASE_PAGE_SIZE && appended.length === 0) {
                if (usedAfterId) {
                    mutatedPriorityIdsRef.current.add(usedAfterId);
                }
                restartCursorFromPage1Ref.current = true;
                setLoadMoreNotice('Thứ tự ưu tiên vừa thay đổi. Bấm tải thêm lần nữa để tiếp tục.');
                return true;
            }
            return false;
        };

        const resetPaginationToPage1 = () => {
            mutatedPriorityIdsRef.current.clear();
            restartCursorFromPage1Ref.current = false;
            setExtraCases([]);
            setExtraExhausted(false);
            setLoadMoreError(null);
            setLoadMoreNotice('Vị trí tải trang trước đã thay đổi, đã đặt lại về trang đầu.');
            if (onRefresh) {
                preserveNextResetNoticeRef.current = true;
                onRefresh();
            }
        };

        try {
            const nextPage = await client.listCounselorCases(
                {
                    ...(selectedSchoolId ? { school_id: selectedSchoolId } : {}),
                    limit: CASE_PAGE_SIZE,
                    ...(afterId ? { after_id: afterId } : {}),
                },
                controller.signal,
            );
            if (controller.signal.aborted) {
                return;
            }
            applyLoadedPage(nextPage, restartFromPage1, afterId);
        } catch (err) {
            if (controller.signal.aborted || (err instanceof Error && err.name === 'AbortError')) {
                return;
            }
            if (err instanceof ApiError && err.status === 400 && afterId) {
                mutatedPriorityIdsRef.current.add(afterId);
                const fallbackAfterId = pickCursorFromPools(
                    prevCasesRef.current,
                    [],
                    mutatedPriorityIdsRef.current,
                );
                if (!fallbackAfterId) {
                    resetPaginationToPage1();
                    return;
                }
                try {
                    const recoveredPage = await client.listCounselorCases(
                        {
                            ...(selectedSchoolId ? { school_id: selectedSchoolId } : {}),
                            limit: CASE_PAGE_SIZE,
                            after_id: fallbackAfterId,
                        },
                        controller.signal,
                    );
                    if (controller.signal.aborted) {
                        return;
                    }
                    const setRetryNotice = applyLoadedPage(recoveredPage, true, fallbackAfterId);
                    if (!setRetryNotice) {
                        setLoadMoreNotice('Danh sách đã thay đổi, đã tự động đồng bộ lại vị trí tải trang.');
                    }
                } catch (recoveryErr) {
                    if (
                        controller.signal.aborted ||
                        (recoveryErr instanceof Error && recoveryErr.name === 'AbortError')
                    ) {
                        return;
                    }
                    if (recoveryErr instanceof ApiError && recoveryErr.status === 400) {
                        resetPaginationToPage1();
                        return;
                    }
                    loadMoreCooldown.startCooldownFromError(recoveryErr);
                    setLoadMoreError(
                        recoveryErr instanceof ApiError
                            ? recoveryErr.message
                            : 'Không tải thêm được vụ việc.',
                    );
                }
                return;
            }
            loadMoreCooldown.startCooldownFromError(err);
            setLoadMoreError(
                err instanceof ApiError ? err.message : 'Không tải thêm được vụ việc.',
            );
        } finally {
            if (loadMoreAbortRef.current === controller) {
                loadMoreAbortRef.current = null;
                setLoadingMoreCases(false);
            }
        }
    }, [
        cases,
        client,
        extraCases,
        extraExhausted,
        isCounselor,
        loadMoreCooldown.isCoolingDown,
        loadMoreCooldown.startCooldownFromError,
        loadingMoreCases,
        onRefresh,
        selectedSchoolId,
    ]);

    const mergedCases = useMemo(() => {
        const base =
            localCaseOverrides === NO_CASE_OVERRIDES
                ? cases
                : cases.map((item) => localCaseOverrides[item.id] ?? item);
        if (extraCases.length === 0) {
            return sortCasesByPriority(base);
        }
        const seenIds = new Set<string>();
        const combined: CaseItem[] = [];
        for (const item of base) {
            seenIds.add(item.id);
            combined.push(item);
        }
        for (const item of extraCases) {
            if (!seenIds.has(item.id)) {
                seenIds.add(item.id);
                combined.push(localCaseOverrides[item.id] ?? item);
            }
        }
        return sortCasesByPriority(combined);
    }, [cases, extraCases, localCaseOverrides]);

    const schoolsById = useMemo(() => {
        const map = new Map<string, School>();
        for (const school of schools) {
            map.set(school.id, school);
        }
        return map;
    }, [schools]);

    const [laneFilter, setLaneFilter] = useState<CaseLane | ''>('');
    const [statusFilter, setStatusFilter] = useState<StatusFilterValue>('');
    const [unassignedOnly, setUnassignedOnly] = useState(false);
    const [assignedToMeOnly, setAssignedToMeOnly] = useState(false);
    const [urgentSLAOnly, setUrgentSLAOnly] = useState(false);
    const [sortMode, setSortMode] = useState<QueueSortMode>('priority');
    const [searchQuery, setSearchQuery] = useState('');
    const deferredSearchQuery = useDeferredValue(searchQuery);
    const chatDraftsByCaseRef = useRef<Map<string, string>>(new Map());
    const [draftCaseIds, setDraftCaseIds] = useState<ReadonlySet<string>>(() => new Set());

    useEffect(() => {
        chatDraftsByCaseRef.current.clear();
        caseMutationEpochRef.current.clear();
        recentSentMessagesRef.current.clear();
        setDraftCaseIds(new Set());
        setMutationAlert(null);
    }, [user.id]);

    const handleChatDraftChange = useCallback(
        (caseId: string, value: string, expectedDraft?: string) => {
            if (
                expectedDraft !== undefined &&
                chatDraftsByCaseRef.current.get(caseId) !== expectedDraft
            ) {
                return;
            }
            const trimmed = value.trim();
            if (trimmed) {
                chatDraftsByCaseRef.current.set(caseId, value);
            } else {
                chatDraftsByCaseRef.current.delete(caseId);
            }
            setDraftCaseIds((current) => {
                const exists = current.has(caseId);
                if (Boolean(trimmed) === exists) {
                    return current;
                }
                const next = new Set(current);
                if (trimmed) {
                    next.add(caseId);
                } else {
                    next.delete(caseId);
                }
                return next;
            });
        },
        [],
    );

    const slaClockRef = useRef<SlaClockStore | null>(null);
    if (!slaClockRef.current) {
        slaClockRef.current = new SlaClockStore(Date.now());
    }
    const slaClock = slaClockRef.current;
    const [slaBoundaryVersion, setSlaBoundaryVersion] = useState(0);

    const [detail, setDetail] = useState<CaseDetail | null>(null);
    const [detailLoading, setDetailLoading] = useState(false);
    const [detailError, setDetailError] = useState<string | null>(null);
    const [detailReloadNonce, setDetailReloadNonce] = useState(0);
    const skipDetailCacheRef = useRef(false);
    const lastHandledAlertRef = useRef<CaseSSEEvent | null>(liveAlert);
    const handledAlertsRef = useRef<WeakSet<CaseSSEEvent>>(new WeakSet());
    const lastHandledResyncNonceRef = useRef(sseResyncNonce);
    const lastHandledActiveCaseSyncNonceRef = useRef(activeCaseSyncNonce);

    const [internalRestorativeByCase, setInternalRestorativeByCase] = useState<
        Record<string, Record<string, boolean>>
    >({});
    const effectiveRestorativeByCase = restorativeByCase ?? internalRestorativeByCase;
    const isRestorativeSessionPersisted = Boolean(restorativeByCase && onToggleRestorativeStep);
    const queueButtonRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
    const searchInputRef = useRef<HTMLInputElement | null>(null);
    const prevActiveCaseIdRef = useRef<string | null>(activeCaseId);
    const activeCaseIdRef = useRef<string | null>(activeCaseId);
    activeCaseIdRef.current = activeCaseId;

    const registerQueueButtonRef = useCallback((caseId: string, element: HTMLButtonElement | null) => {
        if (element) {
            queueButtonRefs.current.set(caseId, element);
        } else {
            queueButtonRefs.current.delete(caseId);
        }
    }, []);

    useEffect(() => {
        const previousId = prevActiveCaseIdRef.current;
        prevActiveCaseIdRef.current = activeCaseId;
        if (activeCaseId) {
            setRovingCaseId(activeCaseId);
        }
        if (previousId && !activeCaseId) {
            queueButtonRefs.current.get(previousId)?.focus();
        }
    }, [activeCaseId]);

    const {
        baseEntries,
        openLaneCounts,
        closedLaneCounts,
        unassignedCount,
        assignedToMeCount,
        openRedCount,
        openSlaDueTimes,
    } = useMemo(() => {
        const openCounts = { red: 0, orange: 0, yellow: 0, green: 0 };
        const closedCounts = { red: 0, orange: 0, yellow: 0, green: 0 };
        let unassigned = 0;
        let assignedToMe = 0;
        let openRed = 0;
        const dueTimes: number[] = [];
        const computed: BaseCaseEntry[] = [];

        for (const item of mergedCases) {
            if (item.lane in openCounts) {
                if (item.status === 'closed') {
                    closedCounts[item.lane] += 1;
                } else {
                    openCounts[item.lane] += 1;
                }
            }
            const isUnassigned = item.status !== 'closed' && !item.assigned_to;
            if (isUnassigned) {
                unassigned += 1;
            }
            if (item.status !== 'closed' && item.assigned_to === user.id) {
                assignedToMe += 1;
            }
            if (item.lane === 'red' && item.status !== 'closed') {
                openRed += 1;
            }
            const slaDueMs =
                item.status !== 'closed' && item.sla_due_at && item.sla_due_at.trim() !== ''
                    ? Date.parse(item.sla_due_at)
                    : Number.NaN;
            if (!Number.isNaN(slaDueMs)) {
                dueTimes.push(slaDueMs);
            }
            const schoolName = resolveSchoolName(item.school_id, schoolsById, user);
            const cachedBase = baseCaseEntryCache.get(item);
            let entry: BaseCaseEntry;
            if (cachedBase && cachedBase.schoolName === schoolName && cachedBase.userId === user.id) {
                entry = cachedBase.entry;
            } else {
                const searchText = normalizeSearchVI(
                    `${item.case_code}\0${item.reporter_anon_code}\0${item.incident_location ?? ''}\0${item.description ?? ''}\0${item.assigned_to_name ?? ''}\0${schoolName ?? ''}\0${item.school_id}\0${getCaseCategoryLabel(item.category)}`,
                );
                const parsedUpdatedAt = Date.parse(item.updated_at);
                const parsedCreatedAt = Date.parse(item.created_at);
                entry = {
                    item,
                    isUnassigned,
                    schoolName,
                    searchText,
                    slaDueMs,
                    updatedAtMs: Number.isNaN(parsedUpdatedAt) ? 0 : parsedUpdatedAt,
                    createdAtMs: Number.isNaN(parsedCreatedAt) ? 0 : parsedCreatedAt,
                    formattedCreatedAt: formatDateTimeVI(item.created_at),
                    shortCreatedAt: formatRailCreatedAt(item.created_at),
                };
                baseCaseEntryCache.set(item, { schoolName, userId: user.id, entry });
            }
            computed.push(entry);
        }

        return {
            baseEntries: computed,
            openLaneCounts: openCounts,
            closedLaneCounts: closedCounts,
            unassignedCount: unassigned,
            assignedToMeCount: assignedToMe,
            openRedCount: openRed,
            openSlaDueTimes: dueTimes,
        };
    }, [mergedCases, schoolsById, user]);

    const openSlaDueTimesRef = useRef<readonly number[]>(openSlaDueTimes);
    openSlaDueTimesRef.current = openSlaDueTimes;
    const baseEntriesRef = useRef<readonly BaseCaseEntry[]>(baseEntries);
    baseEntriesRef.current = baseEntries;
    const slaTimerKey = useMemo(
        () => computeSlaTickDelayMs(openSlaDueTimes, slaClock.getNow()),
        [openSlaDueTimes, slaClock],
    );

    const prevComputedEntriesRef = useRef<Map<string, ComputedCaseEntry>>(new Map());
    const prevEntriesArrayRef = useRef<ComputedCaseEntry[]>([]);
    const prevSlaStatesRef = useRef<Map<string, SLAState>>(new Map());
    const prevQueueSummaryRef = useRef<QueueSummary | null>(null);

    const { entries, nextEntriesMap, nextSlaStates, quickFilterCounts, queueSummary } = useMemo(() => {
        const currentNow = slaClock.getNow();
        let urgentSLA = 0;
        const prevMap = prevComputedEntriesRef.current;
        const nextMap = new Map<string, ComputedCaseEntry>();
        const slaStates = new Map<string, SLAState>();
        const computed: ComputedCaseEntry[] = [];

        for (const base of baseEntries) {
            const sla = formatSLARemainingFromMs(
                base.slaDueMs,
                base.item.sla_due_at,
                base.item.status,
                currentNow,
            );
            slaStates.set(base.item.id, sla.state);
            const isOverdue = sla.state === 'overdue';
            const isUrgentSLA = isOverdue || sla.state === 'warning';
            if (isUrgentSLA) {
                urgentSLA += 1;
            }
            const previous = prevMap.get(base.item.id);
            const entry =
                previous &&
                previous.base === base &&
                previous.isOverdue === isOverdue &&
                previous.isUrgentSLA === isUrgentSLA
                    ? previous
                    : {
                        ...base,
                        base,
                        isOverdue,
                        isUrgentSLA,
                    };
            nextMap.set(base.item.id, entry);
            computed.push(entry);
        }

        const prevArray = prevEntriesArrayRef.current;
        const entriesArrayUnchanged =
            prevArray.length === computed.length &&
            computed.every((entry, idx) => entry === prevArray[idx]);

        const topCaseId = mergedCases[0]?.id ?? null;
        const prevSummary = prevQueueSummaryRef.current;
        const summary: QueueSummary =
            prevSummary &&
            prevSummary.total === mergedCases.length &&
            prevSummary.openRedCount === openRedCount &&
            prevSummary.unassignedCount === unassignedCount &&
            prevSummary.urgentSLACount === urgentSLA &&
            prevSummary.topCaseId === topCaseId
                ? prevSummary
                : {
                    total: mergedCases.length,
                    openRedCount,
                    unassignedCount,
                    urgentSLACount: urgentSLA,
                    topCaseId,
                };

        return {
            entries: entriesArrayUnchanged ? prevArray : computed,
            nextEntriesMap: nextMap,
            nextSlaStates: slaStates,
            quickFilterCounts: {
                unassigned: unassignedCount,
                assignedToMe: assignedToMeCount,
                urgentSLA,
            },
            queueSummary: summary,
        };
    }, [
        assignedToMeCount,
        baseEntries,
        mergedCases,
        openRedCount,
        slaBoundaryVersion,
        slaClock,
        unassignedCount,
    ]);

    useEffect(() => {
        prevComputedEntriesRef.current = nextEntriesMap;
        prevEntriesArrayRef.current = entries;
        prevSlaStatesRef.current = nextSlaStates;
        prevQueueSummaryRef.current = queueSummary;
    }, [entries, nextEntriesMap, nextSlaStates, queueSummary]);

    useEffect(() => {
        if (!active || slaTimerKey === 0) {
            return;
        }
        const applySlaTick = (tickNow: number) => {
            slaClock.setNow(tickNow);
            let boundaryChanged = false;
            for (const base of baseEntriesRef.current) {
                const nextState = formatSLARemainingFromMs(
                    base.slaDueMs,
                    base.item.sla_due_at,
                    base.item.status,
                    tickNow,
                ).state;
                const prevState = prevSlaStatesRef.current.get(base.item.id);
                if (prevState !== undefined && prevState !== nextState) {
                    const prevUrgent = prevState === 'overdue' || prevState === 'warning';
                    const nextUrgent = nextState === 'overdue' || nextState === 'warning';
                    const prevOverdue = prevState === 'overdue';
                    const nextOverdue = nextState === 'overdue';
                    if (prevUrgent !== nextUrgent || prevOverdue !== nextOverdue) {
                        boundaryChanged = true;
                        break;
                    }
                }
            }
            if (boundaryChanged) {
                setSlaBoundaryVersion((prev) => prev + 1);
            }
        };

        const currentNow = Date.now();
        if (currentNow - slaClock.getNow() >= SLA_CLOCK_REFRESH_THRESHOLD_MS) {
            applySlaTick(currentNow);
        }
        let timerId: number | null = null;
        const clearTick = () => {
            if (timerId !== null) {
                window.clearTimeout(timerId);
                timerId = null;
            }
        };
        const scheduleTick = () => {
            clearTick();
            if (document.hidden) {
                return;
            }
            const delayMs = computeSlaTickDelayMs(openSlaDueTimesRef.current, Date.now());
            if (delayMs === 0) {
                return;
            }
            timerId = window.setTimeout(() => {
                timerId = null;
                if (document.hidden) {
                    return;
                }
                applySlaTick(Date.now());
                scheduleTick();
            }, delayMs);
        };
        const handleVisibilityChange = () => {
            if (document.hidden) {
                clearTick();
                return;
            }
            applySlaTick(Date.now());
            scheduleTick();
        };
        document.addEventListener('visibilitychange', handleVisibilityChange);
        scheduleTick();
        return () => {
            clearTick();
            document.removeEventListener('visibilitychange', handleVisibilityChange);
        };
    }, [active, slaClock, slaTimerKey]);

    const filteredEntries = useMemo(() => {
        const query = normalizeSearchVI(deferredSearchQuery.trim());

        const filtered =
            !laneFilter &&
            !statusFilter &&
            !unassignedOnly &&
            !assignedToMeOnly &&
            !urgentSLAOnly &&
            !query
                ? entries
                : entries.filter((entry) => {
                    const { item } = entry;
                    if (laneFilter && item.lane !== laneFilter) {
                        return false;
                    }
                    if (statusFilter === '__open__') {
                        if (item.status === 'closed') {
                            return false;
                        }
                    } else if (statusFilter && item.status !== statusFilter) {
                        return false;
                    }
                    if (unassignedOnly && !entry.isUnassigned) {
                        return false;
                    }
                    if (assignedToMeOnly && (item.status === 'closed' || item.assigned_to !== user.id)) {
                        return false;
                    }
                    if (urgentSLAOnly && !entry.isUrgentSLA) {
                        return false;
                    }
                    if (!query) {
                        return true;
                    }
                    return entry.searchText.includes(query);
                });

        if (sortMode === 'priority') {
            return filtered;
        }
        return filtered.slice().sort((left, right) =>
            sortMode === 'updated_desc'
                ? right.updatedAtMs - left.updatedAtMs
                : right.createdAtMs - left.createdAtMs,
        );
    }, [
        entries,
        laneFilter,
        statusFilter,
        unassignedOnly,
        assignedToMeOnly,
        urgentSLAOnly,
        deferredSearchQuery,
        sortMode,
        user.id,
    ]);

    const effectiveQueueSummary = useMemo<QueueSummary>(() => {
        const topFilteredId = filteredEntries[0]?.item.id ?? queueSummary.topCaseId;
        if (topFilteredId === queueSummary.topCaseId) {
            return queueSummary;
        }
        return {
            ...queueSummary,
            topCaseId: topFilteredId,
        };
    }, [filteredEntries, queueSummary]);

    const bumpCaseMutationEpoch = useCallback((caseId: string) => {
        const nextEpoch = (caseMutationEpochRef.current.get(caseId) ?? 0) + 1;
        caseMutationEpochRef.current.set(caseId, nextEpoch);
    }, []);

    const handleCaseMutationStart = useCallback(
        (caseId: string) => {
            bumpCaseMutationEpoch(caseId);
        },
        [bumpCaseMutationEpoch],
    );

    const handleMutationError = useCallback((caseId: string, caseCode: string, message: string) => {
        setMutationAlert({ caseId, caseCode, message });
    }, []);

    const applyCaseUpdate = useCallback(
        (updated: CaseItem, isLocalMutation: boolean) => {
            if (isLocalMutation) {
                bumpCaseMutationEpoch(updated.id);
                setMutationAlert((prev) => (prev?.caseId === updated.id ? null : prev));
            }
            const existing = mergedCasesByIdRef.current.get(updated.id);
            if (hasCasePriorityRankChanged(existing, updated)) {
                mutatedPriorityIdsRef.current.add(updated.id);
            }
            pendingLocalUpdatedRef.current.set(updated.id, updated);
            setLocalCaseOverrides((prev) => ({ ...prev, [updated.id]: updated }));
            setExtraCases((prev) =>
                prev.some((item) => item.id === updated.id)
                    ? prev.map((item) => (item.id === updated.id ? updated : item))
                    : prev,
            );
            onCaseUpdated?.(updated);
        },
        [bumpCaseMutationEpoch, onCaseUpdated],
    );

    const handleCaseUpdated = useCallback(
        (updated: CaseItem) => {
            applyCaseUpdate(updated, true);
        },
        [applyCaseUpdate],
    );

    const handleDetailFetchedCase = useCallback(
        (updated: CaseItem) => {
            applyCaseUpdate(updated, false);
        },
        [applyCaseUpdate],
    );

    const handleCaseMessageSent = useCallback(
        (caseId: string, message: CaseMessage) => {
            bumpCaseMutationEpoch(caseId);
            setMutationAlert((prev) => (prev?.caseId === caseId ? null : prev));
            const existingRecent = recentSentMessagesRef.current.get(caseId) ?? [];
            if (!existingRecent.some((item) => item.id === message.id)) {
                const updatedRecent = [...existingRecent, message].slice(-RECENT_SENT_MESSAGE_LIMIT);
                recentSentMessagesRef.current.set(caseId, updatedRecent);
            }
            if (message.created_at) {
                setExtraCases((prev) =>
                    prev.some((item) => item.id === caseId)
                        ? prev.map((item) =>
                            item.id === caseId
                                ? { ...item, updated_at: message.created_at }
                                : item,
                        )
                        : prev,
                );
            }
            onCaseMessageSent?.(caseId, message);
        },
        [bumpCaseMutationEpoch, onCaseMessageSent],
    );

    const handleDetailFetchedCaseRef = useRef(handleDetailFetchedCase);
    handleDetailFetchedCaseRef.current = handleDetailFetchedCase;

    const mergedCasesById = useMemo(() => {
        const nextMap = new Map<string, CaseItem>();
        for (const item of mergedCases) {
            nextMap.set(item.id, item);
        }
        return nextMap;
    }, [mergedCases]);
    const mergedCasesByIdRef = useRef<Map<string, CaseItem>>(mergedCasesById);
    mergedCasesByIdRef.current = mergedCasesById;

    const detailRef = useRef<CaseDetail | null>(detail);
    detailRef.current = detail;

    useEffect(() => {
        if (!activeCaseId) {
            backgroundDetailSyncRef.current = false;
            setDetail(null);
            setDetailError(null);
            setDetailLoading(false);
            return;
        }

        let cancelled = false;
        const controller = new AbortController();
        const startMutationEpoch = caseMutationEpochRef.current.get(activeCaseId) ?? 0;
        const isBackgroundSync =
            backgroundDetailSyncRef.current && detailRef.current?.case.id === activeCaseId;
        backgroundDetailSyncRef.current = false;
        setDetail((prev) => (prev && prev.case.id === activeCaseId ? prev : null));
        if (!isBackgroundSync) {
            setDetailLoading(true);
            setDetailError(null);
        }

        const skipCache = skipDetailCacheRef.current;
        skipDetailCacheRef.current = false;
        const detailOptions = skipCache ? { skipCache: true } : undefined;
        const request = isCounselor
            ? client.getCounselorCase(activeCaseId, controller.signal, detailOptions)
            : client.getSchoolCase(activeCaseId, controller.signal, detailOptions);

        void request
            .then((loaded) => {
                if (cancelled || controller.signal.aborted) {
                    return;
                }
                const serverMessageIds = new Set(loaded.messages.map((message) => message.id));
                const recentSent = recentSentMessagesRef.current.get(loaded.case.id) ?? [];
                const remainingRecent = recentSent.filter(
                    (message) => !serverMessageIds.has(message.id),
                );
                if (remainingRecent.length === 0) {
                    recentSentMessagesRef.current.delete(loaded.case.id);
                } else if (remainingRecent.length !== recentSent.length) {
                    recentSentMessagesRef.current.set(loaded.case.id, remainingRecent);
                }

                const currentMutationEpoch = caseMutationEpochRef.current.get(activeCaseId) ?? 0;
                const latestKnownCase = mergedCasesByIdRef.current.get(loaded.case.id);
                if (currentMutationEpoch !== startMutationEpoch) {
                    setDetail((prev) => {
                        const preferredCase =
                            prev && prev.case.id === loaded.case.id
                                ? prev.case
                                : latestKnownCase ?? loaded.case;
                        const prevMessages =
                            prev && prev.case.id === loaded.case.id ? prev.messages : [];
                        const mergedMessages = mergeCaseMessages(
                            loaded.messages,
                            prevMessages,
                            remainingRecent,
                        );
                        return {
                            ...loaded,
                            case: preferredCase,
                            messages: mergedMessages,
                        };
                    });
                    return;
                }

                const mergedMessages = mergeCaseMessages(loaded.messages, [], remainingRecent);
                setDetail(
                    mergedMessages === loaded.messages
                        ? loaded
                        : { ...loaded, messages: mergedMessages },
                );
                if (!latestKnownCase || !areCaseItemsEqual(latestKnownCase, loaded.case)) {
                    handleDetailFetchedCaseRef.current(loaded.case);
                }
            })
            .catch((err) => {
                if (
                    cancelled ||
                    controller.signal.aborted ||
                    (err instanceof Error && err.name === 'AbortError')
                ) {
                    return;
                }
                if (err instanceof ApiError) {
                    if (err.status === 404 || err.status === 403) {
                        setDetail(null);
                    }
                    setDetailError(err.message);
                } else {
                    setDetailError('Không tải được chi tiết vụ việc.');
                }
            })
            .finally(() => {
                if (!cancelled && !controller.signal.aborted) {
                    setDetailLoading(false);
                }
            });

        return () => {
            cancelled = true;
            controller.abort();
        };
    }, [activeCaseId, isCounselor, client, detailReloadNonce]);

    useEffect(() => {
        const alertChanged = Boolean(
            liveAlert &&
                liveAlert !== lastHandledAlertRef.current &&
                !handledAlertsRef.current.has(liveAlert),
        );
        const activeSyncChanged = activeCaseSyncNonce !== lastHandledActiveCaseSyncNonceRef.current;
        const resyncChanged = sseResyncNonce !== lastHandledResyncNonceRef.current;

        if (alertChanged && liveAlert) {
            lastHandledAlertRef.current = liveAlert;
            handledAlertsRef.current.add(liveAlert);
        }
        if (activeSyncChanged) {
            lastHandledActiveCaseSyncNonceRef.current = activeCaseSyncNonce;
        }
        if (resyncChanged) {
            lastHandledResyncNonceRef.current = sseResyncNonce;
            if (sseResyncNonce > 0 && extraCasesRef.current.length > 0) {
                restartCursorFromPage1Ref.current = true;
                page1TailShiftEpochRef.current += 1;
                setExtraExhausted(false);
            }
        }

        const shouldReload =
            Boolean(activeCaseId) &&
            ((activeSyncChanged && activeCaseSyncNonce > 0) ||
                (resyncChanged && sseResyncNonce > 0) ||
                (alertChanged && liveAlert?.case_id === activeCaseId));

        if (shouldReload) {
            if (!active) {
                pendingBackgroundDetailReloadRef.current = true;
                return;
            }
            backgroundDetailSyncRef.current = true;
            setDetailReloadNonce((prev) => prev + 1);
            return;
        }

        if (active && activeCaseId && pendingBackgroundDetailReloadRef.current) {
            pendingBackgroundDetailReloadRef.current = false;
            backgroundDetailSyncRef.current = true;
            setDetailReloadNonce((prev) => prev + 1);
        }
    }, [active, liveAlert, activeCaseSyncNonce, sseResyncNonce, activeCaseId]);

    const handleOpenTopCase = useCallback(
        (caseId: string) => {
            setActiveCaseId(caseId);
        },
        [setActiveCaseId],
    );

    const handleRetryDetail = useCallback(() => {
        backgroundDetailSyncRef.current = false;
        skipDetailCacheRef.current = true;
        setDetailReloadNonce((prev) => prev + 1);
    }, []);

    const handleBackToQueue = useCallback(() => {
        setActiveCaseId(null);
    }, [setActiveCaseId]);

    const handleToggleRestorativeStep = useCallback(
        (caseId: string, stepId: string) => {
            if (onToggleRestorativeStep) {
                onToggleRestorativeStep(caseId, stepId);
                return;
            }
            setInternalRestorativeByCase((prev) => {
                const currentCaseSteps = prev[caseId] ?? {};
                return {
                    ...prev,
                    [caseId]: {
                        ...currentCaseSteps,
                        [stepId]: !currentCaseSteps[stepId],
                    },
                };
            });
        },
        [onToggleRestorativeStep],
    );

    const clearAllFilters = useCallback(() => {
        setLaneFilter('');
        setStatusFilter('');
        setUnassignedOnly(false);
        setAssignedToMeOnly(false);
        setUrgentSLAOnly(false);
        setSortMode('priority');
        setSearchQuery('');
        searchInputRef.current?.focus();
    }, []);

    const filteredEntriesRef = useRef(filteredEntries);
    filteredEntriesRef.current = filteredEntries;

    useEffect(() => {
        if (!active) {
            return;
        }
        const handleGlobalShortcut = (event: globalThis.KeyboardEvent) => {
            if (
                event.defaultPrevented ||
                event.metaKey ||
                event.ctrlKey ||
                event.altKey ||
                event.isComposing
            ) {
                return;
            }
            if (document.querySelector('.sidebar--open')) {
                return;
            }
            if (isEditableShortcutTarget(event.target)) {
                return;
            }

            if (event.key === '/' && !event.shiftKey) {
                if (searchInputRef.current) {
                    event.preventDefault();
                    searchInputRef.current.focus();
                    searchInputRef.current.select();
                }
                return;
            }

            if ((event.key === 'j' || event.key === 'k') && !event.shiftKey) {
                const list = filteredEntriesRef.current;
                if (list.length === 0) {
                    return;
                }
                const currentId = activeCaseIdRef.current;
                const currentIndex = currentId
                    ? list.findIndex((entry) => entry.item.id === currentId)
                    : -1;
                let nextIndex: number;
                if (event.key === 'j') {
                    nextIndex =
                        currentIndex < 0 ? 0 : Math.min(list.length - 1, currentIndex + 1);
                } else {
                    nextIndex =
                        currentIndex < 0 ? list.length - 1 : Math.max(0, currentIndex - 1);
                }
                const targetId = list[nextIndex]?.item.id;
                if (targetId && targetId !== currentId) {
                    event.preventDefault();
                    setActiveCaseId(targetId);
                    queueButtonRefs.current.get(targetId)?.scrollIntoView?.({ block: 'nearest' });
                }
                return;
            }

            if (
                event.key === 'Escape' &&
                activeCaseIdRef.current
            ) {
                event.preventDefault();
                setActiveCaseId(null);
            }
        };

        window.addEventListener('keydown', handleGlobalShortcut);
        return () => window.removeEventListener('keydown', handleGlobalShortcut);
    }, [active, setActiveCaseId]);

    const handleQueueKeyDown = useCallback((event: KeyboardEvent<HTMLButtonElement>, currentIndex: number) => {
        const list = filteredEntriesRef.current;
        let nextIndex = -1;
        if (event.key === 'ArrowDown') {
            nextIndex = Math.min(list.length - 1, currentIndex + 1);
        } else if (event.key === 'ArrowUp') {
            nextIndex = Math.max(0, currentIndex - 1);
        } else if (event.key === 'Home') {
            nextIndex = 0;
        } else if (event.key === 'End') {
            nextIndex = list.length - 1;
        }

        if (nextIndex >= 0 && nextIndex !== currentIndex) {
            event.preventDefault();
            const targetId = list[nextIndex]?.item.id;
            if (targetId) {
                setRovingCaseId(targetId);
                queueButtonRefs.current.get(targetId)?.focus();
            }
        }
    }, []);

    const hasActiveFilters = Boolean(
        laneFilter ||
            statusFilter ||
            unassignedOnly ||
            assignedToMeOnly ||
            urgentSLAOnly ||
            sortMode !== 'priority' ||
            searchQuery.trim() !== '',
    );

    const rovingRowIndex = rovingCaseId
        ? filteredEntries.findIndex((entry) => entry.item.id === rovingCaseId)
        : -1;
    const activeRowIndex = activeCaseId
        ? filteredEntries.findIndex((entry) => entry.item.id === activeCaseId)
        : -1;
    const focusableRowIndex =
        rovingRowIndex >= 0 ? rovingRowIndex : activeRowIndex >= 0 ? activeRowIndex : 0;

    return (
        <section
            className={`case-workbench-root${activeCaseId ? ' case-workbench-root--detail-open' : ''}`}
            aria-labelledby="cases-heading"
        >
            <div className="workspace-header" data-page-enter>
                <div>
                    <h1 id="cases-heading" className="workspace-title">
                        Vụ việc
                    </h1>
                    <p className="workspace-subtitle">
                        {isCounselor
                            ? 'Xếp theo mức khẩn (Đỏ → Cam → Vàng → Xanh) và hạn phản hồi.'
                            : isAdmin
                                ? 'Vụ việc đã chuyển về trường (chỉ xem).'
                                : 'Vụ việc chuyển về trường xử lý.'}
                    </p>
                </div>

                {onRefresh ? (
                    <button
                        type="button"
                        className="btn btn-sm"
                        onClick={onRefresh}
                        disabled={loading}
                    >
                        <RefreshCw size={14} className={loading ? 'icon-spin' : undefined} aria-hidden="true" />
                        <span>{loading ? 'Đang tải…' : 'Làm mới'}</span>
                    </button>
                ) : null}
            </div>

            <div className="kpi-strip" role="group" aria-label="Tổng quan theo mức ưu tiên" data-page-enter>
                {CASE_LANE_ORDER.map((lane) => {
                    const isSelected = laneFilter === lane;
                    const openCount = openLaneCounts[lane];
                    const closedCount = closedLaneCounts[lane];
                    const hasUrgentRed = lane === 'red' && openRedCount > 0;
                    return (
                        <button
                            key={lane}
                            type="button"
                            className={`kpi-stat kpi-stat--button kpi-stat--${lane}${isSelected ? ' kpi-stat--active' : ''}${hasUrgentRed ? ' kpi-stat--attention' : ''}`}
                            aria-pressed={isSelected}
                            title={
                                closedCount > 0
                                    ? `${openCount} đang mở · ${closedCount} đã đóng`
                                    : `${openCount} đang mở`
                            }
                            onClick={() => setLaneFilter((prev) => (prev === lane ? '' : lane))}
                        >
                            <LaneBadge lane={lane} compact showSLAHint />
                            <div className="kpi-value-group">
                                <p className="kpi-value">{openCount}</p>
                                {closedCount > 0 ? (
                                    <span className="kpi-closed-hint font-tabular">
                                        +{closedCount} đóng
                                    </span>
                                ) : null}
                            </div>
                        </button>
                    );
                })}
            </div>

            {error ? (
                <div className="alert alert-danger alert-spacer" role="alert">
                    <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                    <div className="alert-body">
                        <div>{error}</div>
                        {onRefresh ? (
                            <button
                                type="button"
                                className="btn btn-sm alert-action-btn"
                                onClick={onRefresh}
                                disabled={loading}
                            >
                                Thử lại
                            </button>
                        ) : null}
                    </div>
                </div>
            ) : null}

            {mutationAlert ? (
                <div className="alert alert-danger alert-spacer workbench-mutation-alert" role="alert">
                    <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                    <div className="alert-body">
                        <div>
                            Thao tác trên vụ việc{' '}
                            <strong className="font-tabular">{mutationAlert.caseCode}</strong> chưa lưu được:{' '}
                            {mutationAlert.message}
                        </div>
                        <div className="workbench-mutation-alert-actions">
                            <button
                                type="button"
                                className="btn btn-sm alert-action-btn"
                                onClick={() => {
                                    const targetCaseId = mutationAlert.caseId;
                                    setMutationAlert(null);
                                    setActiveCaseId(targetCaseId);
                                }}
                            >
                                Mở lại {mutationAlert.caseCode}
                            </button>
                            <button
                                type="button"
                                className="btn btn-ghost btn-sm"
                                onClick={() => setMutationAlert(null)}
                            >
                                Đóng
                            </button>
                        </div>
                    </div>
                </div>
            ) : null}

            <div className="triage-toolbar" role="region" aria-label="Bộ lọc vụ việc" data-page-enter>
                <div className="triage-filter-inputs">
                    <div className="triage-toolbar-left">
                        <div className="quick-filter-chips" role="group" aria-label="Lọc nhanh">
                            {isCounselor ? (
                                <>
                                    <button
                                        type="button"
                                        className={`filter-chip${unassignedOnly ? ' filter-chip--active' : ''}`}
                                        aria-pressed={unassignedOnly}
                                        onClick={() => {
                                            setUnassignedOnly((prev) => {
                                                const next = !prev;
                                                if (next) {
                                                    setAssignedToMeOnly(false);
                                                }
                                                return next;
                                            });
                                        }}
                                    >
                                        Chưa ai nhận ({quickFilterCounts.unassigned})
                                    </button>
                                    <button
                                        type="button"
                                        className={`filter-chip${assignedToMeOnly ? ' filter-chip--active' : ''}`}
                                        aria-pressed={assignedToMeOnly}
                                        onClick={() => {
                                            setAssignedToMeOnly((prev) => {
                                                const next = !prev;
                                                if (next) {
                                                    setUnassignedOnly(false);
                                                }
                                                return next;
                                            });
                                        }}
                                    >
                                        Của tôi ({quickFilterCounts.assignedToMe})
                                    </button>
                                </>
                            ) : null}
                            <button
                                type="button"
                                className={`filter-chip${urgentSLAOnly ? ' filter-chip--active filter-chip--red' : ''}`}
                                aria-pressed={urgentSLAOnly}
                                onClick={() => setUrgentSLAOnly((prev) => !prev)}
                            >
                                Sắp hết hạn ({quickFilterCounts.urgentSLA})
                            </button>
                        </div>

                        <div className="triage-select-group">
                            <select
                                aria-label="Lọc theo trạng thái"
                                className="select triage-status-select"
                                value={statusFilter}
                                onChange={(event) => setStatusFilter(event.target.value as StatusFilterValue)}
                            >
                                <option value="">Tất cả trạng thái</option>
                                <option value="__open__">Đang mở</option>
                                {STATUS_FILTER_ORDER.map((status) => (
                                    <option key={status} value={status}>
                                        {CASE_STATUS_LABELS[status]}
                                    </option>
                                ))}
                            </select>

                            <select
                                aria-label="Sắp xếp vụ việc"
                                className="select triage-sort-select"
                                value={sortMode}
                                onChange={(event) => setSortMode(event.target.value as QueueSortMode)}
                            >
                                <option value="priority">Ưu tiên &amp; SLA</option>
                                <option value="updated_desc">Cập nhật mới nhất</option>
                                <option value="created_desc">Mới tạo</option>
                            </select>
                        </div>
                    </div>

                    <div className="triage-search-wrap" role="search">
                        <Search size={15} className="triage-search-icon" aria-hidden="true" />
                        <input
                            ref={searchInputRef}
                            type="search"
                            aria-label="Tìm kiếm vụ việc"
                            className="input triage-search-input"
                            placeholder="Tìm mã vụ, trường, địa điểm… (/)"
                            value={searchQuery}
                            onChange={(event) => setSearchQuery(event.target.value)}
                        />
                        {searchQuery ? (
                            <button
                                type="button"
                                className="triage-search-clear"
                                aria-label="Xóa từ khóa tìm kiếm"
                                onClick={() => {
                                    setSearchQuery('');
                                    searchInputRef.current?.focus();
                                }}
                            >
                                <X size={14} aria-hidden="true" />
                            </button>
                        ) : null}
                    </div>
                </div>
            </div>

            <div className={`workbench-split${activeCaseId ? ' workbench-split--detail-open' : ''}`} data-page-enter>
                <div className="panel case-queue-rail">
                    <div className="panel-header">
                        <strong>Danh sách</strong>
                        <div className="panel-header-meta">
                            <span className="font-tabular panel-header-count">
                                {filteredEntries.length}/{mergedCases.length} vụ việc
                            </span>
                            {hasActiveFilters && filteredEntries.length > 0 ? (
                                <button
                                    type="button"
                                    className="btn btn-ghost btn-xs"
                                    onClick={clearAllFilters}
                                >
                                    <RotateCcw size={12} aria-hidden="true" />
                                    <span>Đặt lại</span>
                                </button>
                            ) : null}
                            {effectiveQueueSummary.total > 0 && effectiveQueueSummary.topCaseId ? (
                                <button
                                    type="button"
                                    className="btn btn-primary btn-xs case-list-top-cta"
                                    onPointerEnter={prefetchCaseDetailPanel}
                                    onFocus={prefetchCaseDetailPanel}
                                    onClick={() => handleOpenTopCase(effectiveQueueSummary.topCaseId!)}
                                >
                                    <span>Mở vụ việc ưu tiên nhất</span>
                                    <ArrowRight size={12} aria-hidden="true" />
                                </button>
                            ) : null}
                        </div>
                    </div>

                    {loading && filteredEntries.length === 0 ? (
                        <div className="panel-body case-rail-loading">
                            <Skeleton variant="list" rows={4} label="Đang tải vụ việc…" />
                        </div>
                    ) : filteredEntries.length === 0 ? (
                        <div className="panel-body case-rail-empty">
                            {!error && mergedCases.length === 0 ? <ShieldPose pose="rest" size={68} /> : null}
                            <p className="detail-muted-copy">
                                {error && mergedCases.length === 0
                                    ? 'Không thể tải danh sách vụ việc.'
                                    : mergedCases.length === 0
                                        ? 'Chưa có vụ việc.'
                                        : 'Không có vụ việc khớp bộ lọc.'}
                            </p>
                            {error && mergedCases.length === 0 ? (
                                onRefresh ? (
                                    <button
                                        type="button"
                                        className="btn btn-sm case-rail-reset-btn"
                                        onClick={onRefresh}
                                        disabled={loading}
                                    >
                                        Thử lại
                                    </button>
                                ) : null
                            ) : hasActiveFilters ? (
                                <button
                                    type="button"
                                    className="btn btn-sm case-rail-reset-btn"
                                    onClick={clearAllFilters}
                                >
                                    Xóa bộ lọc
                                </button>
                            ) : null}
                            {isCounselor &&
                            ((!extraExhausted && cases.length >= CASE_PAGE_SIZE) ||
                                loadMoreError ||
                                loadMoreNotice) ? (
                                <div className="case-rail-cap-note">
                                    {loadMoreNotice ? (
                                        <p className="case-rail-load-more-notice" role="status">
                                            {loadMoreNotice}
                                        </p>
                                    ) : null}
                                    {loadMoreError ? (
                                        <p className="case-rail-load-more-error" role="alert">
                                            {formatCooldownErrorMessage(
                                                loadMoreError,
                                                loadMoreCooldown.remainingSeconds,
                                            )}
                                        </p>
                                    ) : null}
                                    {(!extraExhausted && cases.length >= CASE_PAGE_SIZE) ||
                                    loadMoreError ? (
                                        <button
                                            type="button"
                                            className="btn btn-xs case-rail-load-more-btn"
                                            disabled={loadingMoreCases || loadMoreCooldown.isCoolingDown}
                                            onClick={() => void handleLoadMoreCases()}
                                        >
                                            {loadingMoreCases
                                                ? 'Đang tải thêm…'
                                                : loadMoreCooldown.isCoolingDown
                                                    ? `Chờ ${loadMoreCooldown.remainingSeconds}s`
                                                    : 'Tải thêm vụ việc'}
                                        </button>
                                    ) : null}
                                </div>
                            ) : null}
                        </div>
                    ) : (
                        <ul className="case-rail-list" aria-label="Danh sách vụ việc" data-scroll-contain>
                            {filteredEntries.map((entry, index) => (
                                <CaseRailItem
                                    key={entry.item.id}
                                    entry={entry}
                                    index={index}
                                    isSelected={activeCaseId === entry.item.id}
                                    isTabStop={index === focusableRowIndex}
                                    isCounselor={isCounselor}
                                    currentUserId={user.id}
                                    hasUnread={unreadCaseIds.has(entry.item.id)}
                                    hasDraft={draftCaseIds.has(entry.item.id)}
                                    slaClock={slaClock}
                                    onSelect={setActiveCaseId}
                                    onFocusItem={setRovingCaseId}
                                    onKeyDown={handleQueueKeyDown}
                                    onRegisterRef={registerQueueButtonRef}
                                />
                            ))}
                            {isCounselor &&
                            ((!extraExhausted && cases.length >= CASE_PAGE_SIZE) ||
                                loadMoreError ||
                                loadMoreNotice) ? (
                                <li className="case-rail-cap-note">
                                    {loadMoreNotice ? (
                                        <p className="case-rail-load-more-notice" role="status">
                                            {loadMoreNotice}
                                        </p>
                                    ) : null}
                                    {loadMoreError ? (
                                        <p className="case-rail-load-more-error" role="alert">
                                            {formatCooldownErrorMessage(
                                                loadMoreError,
                                                loadMoreCooldown.remainingSeconds,
                                            )}
                                        </p>
                                    ) : null}
                                    {(!extraExhausted && cases.length >= CASE_PAGE_SIZE) ||
                                    loadMoreError ? (
                                        <button
                                            type="button"
                                            className="btn btn-xs case-rail-load-more-btn"
                                            disabled={loadingMoreCases || loadMoreCooldown.isCoolingDown}
                                            onClick={() => void handleLoadMoreCases()}
                                        >
                                            {loadingMoreCases
                                                ? 'Đang tải thêm…'
                                                : loadMoreCooldown.isCoolingDown
                                                    ? `Chờ ${loadMoreCooldown.remainingSeconds}s`
                                                    : 'Tải thêm vụ việc'}
                                        </button>
                                    ) : null}
                                </li>
                            ) : !isCounselor && mergedCases.length >= SCHOOL_CASE_CAP ? (
                                <li className="case-rail-cap-note">
                                    Hiển thị tối đa {SCHOOL_CASE_CAP} vụ việc gần nhất. Dùng bộ lọc trường hoặc trạng thái để thu hẹp.
                                </li>
                            ) : null}
                        </ul>
                    )}
                </div>

                <div className="case-detail-column">
                    {activeCaseId ? (
                        <SectionErrorBoundary
                            resetKey={activeCaseId}
                            label="chi tiết vụ việc"
                            onDismiss={handleBackToQueue}
                        >
                            <Suspense
                                fallback={
                                    <section className="panel case-detail-panel" aria-label="Chi tiết vụ việc">
                                        <div className="panel-body">
                                            <Skeleton variant="detail" label="Đang tải chi tiết…" />
                                        </div>
                                    </section>
                                }
                            >
                                <LazyCaseDetailPanel
                                    user={user}
                                    selectedCaseId={activeCaseId}
                                    detail={detail}
                                    loading={detailLoading}
                                    error={detailError}
                                    schoolsById={schoolsById}
                                    slaClock={slaClock}
                                    initialChatDraft={
                                        chatDraftsByCaseRef.current.get(activeCaseId) ?? ''
                                    }
                                    onChatDraftChange={handleChatDraftChange}
                                    restorativeSteps={
                                        effectiveRestorativeByCase[activeCaseId] ?? EMPTY_RESTORATIVE_STEPS
                                    }
                                    isRestorativeSessionPersisted={isRestorativeSessionPersisted}
                                    onToggleRestorativeStep={handleToggleRestorativeStep}
                                    onRetry={handleRetryDetail}
                                    onBack={handleBackToQueue}
                                    onCaseUpdated={handleCaseUpdated}
                                    onCaseMessageSent={handleCaseMessageSent}
                                    onCaseMutationStart={handleCaseMutationStart}
                                    onMutationError={handleMutationError}
                                    onDetailUpdated={setDetail}
                                    client={client}
                                />
                            </Suspense>
                        </SectionErrorBoundary>
                    ) : null}
                </div>
            </div>
        </section>
    );
});
