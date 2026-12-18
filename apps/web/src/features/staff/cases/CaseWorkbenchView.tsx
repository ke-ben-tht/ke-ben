import { ShieldPose } from '../../../shared/components/ShieldPose';
import {
    memo,
    useCallback,
    useDeferredValue,
    useEffect,
    useMemo,
    useRef,
    useState,
    type KeyboardEvent,
} from 'react';
import { AlertCircle, RefreshCw, RotateCcw, Search, X } from 'lucide-react';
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
    type SLARemainingInfo,
    type School,
    type UserProfile,
} from '../../../shared/types/api';
import {
    CaseDetailPanel,
    isNarrowWorkbenchViewport,
    type QueueSummary,
} from './CaseDetailPanel';
import { LaneBadge } from '../../../shared/components/LaneBadge';
import { Skeleton } from '../../../shared/components/arc/Skeleton';
import './CaseWorkbenchView.css';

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
const EMPTY_DELETED_CASE_EVENTS: ReadonlyArray<{ caseId: string; seq: number }> = [];
const NO_CASE_OVERRIDES: Record<string, CaseItem> = {};
const EMPTY_RESTORATIVE_STEPS: Record<string, boolean> = {};
const SLA_NEAR_DEADLINE_WINDOW_MS = 40 * 60_000;
const CASE_PAGE_SIZE = 200;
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
    sla: SLARemainingInfo;
    isUrgentSLA: boolean;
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
    onSelect,
    onFocusItem,
    onKeyDown,
    onRegisterRef,
}: CaseRailItemProps) {
    const { item, sla, isUnassigned, schoolName, formattedCreatedAt, shortCreatedAt } = entry;
    const isRed = item.lane === 'red' && item.status !== 'closed';
    const isOverdue = sla.state === 'overdue';
    const isMine = Boolean(item.assigned_to && item.assigned_to === currentUserId);
    const otherAssigneeName =
        item.assigned_to && !isMine ? item.assigned_to_name?.trim() || null : null;
    const hasTags = Boolean(
        item.is_witness ||
            item.escalated_to_school ||
            item.flagged_unreliable ||
            hasDraft ||
            (isCounselor && (isUnassigned || isMine || otherAssigneeName)),
    );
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
                onFocus={() => onFocusItem(item.id)}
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
                    <span className={`sla-inline sla-inline--${sla.state} font-tabular`}>
                        {sla.label}
                    </span>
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
                    <span className="case-rail-school">{schoolName || item.school_id}</span>
                    {item.incident_location?.trim() ? (
                        <>
                            <span className="case-rail-sep" aria-hidden="true">·</span>
                            <span className="case-rail-location">{item.incident_location}</span>
                        </>
                    ) : null}
                    {hasTags ? (
                        <span className="case-tags-row">
                            {isCounselor && isUnassigned ? (
                                <span className="case-tag case-tag--unassigned">Chưa nhận</span>
                            ) : null}
                            {isCounselor && isMine ? (
                                <span className="case-tag case-tag--mine">Của bạn</span>
                            ) : null}
                            {isCounselor && otherAssigneeName ? (
                                <span className="case-tag case-tag--assigned">{otherAssigneeName}</span>
                            ) : null}
                            {hasDraft ? (
                                <span className="case-tag case-tag--draft">Bản nháp</span>
                            ) : null}
                            {item.is_witness ? (
                                <span className="case-tag case-tag--witness">Báo giúp bạn</span>
                            ) : null}
                            {item.escalated_to_school ? (
                                <span className="case-tag case-tag--escalated">Đã chuyển về trường</span>
                            ) : null}
                            {item.flagged_unreliable ? (
                                <span className="case-tag case-tag--flagged">Cần xác minh</span>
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
    deletedCaseEvents?: ReadonlyArray<{ caseId: string; seq: number }>;
    queueResetNonce?: number;
    sseResyncNonce?: number;
    activeCaseSyncNonce?: number;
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
    const loadMoreAbortRef = useRef<AbortController | null>(null);
    const prevCasesRef = useRef<CaseItem[]>(cases);
    const extraCasesRef = useRef<CaseItem[]>(extraCases);
    extraCasesRef.current = extraCases;
    const mutatedPriorityIdsRef = useRef<Set<string>>(new Set());
    const pendingLocalUpdatedRef = useRef<Map<string, CaseItem>>(new Map());
    const restartCursorFromPage1Ref = useRef(false);
    const page1TailShiftEpochRef = useRef(0);
    const lastHandledDeletedSeqRef = useRef<number>(
        deletedCaseEvents.reduce((maxSeq, entry) => Math.max(maxSeq, entry.seq), 0),
    );
    const lastHandledQueueResetNonceRef = useRef<number>(queueResetNonce);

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
        const previousHandledSeq = lastHandledDeletedSeqRef.current;
        let nextHandledSeq = previousHandledSeq;
        const deletedIds = new Set<string>();
        for (const eventEntry of deletedCaseEvents) {
            if (eventEntry.seq > previousHandledSeq) {
                deletedIds.add(eventEntry.caseId);
                if (eventEntry.seq > nextHandledSeq) {
                    nextHandledSeq = eventEntry.seq;
                }
            }
        }
        if (deletedIds.size === 0) {
            return;
        }
        lastHandledDeletedSeqRef.current = nextHandledSeq;
        for (const deletedId of deletedIds) {
            mutatedPriorityIdsRef.current.delete(deletedId);
            pendingLocalUpdatedRef.current.delete(deletedId);
        }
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
        loadMoreAbortRef.current?.abort();
        loadMoreAbortRef.current = null;
        mutatedPriorityIdsRef.current.clear();
        pendingLocalUpdatedRef.current.clear();
        restartCursorFromPage1Ref.current = false;
        setExtraCases((prev) => (prev.length === 0 ? prev : []));
        setExtraExhausted(false);
        setLoadingMoreCases(false);
        setLoadMoreError(null);
    }, [queueResetNonce]);

    useEffect(() => {
        loadMoreAbortRef.current?.abort();
        loadMoreAbortRef.current = null;
        mutatedPriorityIdsRef.current.clear();
        pendingLocalUpdatedRef.current.clear();
        restartCursorFromPage1Ref.current = false;
        setExtraCases([]);
        setExtraExhausted(false);
        setLoadingMoreCases(false);
        setLoadMoreError(null);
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
        }
    }, [cases.length]);

    useEffect(() => {
        return () => {
            loadMoreAbortRef.current?.abort();
        };
    }, []);

    const handleLoadMoreCases = useCallback(async () => {
        if (!isCounselor || loadingMoreCases || extraExhausted) {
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
        let afterId: string | undefined;
        for (let index = primaryPool.length - 1; index >= 0; index -= 1) {
            const candidate = primaryPool[index];
            if (!mutatedIds.has(candidate.id)) {
                afterId = candidate.id;
                break;
            }
        }
        if (!afterId) {
            for (let index = fallbackPool.length - 1; index >= 0; index -= 1) {
                const candidate = fallbackPool[index];
                if (!mutatedIds.has(candidate.id)) {
                    afterId = candidate.id;
                    break;
                }
            }
        }

        loadMoreAbortRef.current?.abort();
        const controller = new AbortController();
        loadMoreAbortRef.current = controller;
        setLoadingMoreCases(true);
        setLoadMoreError(null);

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
            const currentCases = prevCasesRef.current;
            const currentExtra = extraCasesRef.current;
            if (restartFromPage1) {
                if (page1TailShiftEpochRef.current === shiftEpochAtStart) {
                    restartCursorFromPage1Ref.current = false;
                }
                const page1Ids = new Set<string>();
                for (const item of currentCases) {
                    page1Ids.add(item.id);
                }
                const prevExtraIds = new Set<string>();
                for (const item of currentExtra) {
                    prevExtraIds.add(item.id);
                }
                const freshExtra: CaseItem[] = [];
                const freshExtraIds = new Set<string>();
                let newlyDiscoveredCount = 0;
                for (const item of nextPage) {
                    if (!page1Ids.has(item.id) && !freshExtraIds.has(item.id)) {
                        freshExtraIds.add(item.id);
                        freshExtra.push(item);
                        if (!prevExtraIds.has(item.id)) {
                            newlyDiscoveredCount += 1;
                        }
                    }
                }
                const trailingExtra = currentExtra.filter(
                    (item) => !page1Ids.has(item.id) && !freshExtraIds.has(item.id),
                );
                setExtraCases([...freshExtra, ...trailingExtra]);
                if (
                    !restartCursorFromPage1Ref.current &&
                    (nextPage.length < CASE_PAGE_SIZE ||
                        (newlyDiscoveredCount === 0 && trailingExtra.length === 0))
                ) {
                    setExtraExhausted(true);
                }
            } else {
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
                if (
                    !restartCursorFromPage1Ref.current &&
                    (nextPage.length < CASE_PAGE_SIZE || appended.length === 0)
                ) {
                    setExtraExhausted(true);
                }
            }
        } catch (err) {
            if (controller.signal.aborted || (err instanceof Error && err.name === 'AbortError')) {
                return;
            }
            setLoadMoreError(
                err instanceof ApiError ? err.message : 'Không tải thêm được vụ việc.',
            );
        } finally {
            if (loadMoreAbortRef.current === controller) {
                loadMoreAbortRef.current = null;
                setLoadingMoreCases(false);
            }
        }
    }, [cases, client, extraCases, extraExhausted, isCounselor, loadingMoreCases, selectedSchoolId]);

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
        setDraftCaseIds(new Set());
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

    const [nowMs, setNowMs] = useState<number>(() => Date.now());
    const nowMsRef = useRef(nowMs);
    nowMsRef.current = nowMs;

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
    const queueButtonRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
    const prevActiveCaseIdRef = useRef<string | null>(activeCaseId);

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
        if (previousId && !activeCaseId && isNarrowWorkbenchViewport()) {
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
    const slaTimerKey = useMemo(
        () => computeSlaTickDelayMs(openSlaDueTimes, nowMs),
        [openSlaDueTimes, nowMs],
    );

    useEffect(() => {
        if (slaTimerKey === 0) {
            return;
        }
        const currentNow = Date.now();
        if (currentNow - nowMsRef.current >= SLA_CLOCK_REFRESH_THRESHOLD_MS) {
            nowMsRef.current = currentNow;
            setNowMs(currentNow);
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
                const tickNow = Date.now();
                nowMsRef.current = tickNow;
                setNowMs(tickNow);
                scheduleTick();
            }, delayMs);
        };
        const handleVisibilityChange = () => {
            if (document.hidden) {
                clearTick();
                return;
            }
            const visibleNow = Date.now();
            nowMsRef.current = visibleNow;
            setNowMs(visibleNow);
            scheduleTick();
        };
        document.addEventListener('visibilitychange', handleVisibilityChange);
        scheduleTick();
        return () => {
            clearTick();
            document.removeEventListener('visibilitychange', handleVisibilityChange);
        };
    }, [slaTimerKey]);

    const prevComputedEntriesRef = useRef<Map<string, ComputedCaseEntry>>(new Map());
    const prevQueueSummaryRef = useRef<QueueSummary | null>(null);

    const { entries, nextEntriesMap, quickFilterCounts, queueSummary } = useMemo(() => {
        let urgentSLA = 0;
        const prevMap = prevComputedEntriesRef.current;
        const nextMap = new Map<string, ComputedCaseEntry>();
        const computed: ComputedCaseEntry[] = [];

        for (const base of baseEntries) {
            const sla = formatSLARemainingFromMs(base.slaDueMs, base.item.sla_due_at, base.item.status, nowMs);
            const isUrgentSLA = sla.state === 'overdue' || sla.state === 'warning';
            if (isUrgentSLA) {
                urgentSLA += 1;
            }
            const previous = prevMap.get(base.item.id);
            const entry =
                previous &&
                previous.base === base &&
                previous.isUrgentSLA === isUrgentSLA &&
                previous.sla.label === sla.label &&
                previous.sla.state === sla.state
                    ? previous
                    : {
                        ...base,
                        base,
                        sla,
                        isUrgentSLA,
                    };
            nextMap.set(base.item.id, entry);
            computed.push(entry);
        }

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
            entries: computed,
            nextEntriesMap: nextMap,
            quickFilterCounts: {
                unassigned: unassignedCount,
                assignedToMe: assignedToMeCount,
                urgentSLA,
            },
            queueSummary: summary,
        };
    }, [assignedToMeCount, baseEntries, mergedCases, nowMs, openRedCount, unassignedCount]);

    useEffect(() => {
        prevComputedEntriesRef.current = nextEntriesMap;
        prevQueueSummaryRef.current = queueSummary;
    }, [nextEntriesMap, queueSummary]);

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

    const handleCaseUpdated = useCallback(
        (updated: CaseItem) => {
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
        [onCaseUpdated],
    );

    const handleCaseMessageSent = useCallback(
        (caseId: string, message: CaseMessage) => {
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
        [onCaseMessageSent],
    );

    const handleCaseUpdatedRef = useRef(handleCaseUpdated);
    handleCaseUpdatedRef.current = handleCaseUpdated;

    const mergedCasesById = useMemo(() => {
        const nextMap = new Map<string, CaseItem>();
        for (const item of mergedCases) {
            nextMap.set(item.id, item);
        }
        return nextMap;
    }, [mergedCases]);
    const mergedCasesByIdRef = useRef<Map<string, CaseItem>>(mergedCasesById);
    mergedCasesByIdRef.current = mergedCasesById;

    useEffect(() => {
        if (!activeCaseId) {
            setDetail(null);
            setDetailError(null);
            setDetailLoading(false);
            return;
        }

        let cancelled = false;
        const controller = new AbortController();
        setDetail((prev) => (prev && prev.case.id === activeCaseId ? prev : null));
        setDetailLoading(true);
        setDetailError(null);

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
                setDetail(loaded);
                const existing = mergedCasesByIdRef.current.get(loaded.case.id);
                if (!existing || !areCaseItemsEqual(existing, loaded.case)) {
                    handleCaseUpdatedRef.current(loaded.case);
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
        }

        const shouldReload =
            Boolean(activeCaseId) &&
            ((activeSyncChanged && activeCaseSyncNonce > 0) ||
                (resyncChanged && sseResyncNonce > 0) ||
                (alertChanged && liveAlert?.case_id === activeCaseId));

        if (shouldReload) {
            setDetailReloadNonce((prev) => prev + 1);
        }
    }, [liveAlert, activeCaseSyncNonce, sseResyncNonce, activeCaseId]);

    const handleOpenTopCase = useCallback(
        (caseId: string) => {
            setActiveCaseId(caseId);
        },
        [setActiveCaseId],
    );

    const handleRetryDetail = useCallback(() => {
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
    }, []);

    const filteredEntriesRef = useRef(filteredEntries);
    filteredEntriesRef.current = filteredEntries;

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

            <div className="triage-toolbar" role="region" aria-label="Bộ lọc vụ việc" data-page-enter>
                <div className="triage-filter-inputs">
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

                    <div className="triage-search-wrap" role="search">
                        <Search size={15} className="triage-search-icon" aria-hidden="true" />
                        <input
                            type="search"
                            aria-label="Tìm kiếm vụ việc"
                            className="input triage-search-input"
                            placeholder="Tìm mã vụ, trường, địa điểm…"
                            value={searchQuery}
                            onChange={(event) => setSearchQuery(event.target.value)}
                        />
                        {searchQuery ? (
                            <button
                                type="button"
                                className="triage-search-clear"
                                aria-label="Xóa từ khóa tìm kiếm"
                                onClick={() => setSearchQuery('')}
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
                            {isCounselor && ((!extraExhausted && cases.length >= CASE_PAGE_SIZE) || loadMoreError) ? (
                                <div className="case-rail-cap-note">
                                    {loadMoreError ? (
                                        <p className="case-rail-load-more-error" role="alert">
                                            {loadMoreError}
                                        </p>
                                    ) : null}
                                    <button
                                        type="button"
                                        className="btn btn-xs case-rail-load-more-btn"
                                        disabled={loadingMoreCases}
                                        onClick={() => void handleLoadMoreCases()}
                                    >
                                        {loadingMoreCases ? 'Đang tải thêm…' : 'Tải thêm vụ việc'}
                                    </button>
                                </div>
                            ) : null}
                        </div>
                    ) : (
                        <ul className="case-rail-list" aria-label="Danh sách vụ việc" data-lenis-prevent>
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
                                    onSelect={setActiveCaseId}
                                    onFocusItem={setRovingCaseId}
                                    onKeyDown={handleQueueKeyDown}
                                    onRegisterRef={registerQueueButtonRef}
                                />
                            ))}
                            {isCounselor && ((!extraExhausted && cases.length >= CASE_PAGE_SIZE) || loadMoreError) ? (
                                <li className="case-rail-cap-note">
                                    {loadMoreError ? (
                                        <p className="case-rail-load-more-error" role="alert">
                                            {loadMoreError}
                                        </p>
                                    ) : null}
                                    <button
                                        type="button"
                                        className="btn btn-xs case-rail-load-more-btn"
                                        disabled={loadingMoreCases}
                                        onClick={() => void handleLoadMoreCases()}
                                    >
                                        {loadingMoreCases ? 'Đang tải thêm…' : 'Tải thêm vụ việc'}
                                    </button>
                                </li>
                            ) : !isCounselor && mergedCases.length >= 200 ? (
                                <li className="case-rail-cap-note">
                                    Hiển thị tối đa 200 vụ việc gần nhất. Dùng bộ lọc trường hoặc trạng thái để thu hẹp.
                                </li>
                            ) : null}
                        </ul>
                    )}
                </div>

                <div className="case-detail-column">
                    <CaseDetailPanel
                        user={user}
                        selectedCaseId={activeCaseId}
                        detail={detail}
                        loading={detailLoading}
                        error={detailError}
                        schoolsById={schoolsById}
                        nowMs={nowMs}
                        queueSummary={effectiveQueueSummary}
                        onOpenTopCase={handleOpenTopCase}
                        initialChatDraft={
                            activeCaseId ? (chatDraftsByCaseRef.current.get(activeCaseId) ?? '') : ''
                        }
                        onChatDraftChange={handleChatDraftChange}
                        restorativeSteps={
                            activeCaseId
                                ? (effectiveRestorativeByCase[activeCaseId] ?? EMPTY_RESTORATIVE_STEPS)
                                : EMPTY_RESTORATIVE_STEPS
                        }
                        onToggleRestorativeStep={handleToggleRestorativeStep}
                        onRetry={handleRetryDetail}
                        onBack={handleBackToQueue}
                        onCaseUpdated={handleCaseUpdated}
                        onCaseMessageSent={handleCaseMessageSent}
                        onDetailUpdated={setDetail}
                        client={client}
                    />
                </div>
            </div>
        </section>
    );
});
