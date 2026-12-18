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
import { ApiError, apiClient } from './shared/api/client';
import { applyPollJitter } from './shared/api/pollJitter';
import type { SSEConnectionStatus } from './shared/api/sse';
import type { WorkspaceTab } from './features/staff/shell/AppShell';
import {
    initSoundUnlockListeners,
    isActiveSoundMuted,
    playNotificationSound,
    resetActiveSoundState,
    setActiveSoundMutedState,
    syncActiveSoundPreferences,
} from './shared/notifications/sound';
import {
    ensureWebPushSubscribed,
    getWebNotificationPermission,
    showDesktopNotification,
    syncExistingWebPushSubscription,
    unsubscribeLocalWebPush,
    type WebPushPermissionState,
} from './shared/notifications/webPush';
import { SectionErrorBoundary, SilentFallbackBoundary } from './features/errors/AppErrorBoundary';
import { KeBenShieldRunning } from './shared/components/KeBenShieldRunning';
import {
    normalizeHttpErrorStatus,
    resolveErrorStatusFromPath,
    type HttpErrorStatus,
} from './features/errors/httpErrorCatalog';
import { ThemeToggle, useTheme } from './shared/components/ThemeToggle';
import { runViewTransition, usePageEntrance } from './shared/motion';
import {
    areCaseListsEqual,
    isWebPortalRole,
    type CaseItem,
    type CaseMessage,
    type CaseSSEEvent,
    type School,
    type UserProfile,
} from './shared/types/api';

const GradientASCII = lazy(() =>
    import('./shared/components/GradientASCII').then((module) => ({
        default: module.GradientASCII,
    })),
);
const LoginView = lazy(() =>
    import('./features/auth/LoginView').then((module) => ({ default: module.LoginView })),
);
const StudentRegisterView = lazy(() =>
    import('./features/auth/StudentRegisterView').then((module) => ({
        default: module.StudentRegisterView,
    })),
);
const HttpErrorPage = lazy(() =>
    import('./features/errors/HttpErrorPage').then((module) => ({
        default: module.HttpErrorPage,
    })),
);
const StudentApp = lazy(() =>
    import('./features/student/StudentApp').then((module) => ({ default: module.StudentApp })),
);
const AppShell = lazy(() =>
    import('./features/staff/shell/AppShell').then((module) => ({ default: module.AppShell })),
);
const CaseWorkbenchView = lazy(() =>
    import('./features/staff/cases/CaseWorkbenchView').then((module) => ({ default: module.CaseWorkbenchView })),
);
const AnalyticsView = lazy(() =>
    import('./features/staff/analytics/AnalyticsView').then((module) => ({ default: module.AnalyticsView })),
);
const AdminSchoolsView = lazy(() =>
    import('./features/staff/admin/AdminSchoolsView').then((module) => ({ default: module.AdminSchoolsView })),
);
const AdminUsersView = lazy(() =>
    import('./features/staff/admin/AdminUsersView').then((module) => ({ default: module.AdminUsersView })),
);

const LIGHT_INTRO_GRADIENT_COLORS = ['#1e3fd8', '#f6f8ff', '#a5d8ff', '#38bdf8'] as const;
const DARK_INTRO_GRADIENT_COLORS = ['#0b1b54', '#163aa8', '#1d5cd6', '#38bdf8'] as const;
const LOADING_FALLBACK = (
    <div className="loading-screen" role="status" aria-live="polite">
        <KeBenShieldRunning size={120} />
        <span className="sr-only">Đang tải…</span>
    </div>
);

const RESTORATIVE_STORAGE_PREFIX = 'keben:restorative:';
const SCHOOL_STAFF_POLL_INTERVAL_MS = 25_000;
const SCHOOL_STAFF_STALE_RETURN_MS = 10_000;
const RECENT_LOCAL_MUTATION_LIMIT = 64;
const DELETED_CASE_EVENT_LIMIT = 64;

interface StaffHistoryState {
    userId?: string;
    staffTab?: WorkspaceTab;
    staffCaseId?: string | null;
}

function resolveAllowedStaffTab(
    tab: WorkspaceTab | undefined,
    role: UserProfile['role'] | null,
): WorkspaceTab {
    if (tab === 'analytics') {
        return 'analytics';
    }
    if (role === 'admin' && (tab === 'schools' || tab === 'users')) {
        return tab;
    }
    return 'cases';
}

function parseRestorativeStorageValue(
    raw: string | null | undefined,
): Record<string, Record<string, boolean>> | null {
    if (!raw) {
        return null;
    }
    try {
        const parsed = JSON.parse(raw) as unknown;
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
            return null;
        }
        return parsed as Record<string, Record<string, boolean>>;
    } catch {
        return null;
    }
}

