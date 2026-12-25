import {
    lazy,
    Suspense,
    useCallback,
    useEffect,
    useLayoutEffect,
    useMemo,
    useRef,
    useState,
    type ReactNode,
} from 'react';
import { ApiError, apiClient } from '../../shared/api/client';
import { applyPollJitter } from '../../shared/api/pollJitter';
import type { SSEConnectionStatus } from '../../shared/api/sse';
import {
    initSoundUnlockListeners,
    isActiveSoundMuted,
    playNotificationSound,
    setActiveSoundMutedState,
    syncActiveSoundPreferences,
} from '../../shared/notifications/sound';
import {
    ensureWebPushSubscribed,
    getWebNotificationPermission,
    showDesktopNotification,
    syncExistingWebPushSubscription,
    type WebPushPermissionState,
} from '../../shared/notifications/webPush';
import {
    readRestorativeStorage,
    writeRestorativeStorage,
} from '../../shared/sessionCleanup';
import { SectionErrorBoundary } from '../errors/AppErrorBoundary';
import { KeBenShieldRunning } from '../../shared/components/KeBenShieldRunning';
import { usePageEntrance } from '../../shared/motion';
import {
    areCaseItemsEqual,
    areCaseListsEqual,
    isWebPortalRole,
    type CaseItem,
    type CaseMessage,
    type CaseSSEEvent,
    type School,
    type UserProfile,
} from '../../shared/types/api';
import type { WorkspaceTab } from './shell/AppShell';

const AppShell = lazy(() =>
    Promise.all([
        import('../../styles/staff-primitives.css'),
        import('./shell/AppShell'),
    ]).then(([, module]) => ({ default: module.AppShell })),
);
const CaseWorkbenchView = lazy(() =>
    import('./cases/CaseWorkbenchView').then((module) => ({ default: module.CaseWorkbenchView })),
);
const AnalyticsView = lazy(() =>
    import('./analytics/AnalyticsView').then((module) => ({ default: module.AnalyticsView })),
);
const AdminSchoolsView = lazy(() =>
    import('./admin/AdminSchoolsView').then((module) => ({ default: module.AdminSchoolsView })),
);
const AdminUsersView = lazy(() =>
    import('./admin/AdminUsersView').then((module) => ({ default: module.AdminUsersView })),
);

const LOADING_FALLBACK = (
    <div className="loading-screen" role="status" aria-live="polite">
        <KeBenShieldRunning size={120} />
        <span className="sr-only">Đang tải…</span>
    </div>
);

const SCHOOL_STAFF_POLL_INTERVAL_MS = 25_000;
const SCHOOL_STAFF_STALE_RETURN_MS = 10_000;
const STAFF_IDLE_LOGOUT_MS = 15 * 60_000;
const STAFF_IDLE_WARNING_MS = 60_000;
const STAFF_HIDDEN_LOGOUT_MS = 5 * 60_000;
const STAFF_IDLE_RESET_THROTTLE_MS = 15_000;
const RECENT_LOCAL_MUTATION_LIMIT = 64;
const DELETED_CASE_EVENT_LIMIT = 64;

interface StaffHistoryState {
    userId?: string;
    staffTab?: WorkspaceTab;
    staffCaseId?: string | null;
}

export interface StaffPortalProps {
    user: UserProfile;
    token: string | null;
    isOffline: boolean;
    loggingOut: boolean;
    themeToggle: ReactNode;
    onUserUpdated: (user: UserProfile) => void;
    onLogout: (notice?: string | null) => Promise<void>;
    onSessionExpired: (notice: string) => void;
}

function resolveAllowedStaffTab(
    tab: WorkspaceTab | undefined,
    role: UserProfile['role'],
): WorkspaceTab {
    if (tab === 'analytics') {
        return 'analytics';
    }
    if (role === 'admin' && (tab === 'schools' || tab === 'users')) {
        return tab;
    }
    return 'cases';
}

function isRedEmergencyEvent(event: CaseSSEEvent): boolean {
    return event.type === 'red_case_created' || event.type === 'red_case_escalated';
}

function buildFallbackSchools(cases: CaseItem[]): School[] {
    const seen = new Set<string>();
    const schools: School[] = [];
    for (const item of cases) {
        if (item.school_id && !seen.has(item.school_id)) {
            seen.add(item.school_id);
            schools.push({
                id: item.school_id,
                name: item.school_id,
                level: '',
                sla_orange_mins: 240,
                sla_yellow_mins: 1440,
                created_at: '',
            });
        }
    }
    return schools.sort((left, right) => left.id.localeCompare(right.id));
}

function WorkspaceTabPane({
    active,
    resetKey,
    isWorkbench = false,
    children,
}: {
    active: boolean;
    resetKey: string;
    isWorkbench?: boolean;
    children: ReactNode;
}) {
    const paneRef = useRef<HTMLDivElement>(null);
    usePageEntrance(active ? resetKey : 'restoring', paneRef);
    return (
        <div
            ref={paneRef}
            className={`workspace-tab-pane${isWorkbench ? ' workspace-tab-pane--workbench' : ''}`}
            hidden={!active}
            inert={!active || undefined}
        >
            <SectionErrorBoundary resetKey={resetKey}>
                <Suspense
                    fallback={
                        <div className="panel-body detail-muted-copy" role="status" aria-live="polite">
                            Đang tải…
                        </div>
                    }
                >
                    {children}
                </Suspense>
            </SectionErrorBoundary>
        </div>
    );
}

