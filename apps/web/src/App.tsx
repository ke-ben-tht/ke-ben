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
import {
    clearRestorativeStorage,
    clearStoredSoundMutedKeys,
} from './shared/sessionCleanup';
import { SectionErrorBoundary, SilentFallbackBoundary } from './features/errors/AppErrorBoundary';
import { KeBenShieldRunning } from './shared/components/KeBenShieldRunning';
import {
    normalizeHttpErrorStatus,
    resolveErrorStatusFromPath,
    type HttpErrorStatus,
} from './features/errors/httpErrorStatus';
import { ThemeToggle, useTheme } from './shared/components/ThemeToggle';
import { prefersReducedMotion, runViewTransition, usePageEntrance } from './shared/motion';
import { isWebPortalRole, type UserProfile } from './shared/types/api';

const AsciiBackdrop = lazy(() =>
    import('./shared/components/AsciiBackdrop').then((module) => ({
        default: module.AsciiBackdrop,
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
const loadStudentApp = () =>
    import('./features/student/StudentApp').then((module) => ({ default: module.StudentApp }));
const loadStaffPortal = () =>
    import('./features/staff/StaffPortal').then((module) => ({ default: module.StaffPortal }));

const StudentApp = lazy(loadStudentApp);
const StaffPortal = lazy(loadStaffPortal);

const ROLE_HINT_STORAGE_KEY = 'keben:role-hint';

function readSessionRoleHint(): 'student' | 'staff' | null {
    if (typeof window === 'undefined') {
        return null;
    }
    try {
        const value = window.sessionStorage?.getItem?.(ROLE_HINT_STORAGE_KEY);
        return value === 'student' || value === 'staff' ? value : null;
    } catch {
        return null;
    }
}

function writeSessionRoleHint(role: UserProfile['role']): void {
    if (typeof window === 'undefined') {
        return;
    }
    try {
        if (role === 'student') {
            window.sessionStorage?.setItem?.(ROLE_HINT_STORAGE_KEY, 'student');
        } else if (isWebPortalRole(role)) {
            window.sessionStorage?.setItem?.(ROLE_HINT_STORAGE_KEY, 'staff');
        }
    } catch {
    }
}

function clearSessionRoleHint(): void {
    if (typeof window === 'undefined') {
        return;
    }
    try {
        window.sessionStorage?.removeItem?.(ROLE_HINT_STORAGE_KEY);
    } catch {
    }
}

const LIGHT_INTRO_GRADIENT_COLORS = ['#1e3fd8', '#f6f8ff', '#a5d8ff', '#38bdf8'] as const;
const DARK_INTRO_GRADIENT_COLORS = ['#0b1b54', '#163aa8', '#1d5cd6', '#38bdf8'] as const;
const LOADING_FALLBACK = (
    <div className="loading-screen" role="status" aria-live="polite">
        <KeBenShieldRunning size={120} />
        <span className="sr-only">Đang tải…</span>
    </div>
);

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
    const [token, setToken] = useState<string | null>(() => apiClient.getToken());
    const [restoringSession, setRestoringSession] = useState<boolean>(() => {
        const initialPath = typeof window !== 'undefined' ? window.location.pathname : '/';
        return resolveErrorStatusFromPath(initialPath) === null && Boolean(apiClient.getToken());
    });
    const [sessionNotice, setSessionNotice] = useState<string | null>(null);
    const [authMode, setAuthMode] = useState<'login' | 'register'>('login');
    const [loggingOut, setLoggingOut] = useState(false);
    const loggingOutRef = useRef(false);
    loggingOutRef.current = loggingOut;
    const [currentPath, setCurrentPath] = useState<string>(() =>
        typeof window !== 'undefined' ? window.location.pathname : '/',
    );
    const [runtimeErrorStatus, setRuntimeErrorStatus] = useState<HttpErrorStatus | null>(null);
    const [runtimeErrorIsNetwork, setRuntimeErrorIsNetwork] = useState(false);
    const [sessionRetryNonce, setSessionRetryNonce] = useState(0);
    const [isOffline, setIsOffline] = useState<boolean>(() =>
        typeof navigator !== 'undefined' ? navigator.onLine === false : false,
    );
    const [reducedMotion, setReducedMotion] = useState<boolean>(() => prefersReducedMotion());

    const activeUserIdRef = useRef<string | null>(user?.id ?? null);

    useLayoutEffect(() => {
        activeUserIdRef.current = userId;
    }, [userId]);

    const routeErrorStatus = useMemo(
        () => resolveErrorStatusFromPath(currentPath),
        [currentPath],
    );

    useEffect(() => {
        if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
            return;
        }
        const reducedMotionQuery = window.matchMedia('(prefers-reduced-motion: reduce)');
        if (!reducedMotionQuery) {
            return;
        }
        const syncReducedMotion = () => {
            setReducedMotion(Boolean(reducedMotionQuery.matches));
        };
        syncReducedMotion();
        reducedMotionQuery.addEventListener?.('change', syncReducedMotion);
        return () => reducedMotionQuery.removeEventListener?.('change', syncReducedMotion);
    }, []);

    const resetSessionState = useCallback(
        (notice: string | null = null, options?: { preserveNotice?: boolean }) => {
            const previousUserId = activeUserIdRef.current;
            clearSessionRoleHint();
            clearRestorativeStorage(previousUserId);
            clearStoredSoundMutedKeys(previousUserId);
            void import('./shared/notifications/sound')
                .then((module) => module.resetActiveSoundState(previousUserId))
                .catch(() => {});
            if (apiClient.getToken() === null) {
                const resetEpoch = apiClient.getSessionEpoch();
                void import('./shared/notifications/webPush')
                    .then((module) =>
                        module.unsubscribeLocalWebPush(
                            () =>
                                apiClient.getToken() === null &&
                                apiClient.getSessionEpoch() === resetEpoch,
                        ),
                    )
                    .catch(() => {});
            }
            activeUserIdRef.current = null;
            if (typeof window !== 'undefined' && typeof window.history?.replaceState === 'function') {
                window.history.replaceState(null, '', window.location.pathname);
            }
            setUser(null);
            setToken(null);
            setAuthMode('login');
            setSessionNotice((prev) => (options?.preserveNotice && prev ? prev : notice));
        },
        [],
    );

    useEffect(() => {
        if (typeof window === 'undefined' || typeof window.addEventListener !== 'function') {
            return;
        }
        const handleOnline = () => setIsOffline(false);
        const handleOffline = () => setIsOffline(true);
        const handlePopState = () => {
            setCurrentPath(window.location.pathname);
            setRuntimeErrorStatus(null);
            setRuntimeErrorIsNetwork(false);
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
        let handedOffToTransition = false;
        const controller = new AbortController();
        setRestoringSession(true);

        const roleHint = readSessionRoleHint();
        if (roleHint === 'student') {
            void loadStudentApp().catch(() => {});
        } else if (roleHint === 'staff') {
            void loadStaffPortal().catch(() => {});
        }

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
                        setRestoringSession(false);
                    }
                    return;
                }
                writeSessionRoleHint(profile.role);
                handedOffToTransition = true;
                runViewTransition('route', () => {
                    if (cancelled || controller.signal.aborted) {
                        return;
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
                    handedOffToTransition = true;
                    runViewTransition('route', () => {
                        if (cancelled || controller.signal.aborted) {
                            return;
                        }
                        setRuntimeErrorIsNetwork(err.code === 'network');
                        setRuntimeErrorStatus(
                            err.code === 'network' ? 503 : normalizeHttpErrorStatus(err.status),
                        );
                        setRestoringSession(false);
                    });
                    return;
                }
                apiClient.clearToken();
                handedOffToTransition = true;
                runViewTransition('route', () => {
                    if (cancelled || controller.signal.aborted) {
                        return;
                    }
                    resetSessionState(err instanceof ApiError ? err.message : null, {
                        preserveNotice: true,
                    });
                    setRestoringSession(false);
                });
            })
            .finally(() => {
                if (!handedOffToTransition && !cancelled && !controller.signal.aborted) {
                    setRestoringSession(false);
                }
            });

        return () => {
            cancelled = true;
            controller.abort();
        };
    }, [routeErrorStatus, token, hasUser, resetSessionState, sessionRetryNonce]);

    const handleAuthenticated = useCallback(
        (authenticatedUser: UserProfile, issuedToken: string) => {
            writeSessionRoleHint(authenticatedUser.role);
            runViewTransition('route', () => {
                setSessionNotice(null);
                setToken(issuedToken);
                setUser(authenticatedUser);
            });
        },
        [],
    );

    const performLogout = useCallback(
        async (notice: string | null = null) => {
            if (loggingOutRef.current) {
                return;
            }
            loggingOutRef.current = true;
            setLoggingOut(true);
            try {
                await apiClient.logout();
            } finally {
                loggingOutRef.current = false;
                runViewTransition('route', () => {
                    setLoggingOut(false);
                    resetSessionState(notice);
                });
            }
        },
        [resetSessionState],
    );

    const handleLogout = useCallback(() => {
        void performLogout(null);
    }, [performLogout]);

    const handleStaffSessionExpired = useCallback(
        (notice: string) => {
            apiClient.clearToken();
            resetSessionState(notice);
        },
        [resetSessionState],
    );

    const handleBackToLogin = useCallback(() => {
        setAuthMode('login');
    }, []);

    const handleOpenRegister = useCallback(() => {
        setSessionNotice(null);
        setAuthMode('register');
    }, []);

    const handleErrorLogout = useCallback(() => {
        void apiClient.logout();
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
                    {!reducedMotion ? (
                        <SilentFallbackBoundary>
                            <Suspense fallback={null}>
                                <AsciiBackdrop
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
                    ) : null}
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

    return (
        <SectionErrorBoundary resetKey={user.id} label="khung làm việc">
            <Suspense fallback={LOADING_FALLBACK}>
                <StaffPortal
                    key={user.id}
                    user={user}
                    token={token}
                    isOffline={isOffline}
                    loggingOut={loggingOut}
                    themeToggle={themeControl}
                    onUserUpdated={setUser}
                    onLogout={performLogout}
                    onSessionExpired={handleStaffSessionExpired}
                />
            </Suspense>
        </SectionErrorBoundary>
    );
}

export default App;