function readRestorativeStorage(userId: string): Record<string, Record<string, boolean>> {
    if (typeof window === 'undefined') {
        return {};
    }
    const storageKey = `${RESTORATIVE_STORAGE_PREFIX}${userId}`;
    let sessionRaw: string | null = null;
    try {
        sessionRaw = window.sessionStorage?.getItem(storageKey) ?? null;
    } catch {
        sessionRaw = null;
    }
    const sessionValue = parseRestorativeStorageValue(sessionRaw);

    let legacyRaw: string | null = null;
    try {
        const legacyStorage = window.localStorage;
        if (legacyStorage) {
            legacyRaw = legacyStorage.getItem(storageKey);
            if (legacyRaw !== null) {
                if (typeof legacyStorage.removeItem === 'function') {
                    legacyStorage.removeItem(storageKey);
                } else if (legacyRaw !== '') {
                    removeRestorativeStorageKey(legacyStorage, storageKey);
                }
            }
        }
    } catch {
        legacyRaw = null;
    }

    if (sessionValue) {
        return sessionValue;
    }
    const legacyValue = parseRestorativeStorageValue(legacyRaw);
    if (legacyValue) {
        writeRestorativeStorage(userId, legacyValue);
        return legacyValue;
    }
    return {};
}

function writeRestorativeStorage(
    userId: string,
    value: Record<string, Record<string, boolean>>,
): void {
    if (typeof window === 'undefined') {
        return;
    }
    try {
        window.sessionStorage?.setItem(
            `${RESTORATIVE_STORAGE_PREFIX}${userId}`,
            JSON.stringify(value),
        );
    } catch {
        return;
    }
}

function removeRestorativeStorageKey(storage: Storage, storageKey: string): void {
    if (typeof storage.removeItem === 'function') {
        storage.removeItem(storageKey);
    } else if (typeof storage.setItem === 'function') {
        storage.setItem(storageKey, '');
    }
}

function sweepRestorativeKeysFromStorage(storage: Storage | undefined, userId?: string | null): void {
    if (!storage) {
        return;
    }
    if (userId) {
        removeRestorativeStorageKey(storage, `${RESTORATIVE_STORAGE_PREFIX}${userId}`);
        return;
    }
    const matchedKeys: string[] = [];
    if (typeof storage.length === 'number' && typeof storage.key === 'function') {
        for (let keyIndex = 0; keyIndex < storage.length; keyIndex += 1) {
            const candidateKey = storage.key(keyIndex);
            if (candidateKey && candidateKey.startsWith(RESTORATIVE_STORAGE_PREFIX)) {
                matchedKeys.push(candidateKey);
            }
        }
    } else {
        for (const candidateKey of Object.keys(storage)) {
            if (candidateKey.startsWith(RESTORATIVE_STORAGE_PREFIX)) {
                matchedKeys.push(candidateKey);
            }
        }
    }
    for (const matchedKey of matchedKeys) {
        removeRestorativeStorageKey(storage, matchedKey);
    }
}