export function StaffPortal({
    user,
    token,
    isOffline,
    loggingOut,
    themeToggle,
    onUserUpdated,
    onLogout,
    onSessionExpired,
}: StaffPortalProps) {
    const userId = user.id;
    const userRole = user.role;
    const userSchoolId = user.school_id ?? null;
    const userSoundOff = user.prefs?.notification_sound_off;

    const [activeTab, setActiveTab] = useState<WorkspaceTab>('cases');
    const [mountedTabs, setMountedTabs] = useState<ReadonlySet<WorkspaceTab>>(
        () => new Set<WorkspaceTab>(['cases']),
    );
    const [analyticsRefreshNonce, setAnalyticsRefreshNonce] = useState(0);
    const [schoolsRefreshNonce, setSchoolsRefreshNonce] = useState(0);
    const [usersRefreshNonce, setUsersRefreshNonce] = useState(0);
    const [schools, setSchools] = useState<School[]>([]);
    const [schoolsLoading, setSchoolsLoading] = useState(false);
    const [schoolsError, setSchoolsError] = useState<string | null>(null);
    const [selectedSchoolId, setSelectedSchoolId] = useState(() =>
        user.role === 'admin' && user.school_id ? user.school_id : '',
    );
    const [cases, setCases] = useState<CaseItem[]>([]);
    const [casesLoading, setCasesLoading] = useState(false);
    const [casesError, setCasesError] = useState<string | null>(null);
    const [selectedCaseId, setSelectedCaseId] = useState<string | null>(null);
    const [restorativeByCase, setRestorativeByCase] = useState<
        Record<string, Record<string, boolean>>
    >(() => readRestorativeStorage(user.id));

    const [sseStatus, setSseStatus] = useState<SSEConnectionStatus>('connecting');
    const [sseResyncNonce, setSseResyncNonce] = useState(0);
    const [queueResetNonce, setQueueResetNonce] = useState(0);
    const [deletedCaseEvents, setDeletedCaseEvents] = useState<
        ReadonlyArray<{ caseId: string; sequence: number }>
    >([]);
    const [activeCaseSyncNonce, setActiveCaseSyncNonce] = useState(0);
    const [staffSoundMuted, setStaffSoundMuted] = useState(false);
    const [staffPushPermission, setStaffPushPermission] = useState<WebPushPermissionState>(() =>
        getWebNotificationPermission(),
    );
    const [staffPushSyncFailed, setStaffPushSyncFailed] = useState(false);
    const [idleLogoutWarning, setIdleLogoutWarning] = useState(false);
    const [alertState, setAlertState] = useState<{
        redQueue: CaseSSEEvent[];
        routine: CaseSSEEvent | null;
    }>({ redQueue: [], routine: null });
    const [deletedCaseNotice, setDeletedCaseNotice] = useState<string | null>(null);
    const [unreadCaseIds, setUnreadCaseIds] = useState<ReadonlySet<string>>(() => new Set());

    const liveAlert = alertState.redQueue[0] ?? alertState.routine;
    const extraRedAlertsCount = Math.max(0, alertState.redQueue.length - 1);

    const casesRequestIdRef = useRef(0);
    const casesAbortControllerRef = useRef<AbortController | null>(null);
    const pendingCaseRefreshRef = useRef(false);
    const lastLoadedCasesKeyRef = useRef<string | null>(null);
    const casesDirtyRef = useRef(false);
    const lastCasesFetchedAtRef = useRef(0);
    const casesRef = useRef<CaseItem[]>(cases);
    casesRef.current = cases;
    const recentLocalMutationsRef = useRef<Map<string, string>>(new Map());
    const schoolsRequestIdRef = useRef(0);
    const schoolsAbortControllerRef = useRef<AbortController | null>(null);
    const selectedSchoolIdRef = useRef(selectedSchoolId);
    const selectedCaseIdRef = useRef(selectedCaseId);
    const activeTabRef = useRef(activeTab);
    const mountedRef = useRef(true);
    const activeUserIdRef = useRef<string>(user.id);
    const activeUserRoleRef = useRef<UserProfile['role']>(user.role);
    const alertStateRef = useRef(alertState);
    alertStateRef.current = alertState;
    const isRestoringHistoryRef = useRef(false);
    const soundMuteSequenceRef = useRef(0);
    const extendSessionRef = useRef<(() => void) | null>(null);

    useLayoutEffect(() => {
        selectedSchoolIdRef.current = selectedSchoolId;
    }, [selectedSchoolId]);

    useLayoutEffect(() => {
        selectedCaseIdRef.current = selectedCaseId;
    }, [selectedCaseId]);

    useLayoutEffect(() => {
        activeTabRef.current = activeTab;
    }, [activeTab]);

    useLayoutEffect(() => {
        activeUserIdRef.current = userId;
        activeUserRoleRef.current = userRole;
    }, [userId, userRole]);

    const abortCasesRequest = useCallback(() => {
        casesRequestIdRef.current += 1;
        casesAbortControllerRef.current?.abort();
        casesAbortControllerRef.current = null;
        pendingCaseRefreshRef.current = false;
    }, []);

    const abortSchoolsRequest = useCallback(() => {
        schoolsRequestIdRef.current += 1;
        schoolsAbortControllerRef.current?.abort();
        schoolsAbortControllerRef.current = null;
    }, []);

    useEffect(() => {
        mountedRef.current = true;
        return () => {
            mountedRef.current = false;
            abortCasesRequest();
            lastLoadedCasesKeyRef.current = null;
            abortSchoolsRequest();
        };
    }, [abortCasesRequest, abortSchoolsRequest]);

    const { urgentCount, openQueueCount } = useMemo(() => {
        let urgent = 0;
        let open = 0;
        for (const item of cases) {
            if (item.status !== 'closed') {
                open += 1;
                if (item.lane === 'red') {
                    urgent += 1;
                }
            }
        }
        return { urgentCount: urgent, openQueueCount: open };
    }, [cases]);

    useEffect(() => {
        if ((userRole !== 'counselor' && userRole !== 'school_staff') || staffSoundMuted) {
            return;
        }
        const detachUnlock = initSoundUnlockListeners();
        return () => detachUnlock();
    }, [userId, userRole, staffSoundMuted]);

    useEffect(() => {
        syncActiveSoundPreferences(userId, userSoundOff);
        setStaffSoundMuted(isActiveSoundMuted());
    }, [userId, userSoundOff]);

    useEffect(() => {
        if (userRole !== 'counselor' && userRole !== 'school_staff') {
            return;
        }
        let cancelled = false;
        void syncExistingWebPushSubscription(apiClient).then((synced) => {
            if (!cancelled) {
                setStaffPushPermission(getWebNotificationPermission());
                if (synced) {
                    setStaffPushSyncFailed(false);
                }
            }
        });
        return () => {
            cancelled = true;
        };
    }, [userId, userRole]);

    useEffect(() => {
        if (typeof document === 'undefined') {
            return;
        }
        if (urgentCount > 0) {
            document.title = `(${urgentCount} KHẨN) Kề Bên`;
        } else if (unreadCaseIds.size > 0) {
            document.title = `(${unreadCaseIds.size}) Kề Bên`;
        } else {
            document.title = 'Kề Bên';
        }
        return () => {
            document.title = 'Kề Bên';
        };
    }, [unreadCaseIds.size, urgentCount]);

    useEffect(() => {
        if (typeof window === 'undefined') {
            return;
        }
        const params = new URLSearchParams(window.location.search);
        const caseParam = params.get('case');
        if (caseParam) {
            window.history.replaceState(window.history.state, '', window.location.pathname);
            setActiveTab('cases');
            setSelectedCaseId(caseParam);
        }
        if (!('serviceWorker' in navigator)) {
            return;
        }
        const onMessage = (event: MessageEvent) => {
            const data = event.data as { type?: string; case_id?: string } | null;
            if (!data || data.type !== 'keben-push-navigate' || !data.case_id) {
                return;
            }
            setActiveTab('cases');
            setSelectedCaseId(data.case_id);
        };
        navigator.serviceWorker.addEventListener('message', onMessage);
        return () => {
            navigator.serviceWorker.removeEventListener('message', onMessage);
        };
    }, [userId]);

    useEffect(() => {
        if (typeof window === 'undefined' || typeof window.addEventListener !== 'function') {
            return;
        }
        const handlePopState = (event: PopStateEvent) => {
            const state = event.state as StaffHistoryState | null;
            if (!state || state.userId !== activeUserIdRef.current) {
                return;
            }
            if (state.staffTab || 'staffCaseId' in state) {
                const nextTab = state.staffTab
                    ? resolveAllowedStaffTab(state.staffTab, activeUserRoleRef.current)
                    : activeTabRef.current;
                const nextCaseId =
                    'staffCaseId' in state
                        ? (state.staffCaseId ?? null)
                        : selectedCaseIdRef.current;
                if (nextTab === activeTabRef.current && nextCaseId === selectedCaseIdRef.current) {
                    return;
                }
                isRestoringHistoryRef.current = true;
                if (nextTab !== activeTabRef.current) {
                    setActiveTab(nextTab);
                }
                if (nextCaseId !== selectedCaseIdRef.current) {
                    setSelectedCaseId(nextCaseId);
                }
            }
        };
        window.addEventListener('popstate', handlePopState);
        return () => {
            window.removeEventListener('popstate', handlePopState);
        };
    }, []);

    const loadWorkspaceCases = useCallback(async function loadCases(
        mode: 'replace' | 'queue' = 'replace',
    ): Promise<{ changed: boolean; activeCaseChanged: boolean } | undefined> {
        if (mode === 'queue' && casesAbortControllerRef.current) {
            pendingCaseRefreshRef.current = true;
            return undefined;
        }
        pendingCaseRefreshRef.current = false;
        const requestId = casesRequestIdRef.current + 1;
        casesRequestIdRef.current = requestId;
        casesAbortControllerRef.current?.abort();
        const controller = new AbortController();
        casesAbortControllerRef.current = controller;

        setCasesLoading(true);
        setCasesError(null);

        const requestKey = `${userId}:${selectedSchoolId}`;

        try {
            const items =
                userRole === 'counselor'
                    ? await apiClient.listCounselorCases(
                        { school_id: selectedSchoolId },
                        controller.signal,
                    )
                    : await apiClient.listSchoolCases(
                        controller.signal,
                        userRole === 'admin' && !userSchoolId ? selectedSchoolId : undefined,
                    );
            if (controller.signal.aborted || casesRequestIdRef.current !== requestId) {
                return undefined;
            }
            const previousCases = casesRef.current;
            const changed = !areCaseListsEqual(previousCases, items);
            const activeId = selectedCaseIdRef.current;
            const previousActiveCase = activeId
                ? previousCases.find((item) => item.id === activeId)
                : undefined;
            const nextActiveCase = activeId
                ? items.find((item) => item.id === activeId)
                : undefined;
            const activeCaseChanged =
                Boolean(activeId) &&
                (!previousActiveCase ||
                    !nextActiveCase ||
                    !areCaseItemsEqual(previousActiveCase, nextActiveCase));
            lastLoadedCasesKeyRef.current = requestKey;
            lastCasesFetchedAtRef.current = Date.now();
            casesDirtyRef.current = false;
            if (changed) {
                casesRef.current = items;
            }
            setCases((prev) => (areCaseListsEqual(prev, items) ? prev : items));

            if ((userRole === 'counselor' || (userRole === 'admin' && !userSchoolId)) && !selectedSchoolId) {
                setSchools((prev) => (prev.length > 0 ? prev : buildFallbackSchools(items)));
            }
            return { changed, activeCaseChanged };
        } catch (error) {
            if (controller.signal.aborted || casesRequestIdRef.current !== requestId) {
                return undefined;
            }
            if (error instanceof ApiError) {
                setCasesError(error.message);
            } else {
                setCasesError('Không tải được danh sách vụ việc.');
            }
            return undefined;
        } finally {
            if (!controller.signal.aborted && casesRequestIdRef.current === requestId) {
                casesAbortControllerRef.current = null;
                if (pendingCaseRefreshRef.current) {
                    void loadWorkspaceCasesRef.current('queue');
                } else {
                    setCasesLoading(false);
                }
            }
        }
    }, [userId, userRole, userSchoolId, selectedSchoolId]);

    const loadWorkspaceCasesRef = useRef(loadWorkspaceCases);
    useLayoutEffect(() => {
        loadWorkspaceCasesRef.current = loadWorkspaceCases;
    }, [loadWorkspaceCases]);

    const loadSchoolsList = useCallback(async () => {
        if (userRole !== 'counselor' && userRole !== 'admin') {
            return;
        }
        const requestId = schoolsRequestIdRef.current + 1;
        schoolsRequestIdRef.current = requestId;
        schoolsAbortControllerRef.current?.abort();
        const controller = new AbortController();
        schoolsAbortControllerRef.current = controller;

        setSchoolsLoading(true);
        setSchoolsError(null);
        try {
            const loadedSchools =
                userRole === 'admin'
                    ? await apiClient.listAdminSchools(controller.signal)
                    : await apiClient.listCounselorSchools(controller.signal);
            if (controller.signal.aborted || schoolsRequestIdRef.current !== requestId) {
                return;
            }
            setSchools(loadedSchools);
        } catch (error) {
            if (
                controller.signal.aborted ||
                schoolsRequestIdRef.current !== requestId ||
                (error instanceof Error && error.name === 'AbortError')
            ) {
                return;
            }
            setSchoolsError(
                error instanceof ApiError
                    ? error.message
                    : 'Không tải được danh sách trường học.',
            );
        } finally {
            if (!controller.signal.aborted && schoolsRequestIdRef.current === requestId) {
                schoolsAbortControllerRef.current = null;
                setSchoolsLoading(false);
            }
        }
    }, [userRole]);

    useEffect(() => {
        if (userRole !== 'counselor' && userRole !== 'admin') {
            abortSchoolsRequest();
            setSchools([]);
            setSchoolsLoading(false);
            setSchoolsError(null);
            return;
        }

        void loadSchoolsList();
        return () => {
            abortSchoolsRequest();
        };
    }, [userId, userRole, loadSchoolsList, abortSchoolsRequest]);

    const handleSchoolCreated = useCallback(
        (created: School) => {
            if (
                !mountedRef.current ||
                activeUserIdRef.current !== userId ||
                activeUserRoleRef.current !== 'admin' ||
                !apiClient.getToken()
            ) {
                return;
            }
            setSchools((prev) =>
                [...prev.filter((item) => item.id !== created.id), created].sort(
                    (left, right) =>
                        left.name.localeCompare(right.name, 'vi') || left.id.localeCompare(right.id),
                ),
            );
        },
        [userId],
    );

    const handleSchoolUpdated = useCallback(
        (updated: School) => {
            if (
                !mountedRef.current ||
                activeUserIdRef.current !== userId ||
                activeUserRoleRef.current !== 'admin' ||
                !apiClient.getToken()
            ) {
                return;
            }
            setSchools((prev) =>
                prev
                    .map((item) => (item.id === updated.id ? updated : item))
                    .sort(
                        (left, right) =>
                            left.name.localeCompare(right.name, 'vi') || left.id.localeCompare(right.id),
                    ),
            );
        },
        [userId],
    );

    useEffect(() => {
        if (activeTab !== 'cases') {
            return;
        }
        const currentKey = `${userId}:${selectedSchoolId}`;
        const isStaleSchoolStaffReturn =
            userRole === 'school_staff' &&
            lastCasesFetchedAtRef.current > 0 &&
            Date.now() - lastCasesFetchedAtRef.current > SCHOOL_STAFF_STALE_RETURN_MS;
        if (
            lastLoadedCasesKeyRef.current === currentKey &&
            !casesDirtyRef.current &&
            !isStaleSchoolStaffReturn
        ) {
            return;
        }
        casesDirtyRef.current = false;
        void loadWorkspaceCases();
    }, [userId, userRole, activeTab, selectedSchoolId, loadWorkspaceCases]);

    useEffect(() => {
        if ((userRole !== 'counselor' && userRole !== 'school_staff') || !token) {
            return;
        }

        const ownerId = userId;
        let hasConnectedOnce = false;
        let sawDisruption = false;
        let disposed = false;
        let queueRefreshTimer: number | null = null;

        const scheduleQueueRefresh = () => {
            if (disposed) {
                return;
            }
            if (activeTabRef.current !== 'cases') {
                casesDirtyRef.current = true;
                return;
            }
            if (queueRefreshTimer !== null) {
                return;
            }
            queueRefreshTimer = window.setTimeout(() => {
                queueRefreshTimer = null;
                if (disposed) {
                    return;
                }
                if (activeTabRef.current !== 'cases') {
                    casesDirtyRef.current = true;
                    return;
                }
                void loadWorkspaceCasesRef.current('queue');
            }, 250);
        };

        let disconnect: (() => void) | null = null;
        const onCaseEvent = (event: CaseSSEEvent) => {
            if (disposed) {
                return;
            }
            if (event.type === 'resync') {
                scheduleQueueRefresh();
                setSseResyncNonce((prev) => prev + 1);
                setQueueResetNonce((prev) => prev + 1);
                setAnalyticsRefreshNonce((prev) => prev + 1);
                return;
            }
            if (event.type === 'case_deleted') {
                if (event.case_id) {
                    setDeletedCaseEvents((prev) => {
                        const nextSequence = (prev[prev.length - 1]?.sequence ?? 0) + 1;
                        return [
                            ...prev.slice(-(DELETED_CASE_EVENT_LIMIT - 1)),
                            { caseId: event.case_id, sequence: nextSequence },
                        ];
                    });
                }
                setAlertState((current) => ({
                    redQueue: current.redQueue.filter((item) => item.case_id !== event.case_id),
                    routine: current.routine?.case_id === event.case_id ? null : current.routine,
                }));
                setUnreadCaseIds((current) => {
                    if (!current.has(event.case_id)) {
                        return current;
                    }
                    const next = new Set(current);
                    next.delete(event.case_id);
                    return next;
                });
                if (selectedCaseIdRef.current === event.case_id) {
                    setSelectedCaseId(null);
                    setDeletedCaseNotice(
                        event.case_code
                            ? `Hồ sơ ${event.case_code} đã bị xóa.`
                            : 'Hồ sơ đang xem đã bị xóa.',
                    );
                }
                setRestorativeByCase((prev) => {
                    if (!(event.case_id in prev)) {
                        return prev;
                    }
                    const next = { ...prev };
                    delete next[event.case_id];
                    writeRestorativeStorage(activeUserIdRef.current, next);
                    return next;
                });
                setAnalyticsRefreshNonce((prev) => prev + 1);
                scheduleQueueRefresh();
                return;
            }

            const localCase = casesRef.current.find((item) => item.id === event.case_id);
            const isKnownCaseUpdateEcho =
                event.type === 'case_updated' &&
                Boolean(event.created_at) &&
                (localCase?.updated_at === event.created_at ||
                    recentLocalMutationsRef.current.get(`${event.case_id}:updated`) ===
                        event.created_at);
            const isKnownMessageEcho =
                event.type === 'case_message' &&
                event.sender_role === userRole &&
                Boolean(event.created_at) &&
                recentLocalMutationsRef.current.get(`${event.case_id}:message`) ===
                    event.created_at;
            const isSelfEcho = isKnownCaseUpdateEcho || isKnownMessageEcho;

            if (isRedEmergencyEvent(event)) {
                setAlertState((current) => ({
                    ...current,
                    redQueue: [
                        event,
                        ...current.redQueue.filter((item) => item.case_id !== event.case_id),
                    ],
                }));
                playNotificationSound('urgent');
                if (typeof document !== 'undefined' && document.visibilityState !== 'visible') {
                    const codeLabel = event.case_code ? ` ${event.case_code}` : '';
                    showDesktopNotification(`Vụ việc khẩn${codeLabel}`, {
                        body: 'Cần tiếp nhận và xử lý ngay.',
                        tag: `keben-red-${event.case_id}`,
                        requireInteraction: true,
                        onClick: () => {
                            if (!mountedRef.current || activeUserIdRef.current !== ownerId) {
                                return;
                            }
                            if (event.case_id) {
                                handleOpenLiveAlertRef.current(event.case_id, event.school_id);
                            }
                        },
                    });
                }
            } else {
                const isVisibleTab =
                    typeof document === 'undefined' || document.visibilityState === 'visible';
                const isViewingSameCase =
                    isVisibleTab &&
                    activeTabRef.current === 'cases' &&
                    selectedCaseIdRef.current === event.case_id;
                const isSelfNoise =
                    isSelfEcho ||
                    (isViewingSameCase &&
                        (event.type === 'case_updated' ||
                            (event.type === 'case_message' && event.sender_role !== 'student')));
                if (!isSelfNoise) {
                    setAlertState((current) => ({
                        ...current,
                        routine: event,
                    }));
                }
                if (event.type === 'case_message' && event.sender_role === 'student' && !isViewingSameCase) {
                    playNotificationSound('notify');
                    if (!isVisibleTab && event.case_id) {
                        const codeLabel = event.case_code ? `Hồ sơ ${event.case_code}` : 'Hồ sơ mới';
                        showDesktopNotification(codeLabel, {
                            body: 'Học sinh vừa gửi tin nhắn mới.',
                            tag: `keben-case-${event.case_id}`,
                            onClick: () => {
                                if (!mountedRef.current || activeUserIdRef.current !== ownerId) {
                                    return;
                                }
                                handleOpenLiveAlertRef.current(event.case_id, event.school_id);
                            },
                        });
                    }
                }
            }
            if (
                event.type === 'case_message' &&
                event.sender_role === 'student' &&
                event.case_id !== selectedCaseIdRef.current
            ) {
                setUnreadCaseIds((current) => {
                    if (current.has(event.case_id)) {
                        return current;
                    }
                    const next = new Set(current);
                    next.add(event.case_id);
                    return next;
                });
            }
            if (isSelfEcho) {
                return;
            }
            if (event.type !== 'case_message') {
                setAnalyticsRefreshNonce((prev) => prev + 1);
            }
            if (selectedCaseIdRef.current && event.case_id === selectedCaseIdRef.current) {
                setActiveCaseSyncNonce((prev) => prev + 1);
            }
            scheduleQueueRefresh();
        };
        const onStatusChange = (status: SSEConnectionStatus, reason?: string) => {
            if (disposed) {
                return;
            }
            setSseStatus(status);
            if (status === 'reconnecting' || status === 'disconnected') {
                sawDisruption = true;
            } else if (status === 'connected') {
                if (hasConnectedOnce || sawDisruption) {
                    scheduleQueueRefresh();
                    setSseResyncNonce((prev) => prev + 1);
                    setQueueResetNonce((prev) => prev + 1);
                    setAnalyticsRefreshNonce((prev) => prev + 1);
                }
                hasConnectedOnce = true;
                sawDisruption = false;
            } else if (status === 'unauthorized') {
                onSessionExpired(
                    reason === 'account_disabled'
                        ? 'Tài khoản đã bị khóa.'
                        : 'Phiên hết hạn. Đăng nhập lại.',
                );
            }
        };
        void import('../../shared/api/sse')
            .then(({ connectCounselorEvents, connectSchoolCaseEvents }) => {
                if (disposed) {
                    return;
                }
                const connector =
                    userRole === 'school_staff' ? connectSchoolCaseEvents : connectCounselorEvents;
                disconnect = connector(token, onCaseEvent, onStatusChange, {
                    hiddenSuspendDelayMs: 0,
                });
            })
            .catch(() => {
                if (!disposed) {
                    setSseStatus('disconnected');
                }
            });

        return () => {
            disposed = true;
            if (queueRefreshTimer !== null) {
                window.clearTimeout(queueRefreshTimer);
                queueRefreshTimer = null;
            }
            disconnect?.();
        };
    }, [userId, userRole, token, onSessionExpired]);

    useEffect(() => {
        if (
            userRole !== 'school_staff' ||
            activeTab !== 'cases' ||
            isOffline ||
            sseStatus === 'connected'
        ) {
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

        const runPoll = () => {
            if (
                cancelled ||
                document.visibilityState !== 'visible' ||
                activeTabRef.current !== 'cases'
            ) {
                return;
            }
            void loadWorkspaceCasesRef.current('queue')
                .then((result) => {
                    if (!cancelled && result?.activeCaseChanged && selectedCaseIdRef.current) {
                        setActiveCaseSyncNonce((prev) => prev + 1);
                    }
                })
                .finally(() => {
                    if (!cancelled) {
                        scheduleNextPoll();
                    }
                });
        };

        const scheduleNextPoll = () => {
            clearTimer();
            if (
                cancelled ||
                document.visibilityState !== 'visible' ||
                activeTabRef.current !== 'cases'
            ) {
                return;
            }
            timerId = window.setTimeout(() => {
                timerId = null;
                runPoll();
            }, applyPollJitter(SCHOOL_STAFF_POLL_INTERVAL_MS));
        };

        const handleVisibilityChange = () => {
            if (cancelled) {
                return;
            }
            if (document.visibilityState !== 'visible') {
                clearTimer();
                return;
            }
            if (
                activeTabRef.current === 'cases' &&
                lastCasesFetchedAtRef.current > 0 &&
                Date.now() - lastCasesFetchedAtRef.current > SCHOOL_STAFF_STALE_RETURN_MS
            ) {
                clearTimer();
                runPoll();
                return;
            }
            scheduleNextPoll();
        };

        document.addEventListener('visibilitychange', handleVisibilityChange);
        scheduleNextPoll();
        return () => {
            cancelled = true;
            clearTimer();
            document.removeEventListener('visibilitychange', handleVisibilityChange);
        };
    }, [userRole, activeTab, isOffline, sseStatus]);

    useEffect(() => {
        const allowedTab = resolveAllowedStaffTab(activeTab, userRole);
        setMountedTabs((prev) => {
            if (prev.has(allowedTab)) {
                return prev;
            }
            const next = new Set(prev);
            next.add(allowedTab);
            return next;
        });
    }, [activeTab, userRole]);

    useEffect(() => {
        if (typeof window === 'undefined') {
            return;
        }
        if (isRestoringHistoryRef.current) {
            isRestoringHistoryRef.current = false;
            return;
        }
        const currentState = window.history.state as StaffHistoryState | null;
        if (
            currentState?.userId === userId &&
            currentState.staffTab === activeTab &&
            (currentState.staffCaseId ?? null) === selectedCaseId
        ) {
            return;
        }
        if (window.location.pathname === '/') {
            const nextState: StaffHistoryState = {
                userId,
                staffTab: activeTab,
                staffCaseId: selectedCaseId,
            };
            const isSameUserStaffState =
                currentState?.userId === userId &&
                Boolean(currentState.staffTab || 'staffCaseId' in currentState);
            if (!isSameUserStaffState) {
                window.history.replaceState(nextState, '', window.location.href);
            } else {
                window.history.pushState(nextState, '', window.location.href);
            }
        }
    }, [userId, activeTab, selectedCaseId]);

    useEffect(() => {
        if (!isWebPortalRole(userRole) || typeof window === 'undefined') {
            return;
        }
        let idleTimer: number | null = null;
        let warningTimer: number | null = null;
        let hiddenTimer: number | null = null;
        let lastActivityAt = Date.now();
        let hiddenSinceAt: number | null =
            document.visibilityState === 'hidden' ? Date.now() : null;
        let lastIdleResetAt = Date.now();
        let triggered = false;

        const clearIdleTimers = () => {
            if (idleTimer !== null) {
                window.clearTimeout(idleTimer);
                idleTimer = null;
            }
            if (warningTimer !== null) {
                window.clearTimeout(warningTimer);
                warningTimer = null;
            }
        };

        const clearHiddenTimer = () => {
            if (hiddenTimer !== null) {
                window.clearTimeout(hiddenTimer);
                hiddenTimer = null;
            }
        };

        const clearTimers = () => {
            clearIdleTimers();
            clearHiddenTimer();
        };

        const triggerAutoLogout = () => {
            if (triggered) {
                return;
            }
            triggered = true;
            clearTimers();
            setIdleLogoutWarning(false);
            void onLogout(
                'Phiên làm việc đã tự động đăng xuất do không hoạt động để bảo vệ dữ liệu học sinh.',
            );
        };

        const scheduleIdleTimer = (now: number) => {
            clearIdleTimers();
            const remaining = Math.max(0, STAFF_IDLE_LOGOUT_MS - (now - lastActivityAt));
            if (remaining === 0) {
                triggerAutoLogout();
                return;
            }
            lastIdleResetAt = now;
            if (remaining <= STAFF_IDLE_WARNING_MS) {
                setIdleLogoutWarning(true);
            } else {
                setIdleLogoutWarning(false);
                warningTimer = window.setTimeout(() => {
                    warningTimer = null;
                    if (triggered) {
                        return;
                    }
                    const warnNow = Date.now();
                    const warnRemaining = STAFF_IDLE_LOGOUT_MS - (warnNow - lastActivityAt);
                    if (warnRemaining <= STAFF_IDLE_WARNING_MS && warnRemaining > 0) {
                        setIdleLogoutWarning(true);
                    } else if (warnRemaining > STAFF_IDLE_WARNING_MS) {
                        scheduleIdleTimer(warnNow);
                    }
                }, remaining - STAFF_IDLE_WARNING_MS);
            }
            idleTimer = window.setTimeout(() => {
                idleTimer = null;
                if (triggered) {
                    return;
                }
                const fireNow = Date.now();
                if (fireNow - lastActivityAt >= STAFF_IDLE_LOGOUT_MS) {
                    triggerAutoLogout();
                    return;
                }
                scheduleIdleTimer(fireNow);
            }, remaining);
        };

        const scheduleHiddenTimer = (now: number) => {
            clearHiddenTimer();
            if (hiddenSinceAt === null) {
                hiddenSinceAt = now;
            }
            const remaining = Math.max(0, STAFF_HIDDEN_LOGOUT_MS - (now - hiddenSinceAt));
            if (remaining === 0) {
                triggerAutoLogout();
                return;
            }
            hiddenTimer = window.setTimeout(() => {
                hiddenTimer = null;
                if (triggered) {
                    return;
                }
                const fireNow = Date.now();
                if (hiddenSinceAt !== null && fireNow - hiddenSinceAt >= STAFF_HIDDEN_LOGOUT_MS) {
                    triggerAutoLogout();
                    return;
                }
                if (document.visibilityState === 'hidden' && hiddenSinceAt !== null) {
                    scheduleHiddenTimer(fireNow);
                }
            }, remaining);
        };

        const checkWallClockExpiry = () => {
            const now = Date.now();
            if (hiddenSinceAt !== null && now - hiddenSinceAt >= STAFF_HIDDEN_LOGOUT_MS) {
                triggerAutoLogout();
                return true;
            }
            if (now - lastActivityAt >= STAFF_IDLE_LOGOUT_MS) {
                triggerAutoLogout();
                return true;
            }
            scheduleIdleTimer(now);
            return false;
        };

        const handleActivity = () => {
            const now = Date.now();
            if (now - lastActivityAt >= STAFF_IDLE_LOGOUT_MS) {
                triggerAutoLogout();
                return;
            }
            lastActivityAt = now;
            setIdleLogoutWarning((prev) => (prev ? false : prev));
            if (now - lastIdleResetAt >= STAFF_IDLE_RESET_THROTTLE_MS || idleTimer === null) {
                scheduleIdleTimer(now);
            }
        };

        extendSessionRef.current = () => {
            const now = Date.now();
            if (now - lastActivityAt >= STAFF_IDLE_LOGOUT_MS) {
                triggerAutoLogout();
                return;
            }
            lastActivityAt = now;
            scheduleIdleTimer(now);
        };

        const handleVisibility = () => {
            if (document.visibilityState === 'hidden') {
                const now = Date.now();
                hiddenSinceAt = now;
                scheduleHiddenTimer(now);
                return;
            }
            clearHiddenTimer();
            if (checkWallClockExpiry()) {
                return;
            }
            hiddenSinceAt = null;
        };

        const handleFocus = () => {
            checkWallClockExpiry();
        };

        scheduleIdleTimer(lastActivityAt);
        if (hiddenSinceAt !== null) {
            scheduleHiddenTimer(hiddenSinceAt);
        }

        document.addEventListener('visibilitychange', handleVisibility);
        window.addEventListener('focus', handleFocus);
        window.addEventListener('pointerdown', handleActivity, { capture: true, passive: true });
        window.addEventListener('keydown', handleActivity, { capture: true });
        window.addEventListener('wheel', handleActivity, { capture: true, passive: true });
        window.addEventListener('scroll', handleActivity, { capture: true, passive: true });
        window.addEventListener('input', handleActivity, { capture: true, passive: true });

        return () => {
            extendSessionRef.current = null;
            clearTimers();
            setIdleLogoutWarning(false);
            document.removeEventListener('visibilitychange', handleVisibility);
            window.removeEventListener('focus', handleFocus);
            window.removeEventListener('pointerdown', handleActivity, { capture: true });
            window.removeEventListener('keydown', handleActivity, { capture: true });
            window.removeEventListener('wheel', handleActivity, { capture: true });
            window.removeEventListener('scroll', handleActivity, { capture: true });
            window.removeEventListener('input', handleActivity, { capture: true });
        };
    }, [onLogout, userId, userRole]);

    const handleExtendSession = useCallback(() => {
        extendSessionRef.current?.();
    }, []);

    const handleRefreshQueue = useCallback(() => {
        setQueueResetNonce((prev) => prev + 1);
        void loadWorkspaceCases();
        if (selectedCaseIdRef.current) {
            setActiveCaseSyncNonce((prev) => prev + 1);
        }
    }, [loadWorkspaceCases]);

    const handleRefreshActiveTab = useCallback(() => {
        if (activeTab === 'cases') {
            handleRefreshQueue();
            return;
        }
        if (activeTab === 'analytics') {
            setAnalyticsRefreshNonce((prev) => prev + 1);
            return;
        }
        if (activeTab === 'schools') {
            void loadSchoolsList();
            setSchoolsRefreshNonce((prev) => prev + 1);
            return;
        }
        if (activeTab === 'users') {
            void loadSchoolsList();
            setUsersRefreshNonce((prev) => prev + 1);
        }
    }, [activeTab, handleRefreshQueue, loadSchoolsList]);

    const recordLocalMutation = useCallback((key: string, timestamp: string) => {
        if (!timestamp) {
            return;
        }
        const cache = recentLocalMutationsRef.current;
        if (cache.has(key)) {
            cache.delete(key);
        } else if (cache.size >= RECENT_LOCAL_MUTATION_LIMIT) {
            const oldestKey = cache.keys().next().value;
            if (oldestKey !== undefined) {
                cache.delete(oldestKey);
            }
        }
        cache.set(key, timestamp);
    }, []);

    const handleDismissLiveAlert = useCallback(() => {
        setAlertState((current) => {
            if (current.redQueue.length > 0) {
                return {
                    ...current,
                    redQueue: current.redQueue.slice(1),
                };
            }
            if (current.routine !== null) {
                return {
                    ...current,
                    routine: null,
                };
            }
            return current;
        });
    }, []);

    const handleSelectCase = useCallback((caseId: string | null) => {
        setSelectedCaseId(caseId);
        setDeletedCaseNotice(null);
        if (caseId) {
            setUnreadCaseIds((current) => {
                if (!current.has(caseId)) {
                    return current;
                }
                const next = new Set(current);
                next.delete(caseId);
                return next;
            });
        }
    }, []);

    const handleDismissDeletedCaseNotice = useCallback(() => {
        setDeletedCaseNotice(null);
    }, []);

    const handleRefreshSchools = useCallback(() => {
        void loadSchoolsList();
    }, [loadSchoolsList]);

    const handleSelectSchool = useCallback(
        (nextSchoolId: string) => {
            if (nextSchoolId === selectedSchoolIdRef.current) {
                return;
            }
            abortCasesRequest();
            lastLoadedCasesKeyRef.current = null;
            casesDirtyRef.current = false;
            lastCasesFetchedAtRef.current = 0;
            setSelectedSchoolId(nextSchoolId);
            setSelectedCaseId(null);
            setCases([]);
            setCasesLoading(false);
            setCasesError(null);
        },
        [abortCasesRequest],
    );

    const handleCaseUpdated = useCallback(
        (updated: CaseItem) => {
            if (
                !mountedRef.current ||
                activeUserIdRef.current !== userId ||
                !apiClient.getToken()
            ) {
                return;
            }
            recordLocalMutation(`${updated.id}:updated`, updated.updated_at);
            setAnalyticsRefreshNonce((prev) => prev + 1);
            setCases((prev) => {
                const activeSchool = selectedSchoolIdRef.current;
                if (activeSchool && updated.school_id !== activeSchool) {
                    return prev;
                }
                const exists = prev.some((item) => item.id === updated.id);
                return exists
                    ? prev.map((item) => (item.id === updated.id ? updated : item))
                    : [updated, ...prev];
            });
        },
        [recordLocalMutation, userId],
    );

    const handleCaseMessageSent = useCallback(
        (caseId: string, message: CaseMessage) => {
            if (
                !mountedRef.current ||
                activeUserIdRef.current !== userId ||
                !apiClient.getToken()
            ) {
                return;
            }
            recordLocalMutation(`${caseId}:message`, message.created_at);
            if (!message.created_at) {
                return;
            }
            setCases((prev) => {
                let changed = false;
                const next = prev.map((item) => {
                    if (item.id === caseId && item.updated_at !== message.created_at) {
                        changed = true;
                        return { ...item, updated_at: message.created_at };
                    }
                    return item;
                });
                return changed ? next : prev;
            });
        },
        [recordLocalMutation, userId],
    );

    const handleToggleRestorativeStep = useCallback((caseId: string, stepId: string) => {
        setRestorativeByCase((prev) => {
            const currentCaseSteps = prev[caseId] ?? {};
            const next = {
                ...prev,
                [caseId]: {
                    ...currentCaseSteps,
                    [stepId]: !currentCaseSteps[stepId],
                },
            };
            writeRestorativeStorage(activeUserIdRef.current, next);
            return next;
        });
    }, []);

    const handleOpenLiveAlert = useCallback(
        (caseId: string, eventSchoolId?: string) => {
            const currentAlerts = alertStateRef.current;
            const matchedAlert =
                currentAlerts.redQueue.find((item) => item.case_id === caseId) ??
                (currentAlerts.routine?.case_id === caseId ? currentAlerts.routine : null);
            const targetSchoolId = matchedAlert?.school_id || eventSchoolId || '';
            const activeSchool = selectedSchoolIdRef.current;
            if (targetSchoolId && activeSchool && targetSchoolId !== activeSchool) {
                abortCasesRequest();
                lastLoadedCasesKeyRef.current = null;
                casesDirtyRef.current = false;
                lastCasesFetchedAtRef.current = 0;
                setSelectedSchoolId(targetSchoolId);
                setCases([]);
                setCasesLoading(false);
                setCasesError(null);
            }
            setAlertState((current) => ({
                redQueue: current.redQueue.filter((item) => item.case_id !== caseId),
                routine: current.routine?.case_id === caseId ? null : current.routine,
            }));
            setActiveTab('cases');
            handleSelectCase(caseId);
        },
        [abortCasesRequest, handleSelectCase],
    );

    const handleOpenLiveAlertRef = useRef(handleOpenLiveAlert);
    handleOpenLiveAlertRef.current = handleOpenLiveAlert;

    const handleToggleStaffSoundMute = useCallback(() => {
        const requestUserId = userId;
        const requestToken = apiClient.getToken();
        const toggleSequence = soundMuteSequenceRef.current + 1;
        soundMuteSequenceRef.current = toggleSequence;
        const nextMuted = !isActiveSoundMuted();
        setActiveSoundMutedState(requestUserId, nextMuted);
        setStaffSoundMuted(nextMuted);
        if (!nextMuted) {
            playNotificationSound('pop', { force: true });
        }
        void apiClient.updatePreferences({ notification_sound_off: nextMuted }).then(
            (updated) => {
                const currentToken = apiClient.getToken();
                if (
                    mountedRef.current &&
                    soundMuteSequenceRef.current === toggleSequence &&
                    activeUserIdRef.current === requestUserId &&
                    currentToken &&
                    (!requestToken || currentToken === requestToken)
                ) {
                    onUserUpdated(updated);
                }
            },
            () => {},
        );
    }, [onUserUpdated, userId]);

    const handleEnableStaffPush = useCallback(() => {
        void ensureWebPushSubscribed(apiClient).then((res) => {
            if (!mountedRef.current) {
                return;
            }
            setStaffPushPermission(res.permission);
            setStaffPushSyncFailed(res.permission === 'granted' && !res.ok);
        });
    }, []);

    const handleDirectLogout = useCallback(() => {
        void onLogout(null);
    }, [onLogout]);

    const resolvedActiveTab = resolveAllowedStaffTab(activeTab, user.role);

    return (
        <SectionErrorBoundary resetKey={user.id} label="khung làm việc">
            <Suspense fallback={LOADING_FALLBACK}>
                <AppShell
                    user={user}
                    activeTab={resolvedActiveTab}
                    onTabChange={setActiveTab}
                    schools={schools}
                    selectedSchoolId={selectedSchoolId}
                    onSelectSchool={handleSelectSchool}
                    sseStatus={sseStatus}
                    isOffline={isOffline}
                    onRefresh={handleRefreshActiveTab}
                    onRefreshQueue={handleRefreshQueue}
                    queueCount={openQueueCount}
                    urgentCount={urgentCount}
                    liveAlert={liveAlert}
                    extraRedAlertsCount={extraRedAlertsCount}
                    deletedCaseNotice={deletedCaseNotice}
                    onDismissDeletedCaseNotice={handleDismissDeletedCaseNotice}
                    idleLogoutWarning={idleLogoutWarning}
                    onExtendSession={handleExtendSession}
                    schoolsError={schoolsError}
                    onRetrySchools={handleRefreshSchools}
                    onOpenLiveAlert={handleOpenLiveAlert}
                    onDismissLiveAlert={handleDismissLiveAlert}
                    onLogout={handleDirectLogout}
                    loggingOut={loggingOut}
                    isSoundMuted={staffSoundMuted}
                    onToggleSoundMute={
                        user.role === 'counselor' || user.role === 'school_staff'
                            ? handleToggleStaffSoundMute
                            : undefined
                    }
                    pushPermission={
                        user.role === 'counselor' || user.role === 'school_staff'
                            ? staffPushPermission
                            : 'unsupported'
                    }
                    pushSyncFailed={
                        (user.role === 'counselor' || user.role === 'school_staff') &&
                        staffPushSyncFailed
                    }
                    onEnablePush={
                        user.role === 'counselor' || user.role === 'school_staff'
                            ? handleEnableStaffPush
                            : undefined
                    }
                    themeToggle={themeToggle}
                >
                    <WorkspaceTabPane
                        active={resolvedActiveTab === 'cases'}
                        resetKey={`cases:${selectedSchoolId}`}
                        isWorkbench
                    >
                        <CaseWorkbenchView
                            user={user}
                            cases={cases}
                            schools={schools}
                            selectedSchoolId={selectedSchoolId}
                            loading={casesLoading}
                            error={casesError}
                            selectedCaseId={selectedCaseId}
                            onSelectCase={handleSelectCase}
                            onRefresh={handleRefreshQueue}
                            onCaseUpdated={handleCaseUpdated}
                            onCaseMessageSent={handleCaseMessageSent}
                            restorativeByCase={restorativeByCase}
                            onToggleRestorativeStep={handleToggleRestorativeStep}
                            unreadCaseIds={unreadCaseIds}
                            deletedCaseEvents={deletedCaseEvents}
                            queueResetNonce={queueResetNonce}
                            sseResyncNonce={sseResyncNonce}
                            activeCaseSyncNonce={activeCaseSyncNonce}
                            active={resolvedActiveTab === 'cases'}
                        />
                    </WorkspaceTabPane>
                    {mountedTabs.has('analytics') || resolvedActiveTab === 'analytics' ? (
                        <WorkspaceTabPane
                            active={resolvedActiveTab === 'analytics'}
                            resetKey={`analytics:${selectedSchoolId}`}
                        >
                            <AnalyticsView
                                user={user}
                                schools={schools}
                                selectedSchoolId={selectedSchoolId}
                                schoolSelectorInHeader={
                                    user.role === 'counselor' ||
                                    (user.role === 'admin' && !user.school_id)
                                }
                                refreshNonce={analyticsRefreshNonce}
                                active={resolvedActiveTab === 'analytics'}
                            />
                        </WorkspaceTabPane>
                    ) : null}
                    {user.role === 'admin' &&
                    (mountedTabs.has('schools') || resolvedActiveTab === 'schools') ? (
                        <WorkspaceTabPane
                            active={resolvedActiveTab === 'schools'}
                            resetKey={`schools:${selectedSchoolId}`}
                        >
                            <AdminSchoolsView
                                user={user}
                                schools={schools}
                                schoolsLoading={schoolsLoading}
                                schoolsError={schoolsError}
                                onSchoolCreated={handleSchoolCreated}
                                onSchoolUpdated={handleSchoolUpdated}
                                onRefreshSchools={handleRefreshSchools}
                                refreshNonce={schoolsRefreshNonce}
                                active={resolvedActiveTab === 'schools'}
                            />
                        </WorkspaceTabPane>
                    ) : null}
                    {user.role === 'admin' &&
                    (mountedTabs.has('users') || resolvedActiveTab === 'users') ? (
                        <WorkspaceTabPane
                            active={resolvedActiveTab === 'users'}
                            resetKey={`users:${selectedSchoolId}`}
                        >
                            <AdminUsersView
                                user={user}
                                schools={schools}
                                schoolsLoading={schoolsLoading}
                                schoolsError={schoolsError}
                                onRefreshSchools={handleRefreshSchools}
                                refreshNonce={usersRefreshNonce}
                                active={resolvedActiveTab === 'users'}
                            />
                        </WorkspaceTabPane>
                    ) : null}
                </AppShell>
            </Suspense>
        </SectionErrorBoundary>
    );
}