function clearRestorativeStorage(userId?: string | null): void {
    if (typeof window === 'undefined') {
        return;
    }
    try {
        sweepRestorativeKeysFromStorage(window.sessionStorage, userId);
    } catch {
    }
    try {
        sweepRestorativeKeysFromStorage(window.localStorage, userId);
    } catch {
    }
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

function PageEntrance({ view, children }: { view: string; children: ReactNode }) {
    usePageEntrance(view);
    return <>{children}</>;
}

export function App() {
    const { isDark, toggleTheme } = useTheme();
    const themeControl = useMemo(
        () => <ThemeToggle isDark={isDark} onToggle={toggleTheme} />,
        [isDark, toggleTheme],
    );
    const [user, setUser] = useState<UserProfile | null>(null);
    const hasUser = user !== null;
    const userId = user?.id ?? null;
    const userRole = user?.role ?? null;
    const userSchoolId = user?.school_id ?? null;
    const userSoundOff = user?.prefs?.notification_sound_off;
    const [token, setToken] = useState<string | null>(() => apiClient.getToken());
    const [restoringSession, setRestoringSession] = useState<boolean>(() => {
        const initialPath = typeof window !== 'undefined' ? window.location.pathname : '/';
        return resolveErrorStatusFromPath(initialPath) === null && Boolean(apiClient.getToken());
    });
    const [sessionNotice, setSessionNotice] = useState<string | null>(null);
    const [authMode, setAuthMode] = useState<'login' | 'register'>('login');
    const [loggingOut, setLoggingOut] = useState(false);
    const [currentPath, setCurrentPath] = useState<string>(() =>
        typeof window !== 'undefined' ? window.location.pathname : '/',
    );
    const [runtimeErrorStatus, setRuntimeErrorStatus] = useState<HttpErrorStatus | null>(null);
    const [runtimeErrorIsNetwork, setRuntimeErrorIsNetwork] = useState(false);
    const [sessionRetryNonce, setSessionRetryNonce] = useState(0);

    const routeErrorStatus = useMemo(
        () => resolveErrorStatusFromPath(currentPath),
        [currentPath],
    );

    const [activeTab, setActiveTab] = useState<WorkspaceTab>('cases');
    const [analyticsRefreshNonce, setAnalyticsRefreshNonce] = useState(0);
    const [schoolsRefreshNonce, setSchoolsRefreshNonce] = useState(0);
    const [usersRefreshNonce, setUsersRefreshNonce] = useState(0);
    const [schools, setSchools] = useState<School[]>([]);
    const [schoolsLoading, setSchoolsLoading] = useState(false);
    const [schoolsError, setSchoolsError] = useState<string | null>(null);
    const [selectedSchoolId, setSelectedSchoolId] = useState('');
    const [cases, setCases] = useState<CaseItem[]>([]);
    const [casesLoading, setCasesLoading] = useState(false);
    const [casesError, setCasesError] = useState<string | null>(null);
    const [selectedCaseId, setSelectedCaseId] = useState<string | null>(null);
    const [restorativeByCase, setRestorativeByCase] = useState<
        Record<string, Record<string, boolean>>
    >({});

    const [sseStatus, setSseStatus] = useState<SSEConnectionStatus>('connecting');
    const [sseResyncNonce, setSseResyncNonce] = useState(0);
    const [queueResetNonce, setQueueResetNonce] = useState(0);
    const [deletedCaseEvents, setDeletedCaseEvents] = useState<
        ReadonlyArray<{ caseId: string; seq: number }>
    >([]);
    const [activeCaseSyncNonce, setActiveCaseSyncNonce] = useState(0);
    const [staffSoundMuted, setStaffSoundMuted] = useState(false);
    const [staffPushPermission, setStaffPushPermission] = useState<WebPushPermissionState>(() =>
        getWebNotificationPermission(),
    );
    const [isOffline, setIsOffline] = useState<boolean>(() =>
        typeof navigator !== 'undefined' ? navigator.onLine === false : false,
    );
    const [alertState, setAlertState] = useState<{
        redQueue: CaseSSEEvent[];
        routine: CaseSSEEvent | null;
    }>({ redQueue: [], routine: null });
    const [deletedCaseNotice, setDeletedCaseNotice] = useState<string | null>(null);
    const [unreadCaseIds, setUnreadCaseIds] = useState<ReadonlySet<string>>(() => new Set());

    const liveAlert = alertState.redQueue[0] ?? alertState.routine;
    const extraRedAlertsCount = Math.max(0, alertState.redQueue.length - 1);

    const casesReqIDRef = useRef(0);
    const casesAbortControllerRef = useRef<AbortController | null>(null);
    const pendingCaseRefreshRef = useRef(false);
    const lastLoadedCasesKeyRef = useRef<string | null>(null);
    const casesDirtyRef = useRef(false);
    const lastCasesFetchedAtRef = useRef(0);
    const casesRef = useRef<CaseItem[]>(cases);
    casesRef.current = cases;
    const recentLocalMutationsRef = useRef<Map<string, string>>(new Map());
    const schoolsReqIDRef = useRef(0);
    const schoolsAbortControllerRef = useRef<AbortController | null>(null);
    const selectedSchoolIdRef = useRef(selectedSchoolId);
    const selectedCaseIdRef = useRef(selectedCaseId);
    const activeTabRef = useRef(activeTab);
    const activeUserIdRef = useRef<string | null>(user?.id ?? null);
    const activeUserRoleRef = useRef<UserProfile['role'] | null>(user?.role ?? null);
    const alertStateRef = useRef(alertState);
    alertStateRef.current = alertState;
    const isRestoringHistoryRef = useRef(false);
    const soundMuteSeqRef = useRef(0);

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
        casesReqIDRef.current += 1;
        casesAbortControllerRef.current?.abort();
        casesAbortControllerRef.current = null;
        pendingCaseRefreshRef.current = false;
    }, []);

    const abortSchoolsRequest = useCallback(() => {
        schoolsReqIDRef.current += 1;
        schoolsAbortControllerRef.current?.abort();
        schoolsAbortControllerRef.current = null;
    }, []);

    const urgentCount = useMemo(
        () => cases.filter((item) => item.lane === 'red' && item.status !== 'closed').length,
        [cases],
    );
    const openQueueCount = useMemo(
        () => cases.filter((item) => item.status !== 'closed').length,
        [cases],
    );

    useEffect(() => {
        const detachUnlock = initSoundUnlockListeners();
        return () => detachUnlock();
    }, []);

    useEffect(() => {
        if (!userId) {
            return;
        }
        syncActiveSoundPreferences(userId, userSoundOff);
        setStaffSoundMuted(isActiveSoundMuted());
    }, [userId, userSoundOff]);

    useEffect(() => {
        if (!userId || (userRole !== 'counselor' && userRole !== 'school_staff')) {
            return;
        }
        let cancelled = false;
        void syncExistingWebPushSubscription(apiClient).then(() => {
            if (!cancelled) {
                setStaffPushPermission(getWebNotificationPermission());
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
        if (userRole && userRole !== 'student' && urgentCount > 0) {
            document.title = `(${urgentCount} KHẨN) Kề Bên`;
        } else if (userRole && userRole !== 'student' && unreadCaseIds.size > 0) {
            document.title = `(${unreadCaseIds.size}) Kề Bên`;
        } else {
            document.title = 'Kề Bên';
        }
        return () => {
            document.title = 'Kề Bên';
        };
    }, [unreadCaseIds.size, urgentCount, userRole]);

    useEffect(() => {
        if (!userId || !userRole || userRole === 'student' || typeof window === 'undefined') {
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
    }, [userId, userRole]);

    const resetSessionState = useCallback(
        (notice: string | null = null, options?: { preserveNotice?: boolean }) => {
            const previousUserId = activeUserIdRef.current;
            clearRestorativeStorage(previousUserId);
            resetActiveSoundState(previousUserId);
            if (apiClient.getToken() === null) {
                const resetEpoch = apiClient.getSessionEpoch();
                void unsubscribeLocalWebPush(
                    () =>
                        apiClient.getToken() === null &&
                        apiClient.getSessionEpoch() === resetEpoch,
                );
            }
            soundMuteSeqRef.current += 1;
            activeUserIdRef.current = null;
            activeUserRoleRef.current = null;
            isRestoringHistoryRef.current = false;
            if (typeof window !== 'undefined' && typeof window.history?.replaceState === 'function') {
                window.history.replaceState(null, '', window.location.pathname);
            }
            abortCasesRequest();
            lastLoadedCasesKeyRef.current = null;
            casesDirtyRef.current = false;
            lastCasesFetchedAtRef.current = 0;
            recentLocalMutationsRef.current.clear();
            abortSchoolsRequest();
            setUser(null);
            setToken(null);
            setStaffSoundMuted(false);
            setSchools([]);
            setSchoolsLoading(false);
            setSchoolsError(null);
            setSelectedSchoolId('');
            setCases([]);
            setCasesLoading(false);
            setCasesError(null);
            setSelectedCaseId(null);
            setRestorativeByCase({});
            setAlertState({ redQueue: [], routine: null });
            setDeletedCaseNotice(null);
            setUnreadCaseIds(new Set());
            setSseStatus('connecting');
            setSseResyncNonce(0);
            setQueueResetNonce(0);
            setDeletedCaseEvents([]);
            setActiveCaseSyncNonce(0);
            setAnalyticsRefreshNonce(0);
            setSchoolsRefreshNonce(0);
            setUsersRefreshNonce(0);
            setActiveTab('cases');
            setAuthMode('login');
            setSessionNotice((prev) => (options?.preserveNotice && prev ? prev : notice));
        },
        [abortCasesRequest, abortSchoolsRequest],
    );

    useEffect(() => {
        if (typeof window === 'undefined' || typeof window.addEventListener !== 'function') {
            return;
        }
        const handleOnline = () => setIsOffline(false);
        const handleOffline = () => setIsOffline(true);
        const handlePopState = (event: PopStateEvent) => {
            setCurrentPath(window.location.pathname);
            setRuntimeErrorStatus(null);
            setRuntimeErrorIsNetwork(false);
            const activeUserId = activeUserIdRef.current;
            const activeUserRole = activeUserRoleRef.current;
            if (!activeUserId || !activeUserRole || activeUserRole === 'student') {
                return;
            }
            const state = event.state as StaffHistoryState | null;
            if (!state || state.userId !== activeUserId) {
                return;
            }
            if (state.staffTab || 'staffCaseId' in state) {
                const nextTab = state.staffTab
                    ? resolveAllowedStaffTab(state.staffTab, activeUserRole)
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
        window.addEventListener('online', handleOnline);
        window.addEventListener('offline', handleOffline);
        window.addEventListener('popstate', handlePopState);
        return () => {
            window.removeEventListener('online', handleOnline);
            window.removeEventListener('offline', handleOffline);
            window.removeEventListener('popstate', handlePopState);
        };
    }, []);

    useEffect(() => {
        return () => {
            abortCasesRequest();
            lastLoadedCasesKeyRef.current = null;
            abortSchoolsRequest();
        };
    }, [abortCasesRequest, abortSchoolsRequest]);

    useEffect(() => {
        apiClient.setUnauthorizedHandler((reason) => {
            resetSessionState(reason ?? 'Phiên hết hạn. Đăng nhập lại.');
        });
        return () => {
            apiClient.setUnauthorizedHandler(undefined);
        };
    }, [resetSessionState]);

    useEffect(() => {
        if (routeErrorStatus !== null || !token || hasUser) {
            setRestoringSession(false);
            return;
        }

        let cancelled = false;
        const controller = new AbortController();
        setRestoringSession(true);

        void apiClient
            .me(controller.signal)
            .then(async (profile) => {
                if (cancelled || controller.signal.aborted) {
                    return;
                }
                if (profile.role !== 'student' && !isWebPortalRole(profile.role)) {
                    await apiClient.logout();
                    if (!cancelled && !controller.signal.aborted) {
                        resetSessionState('Tài khoản không hỗ trợ trên web.');
                    }
                    return;
                }
                runViewTransition('route', () => {
                    if (profile.role === 'admin' && profile.school_id) {
                        setSelectedSchoolId(profile.school_id);
                    }
                    if (profile.role !== 'student') {
                        setRestorativeByCase(readRestorativeStorage(profile.id));
                    }
                    setRuntimeErrorIsNetwork(false);
                    setUser(profile);
                    setRestoringSession(false);
                });
            })
            .catch((err) => {
                if (
                    cancelled ||
                    controller.signal.aborted ||
                    (err instanceof Error && err.name === 'AbortError')
                ) {
                    return;
                }
                if (
                    err instanceof ApiError &&
                    (err.status >= 500 || err.status === 429 || err.code === 'network')
                ) {
                    runViewTransition('route', () => {
                        setRuntimeErrorIsNetwork(err.code === 'network');
                        setRuntimeErrorStatus(
                            err.code === 'network' ? 503 : normalizeHttpErrorStatus(err.status),
                        );
                        setRestoringSession(false);
                    });
                    return;
                }
                apiClient.clearToken();
                runViewTransition('route', () => {
                    resetSessionState(err instanceof ApiError ? err.message : null, {
                        preserveNotice: true,
                    });
                    setRestoringSession(false);
                });
            })
            .finally(() => {
                if (!cancelled && !controller.signal.aborted) {
                    setRestoringSession(false);
                }
            });

        return () => {
            cancelled = true;
            controller.abort();
        };
    }, [routeErrorStatus, token, hasUser, resetSessionState, sessionRetryNonce]);

    const loadWorkspaceCases = useCallback(async function loadCases(mode: 'replace' | 'queue' = 'replace') {
        if (!userId || !userRole || userRole === 'student') {
            return;
        }

        if (mode === 'queue' && casesAbortControllerRef.current) {
            pendingCaseRefreshRef.current = true;
            return;
        }
        pendingCaseRefreshRef.current = false;
        const reqId = casesReqIDRef.current + 1;
        casesReqIDRef.current = reqId;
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
            if (controller.signal.aborted || casesReqIDRef.current !== reqId) {
                return;
            }
            lastLoadedCasesKeyRef.current = requestKey;
            lastCasesFetchedAtRef.current = Date.now();
            casesDirtyRef.current = false;
            setCases((prev) => (areCaseListsEqual(prev, items) ? prev : items));

            if ((userRole === 'counselor' || (userRole === 'admin' && !userSchoolId)) && !selectedSchoolId) {
                setSchools((prev) => (prev.length > 0 ? prev : buildFallbackSchools(items)));
            }
        } catch (error) {
            if (controller.signal.aborted || casesReqIDRef.current !== reqId) {
                return;
            }
            if (error instanceof ApiError) {
                setCasesError(error.message);
            } else {
                setCasesError('Không tải được danh sách vụ việc.');
            }
        } finally {
            if (!controller.signal.aborted && casesReqIDRef.current === reqId) {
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
        if (!userId || (userRole !== 'counselor' && userRole !== 'admin')) {
            return;
        }
        const reqId = schoolsReqIDRef.current + 1;
        schoolsReqIDRef.current = reqId;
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
            if (controller.signal.aborted || schoolsReqIDRef.current !== reqId) {
                return;
            }
            setSchools(loadedSchools);
        } catch (error) {
            if (
                controller.signal.aborted ||
                schoolsReqIDRef.current !== reqId ||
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
            if (!controller.signal.aborted && schoolsReqIDRef.current === reqId) {
                schoolsAbortControllerRef.current = null;
                setSchoolsLoading(false);
            }
        }
    }, [userId, userRole]);

    useEffect(() => {
        if (routeErrorStatus !== null) {
            abortSchoolsRequest();
            return;
        }
        if (!userId || (userRole !== 'counselor' && userRole !== 'admin')) {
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
    }, [routeErrorStatus, userId, userRole, loadSchoolsList, abortSchoolsRequest]);

    const handleSchoolCreated = useCallback(
        (created: School) => {
            if (
                !userId ||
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
                !userId ||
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
        if (
            routeErrorStatus !== null ||
            !userId ||
            !userRole ||
            userRole === 'student' ||
            activeTab !== 'cases'
        ) {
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
    }, [routeErrorStatus, userId, userRole, activeTab, selectedSchoolId, loadWorkspaceCases]);

    useEffect(() => {
        if (
            routeErrorStatus !== null ||
            !userId ||
            (userRole !== 'counselor' && userRole !== 'school_staff') ||
            !token
        ) {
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
                if (event.type === 'resync') {
                    scheduleQueueRefresh();
                    setSseResyncNonce((prev) => prev + 1);
                    setQueueResetNonce((prev) => prev + 1);
                    return;
                }
                if (event.type === 'case_deleted') {
                    if (event.case_id) {
                        setDeletedCaseEvents((prev) => {
                            const nextSeq = (prev[prev.length - 1]?.seq ?? 0) + 1;
                            return [
                                ...prev.slice(-(DELETED_CASE_EVENT_LIMIT - 1)),
                                { caseId: event.case_id, seq: nextSeq },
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
                        if (activeUserIdRef.current) {
                            writeRestorativeStorage(activeUserIdRef.current, next);
                        }
                        return next;
                    });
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
                                if (activeUserIdRef.current !== ownerId) {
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
                                    if (activeUserIdRef.current !== ownerId) {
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
                if (selectedCaseIdRef.current && event.case_id === selectedCaseIdRef.current) {
                    setActiveCaseSyncNonce((prev) => prev + 1);
                }
                scheduleQueueRefresh();
        };
        const onStatusChange = (status: SSEConnectionStatus, reason?: string) => {
                setSseStatus(status);
                if (status === 'reconnecting' || status === 'disconnected') {
                    sawDisruption = true;
                } else if (status === 'connected') {
                    if (hasConnectedOnce || sawDisruption) {
                        scheduleQueueRefresh();
                        setSseResyncNonce((prev) => prev + 1);
                        setQueueResetNonce((prev) => prev + 1);
                    }
                    hasConnectedOnce = true;
                    sawDisruption = false;
                } else if (status === 'unauthorized') {
                    apiClient.clearToken();
                    resetSessionState(
                        reason === 'account_disabled'
                            ? 'Tài khoản đã bị khóa.'
                            : 'Phiên hết hạn. Đăng nhập lại.',
                    );
                }
        };
        void import('./shared/api/sse')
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
    }, [routeErrorStatus, userId, userRole, token, resetSessionState]);

    useEffect(() => {
        if (
            routeErrorStatus !== null ||
            !userId ||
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
            void loadWorkspaceCasesRef.current('queue').finally(() => {
                if (!cancelled) {
                    scheduleNextPoll();
                }
            });
            if (selectedCaseIdRef.current) {
                setActiveCaseSyncNonce((prev) => prev + 1);
            }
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
    }, [routeErrorStatus, userId, userRole, activeTab, isOffline, sseStatus]);

    useEffect(() => {
        if (!userId || !userRole || userRole === 'student' || typeof window === 'undefined') {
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
    }, [userId, userRole, activeTab, selectedCaseId]);

    const handleAuthenticated = useCallback(
        (authenticatedUser: UserProfile, issuedToken: string) => {
            abortSchoolsRequest();
            isRestoringHistoryRef.current = false;
            runViewTransition('route', () => {
                setSessionNotice(null);
                setSchools([]);
                setSchoolsLoading(false);
                setSchoolsError(null);
                setSseStatus('connecting');
                setQueueResetNonce(0);
                setDeletedCaseEvents([]);
                setActiveCaseSyncNonce(0);
                setActiveTab('cases');
                setSelectedCaseId(null);
                if (authenticatedUser.role === 'admin' && authenticatedUser.school_id) {
                    setSelectedSchoolId(authenticatedUser.school_id);
                } else {
                    setSelectedSchoolId('');
                }
                if (authenticatedUser.role !== 'student') {
                    setRestorativeByCase(readRestorativeStorage(authenticatedUser.id));
                }
                setToken(issuedToken);
                setUser(authenticatedUser);
            });
        },
        [abortSchoolsRequest],
    );

    const handleLogout = useCallback(async () => {
        setLoggingOut(true);
        try {
            await apiClient.logout();
        } finally {
            runViewTransition('route', () => {
                setLoggingOut(false);
                resetSessionState(null);
            });
        }
    }, [resetSessionState]);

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

    const handleBackToLogin = useCallback(() => {
        setAuthMode('login');
    }, []);

    const handleOpenRegister = useCallback(() => {
        setSessionNotice(null);
        setAuthMode('register');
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
                !userId ||
                activeUserIdRef.current !== userId ||
                !activeUserRoleRef.current ||
                activeUserRoleRef.current === 'student' ||
                !apiClient.getToken()
            ) {
                return;
            }
            recordLocalMutation(`${updated.id}:updated`, updated.updated_at);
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
                !userId ||
                activeUserIdRef.current !== userId ||
                !activeUserRoleRef.current ||
                activeUserRoleRef.current === 'student' ||
                !apiClient.getToken()
            ) {
                return;
            }
            recordLocalMutation(`${caseId}:message`, message.created_at);
            if (!message.created_at) {
                return;
            }
            setCases((prev) =>
                prev.map((item) =>
                    item.id === caseId ? { ...item, updated_at: message.created_at } : item,
                ),
            );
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
            if (activeUserIdRef.current) {
                writeRestorativeStorage(activeUserIdRef.current, next);
            }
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
        if (!userId) return;
        const requestUserId = userId;
        const requestToken = apiClient.getToken();
        const toggleSeq = soundMuteSeqRef.current + 1;
        soundMuteSeqRef.current = toggleSeq;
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
                    soundMuteSeqRef.current === toggleSeq &&
                    activeUserIdRef.current === requestUserId &&
                    currentToken &&
                    (!requestToken || currentToken === requestToken)
                ) {
                    setUser(updated);
                }
            },
            () => {},
        );
    }, [userId]);

    const handleEnableStaffPush = useCallback(() => {
        void ensureWebPushSubscribed(apiClient).then((res) => {
            setStaffPushPermission(res.permission);
        });
    }, []);

    const handleErrorLogout = useCallback(() => {
        apiClient.clearToken();
        setRuntimeErrorStatus(null);
        setRuntimeErrorIsNetwork(false);
        resetSessionState(null);
    }, [resetSessionState]);

    const handleErrorGoHome = useCallback(() => {
        if (typeof window !== 'undefined' && window.location.pathname !== '/') {
            window.history.pushState(null, '', '/');
        }
        runViewTransition('route', () => {
            setCurrentPath('/');
            setRuntimeErrorStatus(null);
            if (token && !hasUser) {
                setRestoringSession(true);
                setSessionRetryNonce((prev) => prev + 1);
            }
        });
    }, [token, hasUser]);

    const handleErrorRetry = useCallback(() => {
        if (routeErrorStatus === null && runtimeErrorStatus !== null) {
            setRuntimeErrorStatus(null);
            if (token && !hasUser) {
                setRestoringSession(true);
            }
            setSessionRetryNonce((prev) => prev + 1);
            return;
        }
        if (typeof window !== 'undefined') {
            window.location.reload();
        }
    }, [routeErrorStatus, runtimeErrorStatus, token, hasUser]);

    const activeErrorStatus = routeErrorStatus ?? runtimeErrorStatus;

    if (activeErrorStatus !== null) {
        const showNetworkCopy = routeErrorStatus === null && runtimeErrorIsNetwork;
        const showSessionLogout = routeErrorStatus === null && Boolean(token && !user);
        return (
            <SectionErrorBoundary resetKey={activeErrorStatus} label="trang thông báo lỗi">
                <Suspense fallback={LOADING_FALLBACK}>
                    <HttpErrorPage
                        status={activeErrorStatus}
                        isDark={isDark}
                        themeToggle={themeControl}
                        isNetworkError={showNetworkCopy}
                        overrideTitle={showNetworkCopy ? 'Không có kết nối mạng' : undefined}
                        overrideDescription={
                            showNetworkCopy
                                ? 'Kiểm tra lại kết nối Internet trên thiết bị rồi thử lại.'
                                : undefined
                        }
                        secondaryAction={
                            showSessionLogout
                                ? { label: 'Đăng xuất', onClick: handleErrorLogout }
                                : undefined
                        }
                        onGoHome={handleErrorGoHome}
                        onRetry={handleErrorRetry}
                    />
                </Suspense>
            </SectionErrorBoundary>
        );
    }

    if (restoringSession) {
        return LOADING_FALLBACK;
    }

    if (!user) {
        return (
            <>
                <div className="intro-backdrop" aria-hidden="true">
                    <SilentFallbackBoundary>
                        <Suspense fallback={null}>
                            <GradientASCII
                                colors={isDark ? DARK_INTRO_GRADIENT_COLORS : LIGHT_INTRO_GRADIENT_COLORS}
                                shape="horizon"
                                characters="01"
                                cellSize={20}
                                density={0.68}
                                gradientOpacity={isDark ? 0.78 : 0.34}
                                glyphOpacity={isDark ? 0.54 : 0.46}
                                depthOfField={0.55}
                                glow={0.35}
                                flicker={0}
                                speed={0.45}
                                grain={0}
                                idleTimeoutMs={1200}
                                mouseInteraction={false}
                                clickEffect="none"
                                lightMode={!isDark}
                            />
                        </Suspense>
                    </SilentFallbackBoundary>
                </div>
                <SectionErrorBoundary resetKey={authMode} label="màn hình đăng nhập">
                    <Suspense fallback={LOADING_FALLBACK}>
                        <PageEntrance key={authMode} view={authMode}>
                            {authMode === 'register' ? (
                                <StudentRegisterView
                                    onAuthenticated={handleAuthenticated}
                                    onBackToLogin={handleBackToLogin}
                                    themeToggle={themeControl}
                                />
                            ) : (
                                <LoginView
                                    initialNotice={sessionNotice}
                                    onAuthenticated={handleAuthenticated}
                                    onRegisterStudent={handleOpenRegister}
                                    themeToggle={themeControl}
                                />
                            )}
                        </PageEntrance>
                    </Suspense>
                </SectionErrorBoundary>
            </>
        );
    }

    if (user.role === 'student') {
        return (
            <SectionErrorBoundary resetKey={user.id} label="ứng dụng học sinh">
                <Suspense fallback={LOADING_FALLBACK}>
                    <StudentApp
                        key={user.id}
                        user={user}
                        isOffline={isOffline}
                        onUserUpdated={setUser}
                        onLogout={handleLogout}
                        loggingOut={loggingOut}
                        themeToggle={themeControl}
                    />
                </Suspense>
            </SectionErrorBoundary>
        );
    }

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
                    schoolsError={schoolsError}
                    onRetrySchools={handleRefreshSchools}
                    onOpenLiveAlert={handleOpenLiveAlert}
                    onDismissLiveAlert={handleDismissLiveAlert}
                    onLogout={handleLogout}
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
                    onEnablePush={
                        user.role === 'counselor' || user.role === 'school_staff'
                            ? handleEnableStaffPush
                            : undefined
                    }
                    themeToggle={themeControl}
                >
                    <SectionErrorBoundary resetKey={`${resolvedActiveTab}:${selectedSchoolId}`}>
                        <Suspense fallback={<div className="panel-body detail-muted-copy" role="status" aria-live="polite">Đang tải…</div>}>
                            <PageEntrance key={resolvedActiveTab} view={resolvedActiveTab}>
                                {resolvedActiveTab === 'cases' ? (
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
                                    />
                                ) : resolvedActiveTab === 'analytics' ? (
                                    <AnalyticsView
                                        user={user}
                                        schools={schools}
                                        selectedSchoolId={selectedSchoolId}
                                        refreshNonce={analyticsRefreshNonce}
                                    />
                                ) : resolvedActiveTab === 'schools' && user.role === 'admin' ? (
                                    <AdminSchoolsView
                                        user={user}
                                        schools={schools}
                                        schoolsLoading={schoolsLoading}
                                        schoolsError={schoolsError}
                                        onSchoolCreated={handleSchoolCreated}
                                        onSchoolUpdated={handleSchoolUpdated}
                                        onRefreshSchools={handleRefreshSchools}
                                        refreshNonce={schoolsRefreshNonce}
                                    />
                                ) : user.role === 'admin' ? (
                                    <AdminUsersView
                                        user={user}
                                        schools={schools}
                                        schoolsLoading={schoolsLoading}
                                        schoolsError={schoolsError}
                                        onRefreshSchools={handleRefreshSchools}
                                        refreshNonce={usersRefreshNonce}
                                    />
                                ) : null}
                            </PageEntrance>
                        </Suspense>
                    </SectionErrorBoundary>
                </AppShell>
            </Suspense>
        </SectionErrorBoundary>
    );
}

export default App;
