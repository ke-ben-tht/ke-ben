import { ShieldPose } from '../../shared/components/ShieldPose';
import {
    lazy,
    memo,
    Suspense,
    useCallback,
    useEffect,
    useMemo,
    useRef,
    useState,
    type FormEvent,
    type ReactNode,
} from 'react';
import {
    ArrowRight,
    ChevronRight,
    HeartPulse,
    Lock,
    QrCode,
    Search,
    Settings,
    ShieldHalf,
    Users,
    type LucideIcon,
} from 'lucide-react';
import { ApiError, apiClient } from '../../shared/api/client';
import { applyPollJitter } from '../../shared/api/pollJitter';
import type { SSEConnectionStatus } from '../../shared/api/sse';
import { useDeviceCapabilities } from '../../shared/device';
import { getAvatarPreset } from './profile/avatarPresets';
import {
    NotificationBanner,
    type InAppToastNotification,
} from '../../shared/notifications/NotificationBanner';
import {
    initSoundUnlockListeners,
    playNotificationSound,
    syncActiveSoundPreferences,
} from '../../shared/notifications/sound';
import {
    showDesktopNotification,
    syncExistingWebPushSubscription,
} from '../../shared/notifications/webPush';
import {
    areCaseListsEqual,
    type CaseItem,
    type FriendEntry,
    type FriendSSEEvent,
    type UserProfile,
} from '../../shared/types/api';
import { KeBenBrandIcon } from '../../shared/components/KeBenBrandIcon';
import { useSlidingIndicator } from '../../shared/components/ui/useSlidingIndicator';
import { scrollWorkspaceToTop, usePageEntrance } from '../../shared/motion';
import { SectionErrorBoundary } from '../errors/AppErrorBoundary';
import {
    AI_COMPANION_THREAD_ID,
    EMPTY_COMPANION_SESSION,
    isCaseOpen,
    type CompanionSessionSnapshot,
    type ReportLaunch,
    type WHO5ChatHandoff,
} from './shared/meta';
import { Spinner, useVisualViewportSync } from './shared/ui';
import { parseFriendCodeInput } from './shared/friendCode';
import { clearQRCodeCache, terminateSharedQRWorker } from './friends/qrCleanup';
import './shared/primitives.css';
import './shared/shell.css';
import { StudentHome } from './home/StudentHome';

const PasscodeSheet = lazy(() =>
    import('./shared/PasscodeSheet').then((module) => ({ default: module.PasscodeSheet })),
);

const FriendLookupSheet = lazy(() =>
    import('./friends/FriendLookupSheet').then((module) => ({ default: module.FriendLookupSheet })),
);
const FriendsView = lazy(() =>
    import('./friends/FriendsView').then((module) => ({ default: module.FriendsView })),
);
const ProfileSheet = lazy(() =>
    import('./profile/ProfileSheet').then((module) => ({ default: module.ProfileSheet })),
);
const QRScannerSheet = lazy(() =>
    import('./friends/QRScannerSheet').then((module) => ({ default: module.QRScannerSheet })),
);
const ReportFlow = lazy(() =>
    import('./report/ReportFlow').then((module) => ({ default: module.ReportFlow })),
);
const SettingsSheet = lazy(() =>
    import('./settings/SettingsSheet').then((module) => ({ default: module.SettingsSheet })),
);
const StudentCaseView = lazy(() =>
    import('./cases/StudentCaseView').then((module) => ({ default: module.StudentCaseView })),
);
const WellnessView = lazy(() =>
    import('./wellness/WellnessView').then((module) => ({ default: module.WellnessView })),
);

type StudentTab = 'home' | 'wellness' | 'friends';

const CASES_POLL_BASE_MS = 15_000;
const CASES_POLL_STEP_MS = 15_000;
const CASES_POLL_MAX_MS = 60_000;
const VISIBILITY_RESYNC_MIN_AGE_MS = 8_000;
const PASSCODE_HIDDEN_AUTOLOCK_MS = 30_000;
const PASSCODE_IDLE_AUTOLOCK_MS = 10 * 60_000;
const PASSCODE_IDLE_RESET_THROTTLE_MS = 15_000;
const EMPTY_CASES: CaseItem[] = [];
const EMPTY_STRING_SET: ReadonlySet<string> = new Set();

const TABS: ReadonlyArray<{ id: StudentTab; label: string; icon: LucideIcon }> = [
    { id: 'home', label: 'Báo cáo', icon: ShieldHalf },
    { id: 'wellness', label: 'Cảm xúc', icon: HeartPulse },
    { id: 'friends', label: 'Bạn bè', icon: Users },
];

interface OpenCaseState {
    id: string;
    initial?: CaseItem;
}

interface StudentHistoryNavState {
    userId: string;
    tab: StudentTab;
    caseId: string | null;
    mobileThreadOpen?: boolean;
}

interface StudentAppProps {
    user: UserProfile;
    onUserUpdated: (user: UserProfile) => void;
    onLogout: () => void;
    loggingOut: boolean;
    isOffline?: boolean;
    themeToggle?: ReactNode;
}

function upsertCase(list: CaseItem[], item: CaseItem): CaseItem[] {
    return list.some((existing) => existing.id === item.id)
        ? list.map((existing) => (existing.id === item.id ? item : existing))
        : [item, ...list];
}

interface FriendCodeSearchFormProps {
    className: string;
    inputAriaLabel: string;
    qrAriaLabel: string;
    qrTitle: string;
    resetKey: string;
    onLookupCode: (code: string) => void;
    onQrAction: () => void;
}

const FriendCodeSearchForm = memo(function FriendCodeSearchForm({
    className,
    inputAriaLabel,
    qrAriaLabel,
    qrTitle,
    resetKey,
    onLookupCode,
    onQrAction,
}: FriendCodeSearchFormProps) {
    const [query, setQuery] = useState('');
    const [errorMessage, setErrorMessage] = useState<string | null>(null);
    const previousResetKeyRef = useRef(resetKey);

    useEffect(() => {
        if (previousResetKeyRef.current !== resetKey) {
            previousResetKeyRef.current = resetKey;
            setQuery('');
            setErrorMessage(null);
        }
    }, [resetKey]);

    const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
        event.preventDefault();
        const trimmed = query.trim();
        if (!trimmed) {
            setErrorMessage(null);
            return;
        }
        const parsed = parseFriendCodeInput(trimmed);
        if (!parsed) {
            setErrorMessage('Mã kết bạn không hợp lệ.');
            return;
        }
        setErrorMessage(null);
        setQuery('');
        onLookupCode(parsed);
    };

    return (
        <form className={className} onSubmit={handleSubmit} noValidate>
            <div className="st-friend-search-row">
                <div className="st-friend-search-field">
                    <Search size={15} className="st-friend-search-icon" aria-hidden="true" />
                    <input
                        type="search"
                        className={`st-friend-search-input${query.trim() ? ' has-submit' : ''}`}
                        placeholder="ID kết bạn…"
                        aria-label={inputAriaLabel}
                        value={query}
                        autoCapitalize="characters"
                        autoComplete="off"
                        spellCheck={false}
                        enterKeyHint="search"
                        onChange={(event) => {
                            setQuery(event.target.value);
                            if (errorMessage) setErrorMessage(null);
                        }}
                    />
                    {query.trim() ? (
                        <button
                            type="submit"
                            className="st-friend-search-submit"
                            aria-label="Tìm mã kết bạn"
                        >
                            <ArrowRight size={15} aria-hidden="true" />
                        </button>
                    ) : null}
                </div>
                <button
                    type="button"
                    className="st-icon-btn st-friend-qr-btn"
                    aria-label={qrAriaLabel}
                    title={qrTitle}
                    onClick={onQrAction}
                >
                    <QrCode size={18} aria-hidden="true" />
                </button>
            </div>
            {errorMessage ? (
                <p className="st-friend-search-error" role="alert">
                    {errorMessage}
                </p>
            ) : null}
        </form>
    );
});

export function StudentApp({
    user,
    onUserUpdated,
    onLogout,
    loggingOut,
    isOffline = false,
    themeToggle,
}: StudentAppProps) {
    const { supportsQRScanning } = useDeviceCapabilities();
    const [tab, setTab] = useState<StudentTab>('home');
    const [mountedTabs, setMountedTabs] = useState<ReadonlySet<StudentTab>>(
        () => new Set<StudentTab>(['home']),
    );
    const desktopNavRef = useRef<HTMLElement>(null);
    const mobileTabbarRef = useRef<HTMLElement>(null);
    const desktopNavIndicatorRef = useSlidingIndicator(desktopNavRef, tab);
    const mobileTabIndicatorRef = useSlidingIndicator(mobileTabbarRef, tab);
    const [cases, setCases] = useState<CaseItem[]>([]);
    const [casesLoading, setCasesLoading] = useState(true);
    const [casesError, setCasesError] = useState<string | null>(null);
    const [openCase, setOpenCase] = useState<OpenCaseState | null>(null);
    const [reportLaunch, setReportLaunch] = useState<ReportLaunch | null>(null);
    const [settingsOpen, setSettingsOpen] = useState(false);
    const [profileOpen, setProfileOpen] = useState(false);
    const [profileInitialShowQR, setProfileInitialShowQR] = useState(false);
    const [scannerOpen, setScannerOpen] = useState(false);
    const [lookupCode, setLookupCode] = useState<string | null>(null);
    const [passcodeUnlocked, setPasscodeUnlocked] = useState(false);
    const [friendsPasscodeOpen, setFriendsPasscodeOpen] = useState(false);
    const [casesPasscodeOpen, setCasesPasscodeOpen] = useState(false);
    const [activeFriendChatId, setActiveFriendChatId] = useState<string | null>(null);
    const [activeFriendChatNonce, setActiveFriendChatNonce] = useState(0);
    const [activeWHO5Handoff, setActiveWHO5Handoff] = useState<WHO5ChatHandoff | null>(null);
    const [friendsRefreshNonce, setFriendsRefreshNonce] = useState(0);
    const [mobileFriendsThreadOpen, setMobileFriendsThreadOpen] = useState(false);
    const mobileFriendsThreadOpenRef = useRef(false);
    mobileFriendsThreadOpenRef.current = mobileFriendsThreadOpen;
    const [closeMobileThreadNonce, setCloseMobileThreadNonce] = useState(0);
    const companionSessionRef = useRef<CompanionSessionSnapshot>(EMPTY_COMPANION_SESSION);
    const [unreadFriendIds, setUnreadFriendIds] = useState<Set<string>>(() => new Set());
    const [unreadCaseIds, setUnreadCaseIds] = useState<Set<string>>(() => new Set());
    const [caseSyncNonce, setCaseSyncNonce] = useState(0);
    const [toastNotification, setToastNotification] = useState<InAppToastNotification | null>(null);
    const [friendSseConnected, setFriendSseConnected] = useState(false);
    const [friendSseReconnecting, setFriendSseReconnecting] = useState(false);
    const [friendSseGracePending, setFriendSseGracePending] = useState(
        () => Boolean(apiClient.getToken()) && !user.has_passcode,
    );
    const [caseSseConnected, setCaseSseConnected] = useState(false);
    const [caseSseGracePending, setCaseSseGracePending] = useState(() => Boolean(apiClient.getToken()));
    const previousUserIdRef = useRef(user.id);
    const passcodeUnlockedRef = useRef(false);
    const pendingFriendChatIdRef = useRef<string | null>(null);
    const pendingWHO5HandoffRef = useRef<WHO5ChatHandoff | null>(null);
    const pendingLookupCodeRef = useRef<string | null>(null);
    const pendingScannerOpenRef = useRef(false);
    const pendingProfileOpenRef = useRef<'profile' | 'qr' | null>(null);
    const pendingCaseRef = useRef<OpenCaseState | null>(null);
    const activeViewedFriendIdRef = useRef<string | null>(null);
    const seenFriendLastMessageAtRef = useRef<Map<string, string>>(new Map());
    const friendSsePausedAtRef = useRef<number | null>(user.has_passcode ? Date.now() : null);
    const externalFriendSseListenerRef = useRef<{
        onEvent: (event: FriendSSEEvent) => void;
        onResync?: () => void;
    } | null>(null);
    const userPrefsRef = useRef(user.prefs);
    userPrefsRef.current = user.prefs;
    const casesAbortRef = useRef<AbortController | null>(null);
    const casesForegroundPendingRef = useRef(false);
    const casesDeferredRefreshRef = useRef(false);
    const casesMutationEpochRef = useRef(0);
    const casesRef = useRef<CaseItem[]>(cases);
    casesRef.current = cases;
    const openCaseRef = useRef<OpenCaseState | null>(openCase);
    openCaseRef.current = openCase;
    const tabRef = useRef<StudentTab>(tab);
    tabRef.current = tab;
    const lastFriendshipRefreshAtRef = useRef(0);
    const caseDraftsRef = useRef<Map<string, string>>(new Map());
    const lastFetchedAtRef = useRef(0);
    const unchangedPollsRef = useRef(0);
    const applyingHistoryStateRef = useRef(false);
    const replaceNextHistoryRef = useRef(false);

    usePageEntrance(`${tab}:${openCase?.id ?? ''}`);

    const abortCasesLoad = useCallback(() => {
        const active = casesAbortRef.current;
        casesAbortRef.current = null;
        casesForegroundPendingRef.current = false;
        casesDeferredRefreshRef.current = false;
        active?.abort();
    }, []);

    const loadCases = useCallback(async (mode: 'foreground' | 'background' = 'foreground'): Promise<boolean> => {
        if (mode === 'background' && casesForegroundPendingRef.current) {
            casesDeferredRefreshRef.current = true;
            return false;
        }
        casesAbortRef.current?.abort();
        const controller = new AbortController();
        casesAbortRef.current = controller;
        const epochAtStart = casesMutationEpochRef.current;
        let shouldRunDeferredRefresh = false;
        if (mode === 'foreground') {
            casesForegroundPendingRef.current = true;
            casesDeferredRefreshRef.current = false;
            setCasesLoading(true);
            setCasesError(null);
            unchangedPollsRef.current = 0;
        }
        try {
            const loaded = (await apiClient.listStudentCases(controller.signal)) ?? [];
            if (controller.signal.aborted || epochAtStart !== casesMutationEpochRef.current) return false;
            lastFetchedAtRef.current = Date.now();
            const unchanged = areCaseListsEqual(casesRef.current, loaded);
            if (!unchanged) {
                casesRef.current = loaded;
                setCases(loaded);
                unchangedPollsRef.current = 0;
            } else if (mode === 'background') {
                unchangedPollsRef.current += 1;
            }
            setCasesError(null);
            if (mode === 'foreground' && casesDeferredRefreshRef.current) {
                shouldRunDeferredRefresh = true;
            }
            return !unchanged;
        } catch (error) {
            if (controller.signal.aborted) return false;
            if (mode === 'foreground') {
                setCasesError(error instanceof ApiError ? error.message : 'Không tải được hồ sơ.');
                shouldRunDeferredRefresh = casesDeferredRefreshRef.current &&
                    casesRef.current.length > 0 && error instanceof ApiError && error.code === 'network';
            } else {
                unchangedPollsRef.current += 1;
            }
            return false;
        } finally {
            if (casesAbortRef.current === controller) {
                casesAbortRef.current = null;
                if (mode === 'foreground') {
                    casesForegroundPendingRef.current = false;
                    casesDeferredRefreshRef.current = false;
                }
                setCasesLoading(false);
                if (shouldRunDeferredRefresh && passcodeUnlockedRef.current) {
                    void loadCases('background');
                }
            }
        }
    }, []);

    useEffect(() => {
        if (previousUserIdRef.current !== user.id) {
            previousUserIdRef.current = user.id;
            casesMutationEpochRef.current += 1;
            abortCasesLoad();
            clearQRCodeCache();
            terminateSharedQRWorker();
            setTab('home');
            setMountedTabs(new Set<StudentTab>(['home']));
            casesRef.current = [];
            setCases([]);
            setCasesError(null);
            setOpenCase(null);
            setCaseSyncNonce(0);
            setReportLaunch(null);
            setSettingsOpen(false);
            passcodeUnlockedRef.current = false;
            setPasscodeUnlocked(false);
            setFriendsPasscodeOpen(false);
            pendingFriendChatIdRef.current = null;
            pendingWHO5HandoffRef.current = null;
            pendingLookupCodeRef.current = null;
            pendingScannerOpenRef.current = false;
            pendingProfileOpenRef.current = null;
            setCasesPasscodeOpen(false);
            pendingCaseRef.current = null;
            setActiveFriendChatId(null);
            setActiveWHO5Handoff(null);
            setProfileOpen(false);
            setProfileInitialShowQR(false);
            setScannerOpen(false);
            setLookupCode(null);
            setMobileFriendsThreadOpen(false);
            companionSessionRef.current = EMPTY_COMPANION_SESSION;
            setUnreadFriendIds(new Set());
            setUnreadCaseIds(new Set());
            setToastNotification(null);
            activeViewedFriendIdRef.current = null;
            seenFriendLastMessageAtRef.current.clear();
            friendSsePausedAtRef.current = user.has_passcode ? Date.now() : null;
            caseDraftsRef.current.clear();
            unchangedPollsRef.current = 0;
            lastFetchedAtRef.current = 0;
        }
    }, [abortCasesLoad, user.has_passcode, user.id]);

    const canViewCases = passcodeUnlocked && previousUserIdRef.current === user.id;
    useEffect(() => {
        if (!canViewCases) return;
        void loadCases();
        return () => abortCasesLoad();
    }, [abortCasesLoad, canViewCases, loadCases, user.id]);

    const openCaseCount = useMemo(() => canViewCases ? cases.filter(isCaseOpen).length : 0, [canViewCases, cases]);
    const hasOpenCases = openCaseCount > 0;
    const isHomeList = tab === 'home' && openCase === null;
    const suppressCasePolling = caseSseConnected || caseSseGracePending;

    useEffect(() => {
        if (!canViewCases || !isHomeList || suppressCasePolling) return;
        let cancelled = false;
        let timerId: number | null = null;

        const clearTimer = () => {
            if (timerId !== null) {
                window.clearTimeout(timerId);
                timerId = null;
            }
        };

        const nextPollDelayMs = () => {
            const base = !hasOpenCases
                ? CASES_POLL_MAX_MS
                : Math.min(CASES_POLL_MAX_MS, CASES_POLL_BASE_MS + unchangedPollsRef.current * CASES_POLL_STEP_MS);
            return applyPollJitter(base);
        };

        const scheduleNextPoll = () => {
            clearTimer();
            if (cancelled || document.visibilityState !== 'visible' || navigator.onLine === false) {
                return;
            }
            timerId = window.setTimeout(() => {
                timerId = null;
                if (cancelled) return;
                if (document.visibilityState === 'visible' && navigator.onLine !== false && !casesAbortRef.current) {
                    void loadCases('background').finally(() => {
                        if (!cancelled) scheduleNextPoll();
                    });
                    return;
                }
                scheduleNextPoll();
            }, nextPollDelayMs());
        };

        const wakeAndSync = () => {
            if (cancelled || document.visibilityState !== 'visible' || navigator.onLine === false) {
                clearTimer();
                return;
            }
            unchangedPollsRef.current = 0;
            const elapsed = Date.now() - lastFetchedAtRef.current;
            if (elapsed >= VISIBILITY_RESYNC_MIN_AGE_MS && !casesAbortRef.current) {
                clearTimer();
                void loadCases('background').finally(() => {
                    if (!cancelled) scheduleNextPoll();
                });
                return;
            }
            scheduleNextPoll();
        };

        const handleOffline = () => {
            clearTimer();
        };

        document.addEventListener('visibilitychange', wakeAndSync);
        window.addEventListener('online', wakeAndSync);
        window.addEventListener('offline', handleOffline);
        scheduleNextPoll();

        return () => {
            cancelled = true;
            clearTimer();
            document.removeEventListener('visibilitychange', wakeAndSync);
            window.removeEventListener('online', wakeAndSync);
            window.removeEventListener('offline', handleOffline);
        };
    }, [canViewCases, hasOpenCases, isHomeList, loadCases, suppressCasePolling]);

    useEffect(() => {
        if (tab !== 'friends') {
            setActiveFriendChatId(null);
        }
    }, [tab]);

    useEffect(() => {
        if (tab === 'friends' && !passcodeUnlocked) {
            return;
        }
        setMountedTabs((prev) => {
            if (prev.has(tab)) {
                return prev;
            }
            const next = new Set(prev);
            next.add(tab);
            return next;
        });
    }, [passcodeUnlocked, tab]);

    useEffect(() => {
        if (passcodeUnlocked) {
            return;
        }
        setMountedTabs((prev) => {
            if (!prev.has('friends')) {
                return prev;
            }
            const next = new Set(prev);
            next.delete('friends');
            return next;
        });
    }, [passcodeUnlocked]);

    const selectTab = useCallback(
        (next: StudentTab) => {
            if (next === 'friends' && !passcodeUnlocked) {
                pendingFriendChatIdRef.current = null;
                pendingLookupCodeRef.current = null;
                pendingScannerOpenRef.current = false;
                pendingProfileOpenRef.current = null;
                setFriendsPasscodeOpen(true);
                return;
            }
            if (next !== 'friends') {
                pendingLookupCodeRef.current = null;
                pendingScannerOpenRef.current = false;
                pendingProfileOpenRef.current = null;
                setFriendsPasscodeOpen(false);
                setActiveFriendChatId(null);
            }
            if (next === 'home') setOpenCase(null);
            if (next !== tab || next === 'home') scrollWorkspaceToTop();
            setTab(next);
        },
        [passcodeUnlocked, tab],
    );

    const handleLookupCode = useCallback((parsed: string) => {
        setProfileOpen(false);
        setProfileInitialShowQR(false);
        setScannerOpen(false);
        if (!passcodeUnlockedRef.current) {
            pendingFriendChatIdRef.current = null;
            pendingScannerOpenRef.current = false;
            pendingProfileOpenRef.current = null;
            pendingLookupCodeRef.current = parsed;
            setLookupCode(null);
            setFriendsPasscodeOpen(true);
            return;
        }
        setLookupCode(parsed);
    }, []);

    const openProfile = useCallback(() => {
        setScannerOpen(false);
        setLookupCode(null);
        if (!passcodeUnlockedRef.current) {
            pendingFriendChatIdRef.current = null;
            pendingLookupCodeRef.current = null;
            pendingScannerOpenRef.current = false;
            pendingProfileOpenRef.current = 'profile';
            setProfileOpen(false);
            setProfileInitialShowQR(false);
            setFriendsPasscodeOpen(true);
            return;
        }
        setProfileInitialShowQR(false);
        setProfileOpen(true);
    }, []);

    const openMyQR = useCallback(() => {
        setScannerOpen(false);
        setLookupCode(null);
        if (!passcodeUnlockedRef.current) {
            pendingFriendChatIdRef.current = null;
            pendingLookupCodeRef.current = null;
            pendingScannerOpenRef.current = false;
            pendingProfileOpenRef.current = 'qr';
            setProfileOpen(false);
            setProfileInitialShowQR(false);
            setFriendsPasscodeOpen(true);
            return;
        }
        setProfileInitialShowQR(true);
        setProfileOpen(true);
    }, []);

    const openScanner = useCallback(() => {
        if (!supportsQRScanning) {
            openMyQR();
            return;
        }
        if (!passcodeUnlockedRef.current) {
            pendingFriendChatIdRef.current = null;
            pendingLookupCodeRef.current = null;
            pendingProfileOpenRef.current = null;
            pendingScannerOpenRef.current = true;
            setProfileOpen(false);
            setProfileInitialShowQR(false);
            setLookupCode(null);
            setFriendsPasscodeOpen(true);
            return;
        }
        void import('./friends/FriendLookupSheet').catch(() => {});
        setProfileOpen(false);
        setLookupCode(null);
        setScannerOpen(true);
    }, [openMyQR, supportsQRScanning]);

    const handleDetectedQRCode = useCallback((code: string) => {
        setScannerOpen(false);
        if (!passcodeUnlockedRef.current) {
            pendingFriendChatIdRef.current = null;
            pendingScannerOpenRef.current = false;
            pendingProfileOpenRef.current = null;
            pendingLookupCodeRef.current = code;
            setLookupCode(null);
            setFriendsPasscodeOpen(true);
            return;
        }
        void apiClient.lookupFriend(code).catch(() => {});
        setLookupCode(code);
    }, []);

    const handleOpenFriendChat = useCallback((friendshipId: string) => {
        setLookupCode(null);
        setProfileOpen(false);
        setProfileInitialShowQR(false);
        setScannerOpen(false);
        if (passcodeUnlockedRef.current) {
            setUnreadFriendIds((current) => {
                if (!current.has(friendshipId)) return current;
                const next = new Set(current);
                next.delete(friendshipId);
                return next;
            });
            setActiveFriendChatId(friendshipId);
            setActiveFriendChatNonce((count) => count + 1);
            const alreadyOnFriendsTab = tabRef.current === 'friends';
            setTab('friends');
            if (
                alreadyOnFriendsTab &&
                Date.now() - lastFriendshipRefreshAtRef.current > 1500
            ) {
                lastFriendshipRefreshAtRef.current = Date.now();
                setFriendsRefreshNonce((count) => count + 1);
            }
            scrollWorkspaceToTop();
            return;
        }
        pendingLookupCodeRef.current = null;
        pendingScannerOpenRef.current = false;
        pendingProfileOpenRef.current = null;
        pendingFriendChatIdRef.current = friendshipId;
        setFriendsPasscodeOpen(true);
    }, []);

    const handleOpenCompanion = useCallback((handoff?: WHO5ChatHandoff) => {
        setLookupCode(null);
        setProfileOpen(false);
        setProfileInitialShowQR(false);
        setScannerOpen(false);
        if (passcodeUnlockedRef.current) {
            setActiveWHO5Handoff(handoff ?? null);
            setActiveFriendChatId(AI_COMPANION_THREAD_ID);
            setActiveFriendChatNonce((count) => count + 1);
            setTab('friends');
            scrollWorkspaceToTop();
            return;
        }
        pendingLookupCodeRef.current = null;
        pendingScannerOpenRef.current = false;
        pendingProfileOpenRef.current = null;
        pendingFriendChatIdRef.current = AI_COMPANION_THREAD_ID;
        pendingWHO5HandoffRef.current = handoff ?? null;
        setFriendsPasscodeOpen(true);
    }, []);

    const handleWHO5HandoffConsumed = useCallback(() => {
        setActiveWHO5Handoff(null);
    }, []);

    const handleFriendsUnlocked = useCallback(() => {
        const targetFriendId = pendingFriendChatIdRef.current;
        const targetWHO5Handoff = pendingWHO5HandoffRef.current;
        const targetLookupCode = pendingLookupCodeRef.current;
        const shouldOpenScanner = pendingScannerOpenRef.current;
        const targetProfileOpen = pendingProfileOpenRef.current;
        pendingFriendChatIdRef.current = null;
        pendingWHO5HandoffRef.current = null;
        pendingLookupCodeRef.current = null;
        pendingScannerOpenRef.current = false;
        pendingProfileOpenRef.current = null;
        passcodeUnlockedRef.current = true;
        setPasscodeUnlocked(true);
        setFriendsPasscodeOpen(false);
        if (targetProfileOpen) {
            setProfileInitialShowQR(targetProfileOpen === 'qr');
            setProfileOpen(true);
            return;
        }
        if (targetLookupCode) {
            setLookupCode(targetLookupCode);
            return;
        }
        if (shouldOpenScanner) {
            if (supportsQRScanning) {
                void import('./friends/FriendLookupSheet').catch(() => {});
                setScannerOpen(true);
            } else {
                openMyQR();
            }
            return;
        }
        if (targetFriendId) {
            setUnreadFriendIds((current) => {
                if (!current.has(targetFriendId)) return current;
                const next = new Set(current);
                next.delete(targetFriendId);
                return next;
            });
            setActiveFriendChatId(targetFriendId);
            setActiveFriendChatNonce((count) => count + 1);
            if (targetFriendId === AI_COMPANION_THREAD_ID && targetWHO5Handoff) {
                setActiveWHO5Handoff(targetWHO5Handoff);
            }
        }
        setTab('friends');
        scrollWorkspaceToTop();
    }, [openMyQR, supportsQRScanning]);

    const handlePasscodeUnlocked = useCallback(() => {
        passcodeUnlockedRef.current = true;
        setPasscodeUnlocked(true);
    }, []);

    const handleLockPasscode = useCallback(() => {
        apiClient.clearResponseCache();
        clearQRCodeCache();
        terminateSharedQRWorker();
        abortCasesLoad();
        replaceNextHistoryRef.current = true;
        casesRef.current = [];
        setCases([]);
        setCasesError(null);
        setCasesLoading(true);
        setOpenCase(null);
        openCaseRef.current = null;
        setCaseSyncNonce(0);
        pendingCaseRef.current = null;
        pendingFriendChatIdRef.current = null;
        pendingWHO5HandoffRef.current = null;
        pendingLookupCodeRef.current = null;
        pendingScannerOpenRef.current = false;
        pendingProfileOpenRef.current = null;
        setCasesPasscodeOpen(false);
        passcodeUnlockedRef.current = false;
        friendSsePausedAtRef.current = Date.now();
        setPasscodeUnlocked(false);
        setMountedTabs((prev) => {
            if (!prev.has('friends')) {
                return prev;
            }
            const next = new Set(prev);
            next.delete('friends');
            return next;
        });
        setFriendsPasscodeOpen(false);
        setActiveFriendChatId(null);
        setActiveWHO5Handoff(null);
        setMobileFriendsThreadOpen(false);
        setLookupCode(null);
        setScannerOpen(false);
        setProfileOpen(false);
        setProfileInitialShowQR(false);
        setSettingsOpen(false);
        setReportLaunch(null);
        caseDraftsRef.current.clear();
        companionSessionRef.current = EMPTY_COMPANION_SESSION;
        setToastNotification(null);
    }, [abortCasesLoad]);

    const shouldWatchHiddenIdle = passcodeUnlocked || reportLaunch !== null;

    useEffect(() => {
        if (!shouldWatchHiddenIdle) return;
        let locked = false;
        let hiddenTimer: number | null = null;
        let idleTimer: number | null = null;
        let hiddenAt: number | null =
            document.visibilityState !== 'visible' ? Date.now() : null;
        let lastActivityAt = Date.now();
        let lastIdleTimerScheduledAt = 0;

        const clearHiddenTimer = () => {
            if (hiddenTimer !== null) {
                window.clearTimeout(hiddenTimer);
                hiddenTimer = null;
            }
        };

        const clearIdleTimer = () => {
            if (idleTimer !== null) {
                window.clearTimeout(idleTimer);
                idleTimer = null;
            }
        };

        const triggerAutoLock = () => {
            if (locked) return;
            locked = true;
            clearHiddenTimer();
            clearIdleTimer();
            if (passcodeUnlockedRef.current) {
                handleLockPasscode();
            } else {
                setReportLaunch(null);
            }
        };

        const checkAutoLockElapsed = (now: number): boolean => {
            if (locked) return true;
            if (hiddenAt !== null && now - hiddenAt >= PASSCODE_HIDDEN_AUTOLOCK_MS) {
                triggerAutoLock();
                return true;
            }
            if (now - lastActivityAt >= PASSCODE_IDLE_AUTOLOCK_MS) {
                triggerAutoLock();
                return true;
            }
            return false;
        };

        const scheduleIdleTimer = (now: number) => {
            clearIdleTimer();
            const remaining = Math.max(0, PASSCODE_IDLE_AUTOLOCK_MS - (now - lastActivityAt));
            lastIdleTimerScheduledAt = now;
            idleTimer = window.setTimeout(() => {
                idleTimer = null;
                const fireNow = Date.now();
                if (!checkAutoLockElapsed(fireNow)) {
                    scheduleIdleTimer(fireNow);
                }
            }, remaining);
        };

        const scheduleHiddenTimer = (now: number) => {
            clearHiddenTimer();
            if (hiddenAt === null) {
                hiddenAt = now;
            }
            const remaining = Math.max(0, PASSCODE_HIDDEN_AUTOLOCK_MS - (now - hiddenAt));
            hiddenTimer = window.setTimeout(() => {
                hiddenTimer = null;
                const fireNow = Date.now();
                if (checkAutoLockElapsed(fireNow)) {
                    return;
                }
                if (document.visibilityState !== 'visible' && hiddenAt !== null) {
                    scheduleHiddenTimer(fireNow);
                }
            }, remaining);
        };

        const resetIdleTimer = (force = false) => {
            const now = Date.now();
            if (checkAutoLockElapsed(now)) {
                return;
            }
            lastActivityAt = now;
            if (
                !force &&
                lastIdleTimerScheduledAt > 0 &&
                now - lastIdleTimerScheduledAt < PASSCODE_IDLE_RESET_THROTTLE_MS
            ) {
                return;
            }
            scheduleIdleTimer(now);
        };

        const handleUserActivity = () => {
            resetIdleTimer(false);
        };

        const handlePageHide = () => {
            const now = Date.now();
            if (checkAutoLockElapsed(now)) {
                return;
            }
            if (hiddenAt === null) {
                hiddenAt = now;
            }
            scheduleHiddenTimer(now);
        };

        const handleWakeCheck = () => {
            const now = Date.now();
            if (checkAutoLockElapsed(now)) {
                return;
            }
            if (document.visibilityState === 'visible') {
                const wasHidden = hiddenAt !== null;
                hiddenAt = null;
                clearHiddenTimer();
                if (wasHidden) {
                    resetIdleTimer(true);
                } else {
                    scheduleIdleTimer(now);
                }
            }
        };

        const handleVisibilityChange = () => {
            const now = Date.now();
            if (document.visibilityState !== 'visible') {
                if (checkAutoLockElapsed(now)) {
                    return;
                }
                if (hiddenAt === null) {
                    hiddenAt = now;
                }
                scheduleHiddenTimer(now);
            } else {
                if (checkAutoLockElapsed(now)) {
                    return;
                }
                hiddenAt = null;
                clearHiddenTimer();
                resetIdleTimer(true);
            }
        };

        document.addEventListener('visibilitychange', handleVisibilityChange);
        window.addEventListener('focus', handleWakeCheck);
        window.addEventListener('pageshow', handleWakeCheck);
        window.addEventListener('pagehide', handlePageHide);
        window.addEventListener('pointerdown', handleUserActivity, { capture: true, passive: true });
        window.addEventListener('keydown', handleUserActivity, { capture: true });
        if (hiddenAt !== null) {
            scheduleHiddenTimer(Date.now());
        }
        resetIdleTimer(true);

        return () => {
            locked = true;
            clearHiddenTimer();
            clearIdleTimer();
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            window.removeEventListener('focus', handleWakeCheck);
            window.removeEventListener('pageshow', handleWakeCheck);
            window.removeEventListener('pagehide', handlePageHide);
            window.removeEventListener('pointerdown', handleUserActivity, { capture: true });
            window.removeEventListener('keydown', handleUserActivity, { capture: true });
        };
    }, [handleLockPasscode, shouldWatchHiddenIdle]);

    const casesUnlockSucceededRef = useRef(false);

    const clearCasesPasscodePrompt = useCallback(() => {
        pendingCaseRef.current = null;
        setCasesPasscodeOpen(false);
    }, []);

    const handleCloseCasesPasscode = useCallback(() => {
        const unlocked = casesUnlockSucceededRef.current;
        casesUnlockSucceededRef.current = false;
        clearCasesPasscodePrompt();
        if (unlocked || typeof window === 'undefined' || !window.history?.replaceState) {
            return;
        }
        const currentState = window.history.state as {
            kebenStudent?: Partial<StudentHistoryNavState>;
        } | null;
        const prevNav = currentState?.kebenStudent;
        const visibleTab = tabRef.current;
        const visibleCaseId = visibleTab === 'home' ? (openCaseRef.current?.id ?? null) : null;
        const visibleMobileThreadOpen =
            visibleTab === 'friends' && passcodeUnlockedRef.current && mobileFriendsThreadOpenRef.current;
        if (
            prevNav &&
            prevNav.userId === user.id &&
            (prevNav.tab !== visibleTab ||
                prevNav.caseId !== visibleCaseId ||
                Boolean(prevNav.mobileThreadOpen) !== visibleMobileThreadOpen)
        ) {
            const syncedNav: StudentHistoryNavState = {
                userId: user.id,
                tab: visibleTab,
                caseId: visibleCaseId,
                ...(visibleMobileThreadOpen ? { mobileThreadOpen: true } : {}),
            };
            window.history.replaceState({ kebenStudent: syncedNav }, '');
        }
    }, [clearCasesPasscodePrompt, user.id]);

    const handleMarkCaseRead = useCallback((caseId: string) => {
        setUnreadCaseIds((current) => {
            if (!current.has(caseId)) return current;
            const next = new Set(current);
            next.delete(caseId);
            return next;
        });
        setToastNotification((current) =>
            current?.kind === 'case' && current.targetId === caseId ? null : current,
        );
    }, []);

    const handleCaseDeleted = useCallback((deletedId: string) => {
        caseDraftsRef.current.delete(deletedId);
        handleMarkCaseRead(deletedId);
        if (pendingCaseRef.current?.id === deletedId) {
            pendingCaseRef.current = null;
        }
        if (!passcodeUnlockedRef.current) return;
        casesMutationEpochRef.current += 1;
        abortCasesLoad();
        setCasesLoading(false);
        setCases((prev) => {
            const next = prev.filter((item) => item.id !== deletedId);
            casesRef.current = next;
            return next;
        });
        setOpenCase((current) => (current?.id === deletedId ? null : current));
    }, [abortCasesLoad, handleMarkCaseRead]);

    const openCaseOrUnlock = useCallback((target: OpenCaseState) => {
        if (passcodeUnlockedRef.current) {
            openCaseRef.current = target;
            setOpenCase(target);
            scrollWorkspaceToTop();
        } else {
            pendingCaseRef.current = target;
            setCasesPasscodeOpen(true);
        }
    }, []);

    const handleMarkFriendRead = useCallback((friendshipId: string) => {
        setUnreadFriendIds((current) => {
            if (!current.has(friendshipId)) return current;
            const next = new Set(current);
            next.delete(friendshipId);
            return next;
        });
    }, []);

    const handleActiveFriendThreadChange = useCallback((threadId: string | null) => {
        activeViewedFriendIdRef.current = threadId;
    }, []);

    const registerExternalFriendSse = useCallback(
        (listener: { onEvent: (event: FriendSSEEvent) => void; onResync?: () => void } | null) => {
            externalFriendSseListenerRef.current = listener;
        },
        [],
    );

    const handleOpenToastNotification = useCallback(
        (toast: InAppToastNotification) => {
            setToastNotification(null);
            if (toast.kind === 'friend') {
                handleOpenFriendChat(toast.targetId);
            } else {
                setTab('home');
                const matched = casesRef.current.find((item) => item.id === toast.targetId);
                openCaseOrUnlock({ id: toast.targetId, initial: matched });
            }
        },
        [handleOpenFriendChat, openCaseOrUnlock],
    );

    const handleLogout = useCallback(() => {
        clearQRCodeCache();
        terminateSharedQRWorker();
        onLogout();
    }, [onLogout]);

    useEffect(() => {
        const detachUnlock = initSoundUnlockListeners();
        return () => {
            detachUnlock();
            clearQRCodeCache();
            terminateSharedQRWorker();
        };
    }, []);

    useEffect(() => {
        syncActiveSoundPreferences(user.id, user.prefs?.notification_sound_off);
    }, [user.id, user.prefs?.notification_sound_off]);

    useEffect(() => {
        void syncExistingWebPushSubscription(apiClient);
    }, [user.id]);

    const visibleUnreadCaseCount = canViewCases ? unreadCaseIds.size : 0;
    const visibleUnreadFriendCount = passcodeUnlocked ? unreadFriendIds.size : 0;

    useEffect(() => {
        if (typeof document === 'undefined') {
            return;
        }
        const totalUnread = visibleUnreadFriendCount + visibleUnreadCaseCount;
        document.title = totalUnread > 0 ? `(${totalUnread}) Kề Bên` : 'Kề Bên';
        return () => {
            document.title = 'Kề Bên';
        };
    }, [visibleUnreadCaseCount, visibleUnreadFriendCount]);

    useEffect(() => {
        if (typeof window === 'undefined') {
            return;
        }
        const params = new URLSearchParams(window.location.search);
        const threadParam = params.get('thread');
        const caseParam = params.get('case');
        if (threadParam || caseParam) {
            window.history.replaceState(window.history.state, '', window.location.pathname);
            if (threadParam) {
                handleOpenFriendChat(threadParam);
            } else if (caseParam) {
                setTab('home');
                openCaseOrUnlock({ id: caseParam });
            }
        }
        if (!('serviceWorker' in navigator)) {
            return;
        }
        const onMessage = (event: MessageEvent) => {
            const data = event.data as {
                type?: string;
                thread_id?: string;
                case_id?: string;
            } | null;
            if (!data || data.type !== 'keben-push-navigate') {
                return;
            }
            if (data.thread_id) {
                handleOpenFriendChat(data.thread_id);
            } else if (data.case_id) {
                setTab('home');
                const matched = casesRef.current.find((item) => item.id === data.case_id);
                openCaseOrUnlock({ id: data.case_id, initial: matched });
            }
        };
        navigator.serviceWorker.addEventListener('message', onMessage);
        return () => {
            navigator.serviceWorker.removeEventListener('message', onMessage);
        };
    }, [handleOpenFriendChat, openCaseOrUnlock]);

    const reconcileFriendsUnread = useCallback((friends: FriendEntry[]) => {
        const acceptedIds = new Set<string>();
        const newlyUnread: string[] = [];
        const pausedAt = friendSsePausedAtRef.current;
        for (const entry of friends) {
            if (entry.status !== 'accepted') {
                continue;
            }
            acceptedIds.add(entry.friendship_id);
            const lastAt = entry.last_message_at;
            if (!lastAt) {
                continue;
            }
            const prevSeen = seenFriendLastMessageAtRef.current.get(entry.friendship_id);
            seenFriendLastMessageAtRef.current.set(entry.friendship_id, lastAt);
            if (
                entry.last_message_recalled ||
                activeViewedFriendIdRef.current === entry.friendship_id
            ) {
                continue;
            }
            const lastMs = Date.parse(lastAt);
            if (prevSeen !== undefined) {
                const prevMs = Date.parse(prevSeen);
                if (
                    lastAt !== prevSeen &&
                    (Number.isNaN(prevMs) || Number.isNaN(lastMs) || lastMs > prevMs)
                ) {
                    newlyUnread.push(entry.friendship_id);
                }
            } else if (pausedAt !== null && !Number.isNaN(lastMs) && lastMs > pausedAt) {
                newlyUnread.push(entry.friendship_id);
            }
        }
        friendSsePausedAtRef.current = null;
        setUnreadFriendIds((current) => {
            let changed = false;
            const next = new Set<string>();
            for (const id of current) {
                if (acceptedIds.has(id)) {
                    next.add(id);
                } else {
                    changed = true;
                }
            }
            for (const id of newlyUnread) {
                if (!next.has(id)) {
                    next.add(id);
                    changed = true;
                }
            }
            return changed ? next : current;
        });
    }, []);

    const shouldConnectFriendSse = !user.has_passcode || passcodeUnlocked;

    useEffect(() => {
        if (!passcodeUnlocked || tabRef.current === 'friends' || !apiClient.getToken()) {
            return;
        }
        let cancelled = false;
        const controller = new AbortController();
        void apiClient
            .listFriends(controller.signal, { skipCache: true })
            .then((loaded) => {
                if (!cancelled && !controller.signal.aborted) {
                    reconcileFriendsUnread(loaded);
                }
            })
            .catch(() => {});
        return () => {
            cancelled = true;
            controller.abort();
        };
    }, [passcodeUnlocked, reconcileFriendsUnread, user.id]);

    useEffect(() => {
        const token = apiClient.getToken();
        if (!token || !shouldConnectFriendSse) {
            if (!shouldConnectFriendSse && friendSsePausedAtRef.current === null) {
                friendSsePausedAtRef.current = Date.now();
            }
            setFriendSseConnected(false);
            setFriendSseReconnecting(false);
            setFriendSseGracePending(false);
            return;
        }
        let disposed = false;
        let hasConnectedOnce = false;
        let sawDisruption = false;
        let disconnectFriends: (() => void) | null = null;
        setFriendSseGracePending(true);
        let graceTimerId: number | null = window.setTimeout(() => {
            graceTimerId = null;
            if (!disposed) {
                setFriendSseGracePending(false);
            }
        }, 2500);

        const clearGrace = () => {
            if (graceTimerId !== null) {
                window.clearTimeout(graceTimerId);
                graceTimerId = null;
            }
        };

        void import('../../shared/api/sse')
            .then(({ connectFriendEvents }) => {
                if (disposed) {
                    return;
                }
                disconnectFriends = connectFriendEvents(
                    token,
                    (event) => {
                        if (disposed) return;
                        externalFriendSseListenerRef.current?.onEvent(event);
                        if (event.type === 'friend_message') {
                            if (event.message.created_at) {
                                seenFriendLastMessageAtRef.current.set(
                                    event.friendship_id,
                                    event.message.created_at,
                                );
                            }
                            if (!event.message.is_mine && !event.message.recalled) {
                                const targetId = event.friendship_id;
                                const isVisible =
                                    typeof document === 'undefined' || document.visibilityState === 'visible';
                                const isViewingThisThread =
                                    isVisible &&
                                    tabRef.current === 'friends' &&
                                    passcodeUnlockedRef.current &&
                                    activeViewedFriendIdRef.current === targetId;
                                if (isViewingThisThread) {
                                    playNotificationSound('pop');
                                    return;
                                }
                                setUnreadFriendIds((current) => {
                                    if (current.has(targetId)) return current;
                                    const next = new Set(current);
                                    next.add(targetId);
                                    return next;
                                });
                                const discreet =
                                    !passcodeUnlockedRef.current ||
                                    userPrefsRef.current?.discreet_notifications === true;
                                const sender = event.message.sender_name?.trim() || 'Bạn bè';
                                const bodyPreview = event.message.body?.trim() || 'Đã gửi một tin nhắn mới.';
                                const toastTitle = discreet ? 'Kề Bên' : sender;
                                const toastBody = discreet ? 'Bạn có tin nhắn mới.' : bodyPreview;
                                playNotificationSound('notify');
                                if (isVisible) {
                                    setToastNotification({
                                        id: `friend-${event.message.id}`,
                                        kind: 'friend',
                                        targetId,
                                        title: toastTitle,
                                        body: toastBody,
                                        avatarInitial: discreet ? '' : Array.from(sender)[0] || '',
                                    });
                                } else {
                                    showDesktopNotification(toastTitle, {
                                        body: toastBody,
                                        tag: `keben-friend-${targetId}`,
                                        onClick: () => {
                                            if (disposed) return;
                                            handleOpenFriendChat(targetId);
                                        },
                                    });
                                }
                            }
                        } else if (event.type === 'friendship_updated' && event.action === 'removed') {
                            seenFriendLastMessageAtRef.current.delete(event.friendship_id);
                            setUnreadFriendIds((current) => {
                                if (!current.has(event.friendship_id)) return current;
                                const next = new Set(current);
                                next.delete(event.friendship_id);
                                return next;
                            });
                        }
                    },
                    (status: SSEConnectionStatus, reason?: string) => {
                        if (disposed) return;
                        if (status === 'unauthorized') {
                            apiClient.expireSession(
                                token,
                                reason === 'account_disabled' ? 'Tài khoản đã bị khóa.' : undefined,
                            );
                        }
                        const isConnected = status === 'connected';
                        setFriendSseConnected(isConnected);
                        setFriendSseReconnecting(status === 'reconnecting');
                        if (status !== 'connecting') {
                            clearGrace();
                            setFriendSseGracePending(false);
                        }
                        if (status === 'reconnecting' || status === 'disconnected') {
                            sawDisruption = true;
                        } else if (status === 'connected') {
                            if (hasConnectedOnce || sawDisruption) {
                                externalFriendSseListenerRef.current?.onResync?.();
                            }
                            hasConnectedOnce = true;
                            sawDisruption = false;
                        }
                    },
                );
            })
            .catch(() => {
                if (!disposed) {
                    clearGrace();
                    setFriendSseConnected(false);
                    setFriendSseReconnecting(false);
                    setFriendSseGracePending(false);
                }
            });

        return () => {
            disposed = true;
            clearGrace();
            setFriendSseConnected(false);
            setFriendSseReconnecting(false);
            setFriendSseGracePending(false);
            disconnectFriends?.();
        };
    }, [handleOpenFriendChat, shouldConnectFriendSse, user.id]);

    useEffect(() => {
        const token = apiClient.getToken();
        if (!token) {
            setCaseSseConnected(false);
            setCaseSseGracePending(false);
            return;
        }
        let disposed = false;
        let disconnectCases: (() => void) | null = null;
        setCaseSseGracePending(true);
        let caseGraceTimerId: number | null = window.setTimeout(() => {
            caseGraceTimerId = null;
            if (!disposed) {
                setCaseSseGracePending(false);
            }
        }, 2500);

        const clearCaseGrace = () => {
            if (caseGraceTimerId !== null) {
                window.clearTimeout(caseGraceTimerId);
                caseGraceTimerId = null;
            }
        };

        let hasCasesConnectedOnce = false;
        let sawCasesDisruption = false;
        void import('../../shared/api/sse')
            .then(({ connectStudentCaseEvents }) => {
                if (disposed) {
                    return;
                }
                disconnectCases = connectStudentCaseEvents(
                    token,
                    (event) => {
                        if (disposed) return;
                        if (event.type === 'resync') {
                            if (passcodeUnlockedRef.current) {
                                if (openCaseRef.current !== null) {
                                    setCaseSyncNonce((count) => count + 1);
                                }
                                void loadCases('background');
                            }
                            return;
                        }
                        if (event.type === 'case_deleted' && event.case_id) {
                            handleCaseDeleted(event.case_id);
                            return;
                        }
                        if (passcodeUnlockedRef.current) {
                            if (openCaseRef.current?.id === event.case_id) {
                                setCaseSyncNonce((count) => count + 1);
                            }
                            void loadCases('background');
                        }
                        if (event.type === 'case_message' && event.sender_role !== 'student' && event.case_id) {
                            const isVisible =
                                typeof document === 'undefined' || document.visibilityState === 'visible';
                            const isViewingCase =
                                isVisible &&
                                tabRef.current === 'home' &&
                                passcodeUnlockedRef.current &&
                                openCaseRef.current?.id === event.case_id;
                            if (isViewingCase) {
                                return;
                            }
                            setUnreadCaseIds((current) => {
                                if (current.has(event.case_id)) return current;
                                const next = new Set(current);
                                next.add(event.case_id);
                                return next;
                            });
                            playNotificationSound('notify');
                            if (isVisible) {
                                setToastNotification({
                                    id: `case-${event.case_id}-${event.created_at}`,
                                    kind: 'case',
                                    targetId: event.case_id,
                                    title: 'Kề Bên',
                                    body: 'Bạn có phản hồi mới.',
                                });
                            } else {
                                showDesktopNotification('Kề Bên', {
                                    body: 'Bạn có phản hồi mới.',
                                    tag: `keben-case-${event.case_id}`,
                                    onClick: () => {
                                        if (disposed) return;
                                        setTab('home');
                                        const matched = casesRef.current.find((item) => item.id === event.case_id);
                                        openCaseOrUnlock({ id: event.case_id, initial: matched });
                                    },
                                });
                            }
                        }
                    },
                    (status: SSEConnectionStatus, reason?: string) => {
                        if (disposed) return;
                        if (status === 'unauthorized') {
                            apiClient.expireSession(
                                token,
                                reason === 'account_disabled' ? 'Tài khoản đã bị khóa.' : undefined,
                            );
                            return;
                        }
                        setCaseSseConnected(status === 'connected');
                        if (status !== 'connecting') {
                            clearCaseGrace();
                            setCaseSseGracePending(false);
                        }
                        if (status === 'reconnecting' || status === 'disconnected') {
                            sawCasesDisruption = true;
                        } else if (status === 'connected') {
                            if (hasCasesConnectedOnce || sawCasesDisruption) {
                                if (passcodeUnlockedRef.current) {
                                    void loadCases('background');
                                    if (openCaseRef.current !== null) {
                                        setCaseSyncNonce((count) => count + 1);
                                    }
                                }
                            }
                            hasCasesConnectedOnce = true;
                            sawCasesDisruption = false;
                        }
                    },
                );
            })
            .catch(() => {
                if (!disposed) {
                    clearCaseGrace();
                    setCaseSseConnected(false);
                    setCaseSseGracePending(false);
                }
            });

        return () => {
            disposed = true;
            clearCaseGrace();
            setCaseSseConnected(false);
            setCaseSseGracePending(false);
            disconnectCases?.();
        };
    }, [handleCaseDeleted, loadCases, openCaseOrUnlock, user.id]);

    useEffect(() => {
        if (typeof window === 'undefined' || !window.history?.pushState) {
            return;
        }
        const handlePopState = (event: PopStateEvent) => {
            const state = event.state as {
                kebenStudent?: Partial<StudentHistoryNavState>;
            } | null;
            const nav = state?.kebenStudent;
            if (!nav || nav.userId !== user.id) {
                clearCasesPasscodePrompt();
                if (tabRef.current !== 'home' || openCaseRef.current !== null) {
                    applyingHistoryStateRef.current = true;
                    setTab('home');
                    setOpenCase(null);
                }
                return;
            }
            const nextTab: StudentTab =
                nav.tab === 'wellness' || (nav.tab === 'friends' && passcodeUnlockedRef.current)
                    ? nav.tab
                    : 'home';
            const nextCaseId = nextTab === 'home' && nav.caseId ? nav.caseId : null;
            const nextMobileThreadOpen = nextTab === 'friends' && Boolean(nav.mobileThreadOpen);
            const currentCaseId = openCaseRef.current?.id ?? null;
            if (!nextCaseId) clearCasesPasscodePrompt();
            if (
                tabRef.current === nextTab &&
                currentCaseId === nextCaseId &&
                mobileFriendsThreadOpenRef.current === nextMobileThreadOpen
            ) {
                return;
            }
            if (
                tabRef.current === 'friends' &&
                nextTab === 'friends' &&
                mobileFriendsThreadOpenRef.current &&
                !nextMobileThreadOpen
            ) {
                applyingHistoryStateRef.current = true;
                setMobileFriendsThreadOpen(false);
                setCloseMobileThreadNonce((count) => count + 1);
                return;
            }
            applyingHistoryStateRef.current = tabRef.current !== nextTab || currentCaseId !== null ||
                (nextCaseId !== null && passcodeUnlockedRef.current);
            setTab(nextTab);
            if (nextCaseId) {
                const matched = casesRef.current.find((item) => item.id === nextCaseId);
                openCaseOrUnlock({ id: nextCaseId, initial: matched });
            } else {
                setOpenCase(null);
            }
        };
        window.addEventListener('popstate', handlePopState);
        return () => window.removeEventListener('popstate', handlePopState);
    }, [clearCasesPasscodePrompt, openCaseOrUnlock, user.id]);

    useEffect(() => {
        if (typeof window === 'undefined' || !window.history?.pushState) {
            return;
        }
        if (applyingHistoryStateRef.current) {
            applyingHistoryStateRef.current = false;
            replaceNextHistoryRef.current = false;
            return;
        }
        const shouldReplace = replaceNextHistoryRef.current;
        replaceNextHistoryRef.current = false;
        const currentState = window.history.state as {
            kebenStudent?: Partial<StudentHistoryNavState>;
        } | null;
        const nextMobileThreadOpen = tab === 'friends' && passcodeUnlocked && mobileFriendsThreadOpen;
        const nextNav: StudentHistoryNavState = {
            userId: user.id,
            tab,
            caseId: tab === 'home' ? (openCase?.id ?? null) : null,
            ...(nextMobileThreadOpen ? { mobileThreadOpen: true } : {}),
        };
        const prevNav = currentState?.kebenStudent;
        if (!prevNav || prevNav.userId !== user.id) {
            window.history.replaceState({ kebenStudent: nextNav }, '');
            return;
        }
        if (
            prevNav.tab === nextNav.tab &&
            prevNav.caseId === nextNav.caseId &&
            Boolean(prevNav.mobileThreadOpen) === nextMobileThreadOpen
        ) {
            return;
        }
        if (shouldReplace) {
            window.history.replaceState({ kebenStudent: nextNav }, '');
            return;
        }
        window.history.pushState({ kebenStudent: nextNav }, '');
    }, [mobileFriendsThreadOpen, openCase?.id, passcodeUnlocked, tab, user.id]);

    const handleCompanionSessionChange = useCallback((next: CompanionSessionSnapshot) => {
        if (!passcodeUnlockedRef.current) {
            return;
        }
        companionSessionRef.current = next;
    }, []);

    const handleOpenCasesPasscode = useCallback(() => {
        setCasesPasscodeOpen(true);
    }, []);

    const handleDismissToast = useCallback(() => {
        setToastNotification(null);
    }, []);

    const handleMobileThreadOpenChange = useCallback((open: boolean) => {
        setMobileFriendsThreadOpen(open);
    }, []);

    const handleCaseCreated = useCallback((created: CaseItem) => {
        casesMutationEpochRef.current += 1;
        abortCasesLoad();
        setCasesLoading(false);
        setCases((prev) => {
            const next = upsertCase(prev, created);
            casesRef.current = next;
            return next;
        });
    }, [abortCasesLoad]);

    const handleCaseUpdated = useCallback((updated: CaseItem) => {
        casesMutationEpochRef.current += 1;
        abortCasesLoad();
        setCasesLoading(false);
        setCases((prev) => {
            const next = upsertCase(prev, updated);
            casesRef.current = next;
            return next;
        });
    }, [abortCasesLoad]);

    const openCaseFromReport = useCallback((created: CaseItem) => {
        casesMutationEpochRef.current += 1;
        abortCasesLoad();
        setCasesLoading(false);
        setCases((prev) => {
            const next = upsertCase(prev, created);
            casesRef.current = next;
            return next;
        });
        setReportLaunch(null);
        setTab('home');
        openCaseOrUnlock({ id: created.id, initial: created });
    }, [abortCasesLoad, openCaseOrUnlock]);

    const handleOpenCase = useCallback((item: CaseItem) => {
        openCaseOrUnlock({ id: item.id, initial: item });
    }, [openCaseOrUnlock]);

    const handleRetryCases = useCallback(() => {
        void loadCases();
    }, [loadCases]);

    const handleCloseOpenCase = useCallback(() => {
        setOpenCase(null);
    }, []);

    const handleOpenDefaultReport = useCallback(() => {
        setReportLaunch({ isWitness: false, imminentDanger: false, description: '' });
    }, []);

    const handleTriggerRedReport = useCallback(() => {
        setReportLaunch({ isWitness: false, imminentDanger: true, description: '' });
    }, []);

    const handleOpenPrefilledReport = useCallback((prefilledDescription: string) => {
        setReportLaunch({
            isWitness: false,
            imminentDanger: false,
            description: prefilledDescription,
        });
    }, []);

    const handleOpenCasesTab = useCallback(() => {
        selectTab('home');
    }, [selectTab]);

    const handleFriendshipChanged = useCallback(() => {
        if (tabRef.current === 'friends' && passcodeUnlockedRef.current) {
            lastFriendshipRefreshAtRef.current = Date.now();
            setFriendsRefreshNonce((count) => count + 1);
        }
    }, []);

    const handleCloseReport = useCallback(() => {
        setReportLaunch(null);
    }, []);

    const handleCloseSettings = useCallback(() => {
        setSettingsOpen(false);
    }, []);

    const handleCloseProfile = useCallback(() => {
        setProfileOpen(false);
        setProfileInitialShowQR(false);
    }, []);

    const handleCloseScanner = useCallback(() => {
        setScannerOpen(false);
    }, []);

    const handleCloseLookup = useCallback(() => {
        setLookupCode(null);
    }, []);

    const handleCloseFriendsPasscode = useCallback(() => {
        setFriendsPasscodeOpen(false);
        pendingFriendChatIdRef.current = null;
        pendingWHO5HandoffRef.current = null;
        pendingLookupCodeRef.current = null;
        pendingScannerOpenRef.current = false;
        pendingProfileOpenRef.current = null;
    }, []);

    const handleCasesUnlocked = useCallback(() => {
        casesUnlockSucceededRef.current = true;
        handlePasscodeUnlocked();
        const target = pendingCaseRef.current;
        if (target) openCaseOrUnlock(target);
    }, [handlePasscodeUnlocked, openCaseOrUnlock]);

    const activeTab = TABS.find((item) => item.id === tab) ?? TABS[0];
    const displayName = user.name?.trim() || user.username || 'Bạn';
    const avatarSrc = getAvatarPreset(user.prefs.avatar_id).src;
    const avatarInitial = Array.from(displayName.trim())[0]?.toUpperCase() || '?';
    const isCaseOpenView = tab === 'home' && openCase !== null;
    const isFriendsLockedView = tab === 'friends' && !passcodeUnlocked;
    const isFullBleedChat = (tab === 'friends' && passcodeUnlocked) || isCaseOpenView;
    const qrActionHandler = supportsQRScanning ? openScanner : openMyQR;

    useVisualViewportSync(true);

    const handleCaseDraftChange = useCallback((caseId: string, draft: string) => {
        if (draft) {
            caseDraftsRef.current.set(caseId, draft);
        } else {
            caseDraftsRef.current.delete(caseId);
        }
    }, []);

    const shouldMountWellness = mountedTabs.has('wellness') || tab === 'wellness';
    const shouldMountFriends = passcodeUnlocked && (mountedTabs.has('friends') || tab === 'friends');

    const content: ReactNode = (
        <>
            <div
                className="st-tab-pane"
                hidden={tab !== 'home'}
                inert={tab !== 'home' || undefined}
            >
                {canViewCases && openCase ? (
                    <SectionErrorBoundary resetKey={openCase.id} label="hồ sơ" onDismiss={handleCloseOpenCase}>
                        <Suspense fallback={<Spinner label="Đang tải hồ sơ…" />}>
                            <StudentCaseView
                                key={openCase.id}
                                caseId={openCase.id}
                                initialCase={openCase.initial ?? cases.find((item) => item.id === openCase.id)}
                                initialDraft={caseDraftsRef.current.get(openCase.id) ?? ''}
                                onDraftChange={handleCaseDraftChange}
                                onBack={handleCloseOpenCase}
                                onCaseUpdated={handleCaseUpdated}
                                onCaseDeleted={handleCaseDeleted}
                                caseSyncNonce={caseSyncNonce}
                                sseConnected={suppressCasePolling}
                                onCaseRead={handleMarkCaseRead}
                                active={tab === 'home'}
                            />
                        </Suspense>
                    </SectionErrorBoundary>
                ) : (
                    <StudentHome
                        user={user}
                        cases={canViewCases ? cases : EMPTY_CASES}
                        unreadCaseIds={canViewCases ? unreadCaseIds : EMPTY_STRING_SET}
                        loading={casesLoading}
                        error={casesError}
                        onRetry={handleRetryCases}
                        onOpenReport={setReportLaunch}
                        onOpenCase={handleOpenCase}
                        casesUnlocked={canViewCases}
                        onUnlockCases={handleOpenCasesPasscode}
                        onLockCases={handleLockPasscode}
                    />
                )}
            </div>

            {shouldMountWellness ? (
                <div
                    className="st-tab-pane"
                    hidden={tab !== 'wellness'}
                    inert={tab !== 'wellness' || undefined}
                >
                    <SectionErrorBoundary resetKey="wellness" label="mục Cảm xúc">
                        <Suspense fallback={<Spinner label="Đang tải…" />}>
                            <WellnessView
                                user={user}
                                onUserUpdated={onUserUpdated}
                                passcodeUnlocked={passcodeUnlocked}
                                onPasscodeUnlocked={handlePasscodeUnlocked}
                                onPasscodeLocked={handleLockPasscode}
                                onOpenCompanion={handleOpenCompanion}
                                onOpenReport={handleOpenDefaultReport}
                                active={tab === 'wellness'}
                            />
                        </Suspense>
                    </SectionErrorBoundary>
                </div>
            ) : null}

            {shouldMountFriends ? (
                <div
                    className="st-tab-pane"
                    hidden={tab !== 'friends'}
                    inert={tab !== 'friends' || undefined}
                >
                    <SectionErrorBoundary resetKey="friends" label="mục Bạn bè">
                        <Suspense fallback={<Spinner label="Đang tải bạn bè…" />}>
                            <FriendsView
                                user={user}
                                active={tab === 'friends'}
                                initialFriendId={activeFriendChatId}
                                initialFriendNonce={activeFriendChatNonce}
                                refreshNonce={friendsRefreshNonce}
                                companionSession={companionSessionRef.current}
                                onCompanionSessionChange={handleCompanionSessionChange}
                                who5Handoff={activeWHO5Handoff}
                                onWHO5HandoffConsumed={handleWHO5HandoffConsumed}
                                onLock={handleLockPasscode}
                                onOpenProfile={openProfile}
                                onShowMyQR={openMyQR}
                                onOpenScanner={openScanner}
                                canScanQR={supportsQRScanning}
                                onSearchCode={handleLookupCode}
                                onUserUpdated={onUserUpdated}
                                onTriggerRedReport={handleTriggerRedReport}
                                onOpenReport={handleOpenPrefilledReport}
                                onOpenCases={handleOpenCasesTab}
                                externalSseEnabled
                                externalSseConnected={friendSseConnected}
                                externalSseReconnecting={friendSseReconnecting}
                                externalSseGracePending={friendSseGracePending}
                                registerExternalFriendSse={registerExternalFriendSse}
                                unreadFriendIds={unreadFriendIds}
                                onActiveThreadChange={handleActiveFriendThreadChange}
                                onMobileThreadOpenChange={handleMobileThreadOpenChange}
                                closeMobileThreadNonce={closeMobileThreadNonce}
                                onFriendRead={handleMarkFriendRead}
                                onFriendsLoaded={reconcileFriendsUnread}
                            />
                        </Suspense>
                    </SectionErrorBoundary>
                </div>
            ) : tab === 'friends' ? (
                <div className="st-tab-pane">
                    <div className="st-page st-page--narrow">
                        <section className="st-friends-locked" aria-labelledby="st-friends-locked-title">
                            <span className="st-friends-locked-icon" aria-hidden="true">
                                <Lock size={24} />
                            </span>
                            <h1 className="st-friends-locked-title" id="st-friends-locked-title">
                                Bạn bè đang khóa
                            </h1>
                            <p className="st-muted st-friends-locked-copy">
                                {user.has_passcode ? 'Nhập mã 4 số để mở.' : 'Tạo mã 4 số để khóa.'}
                            </p>
                            <button
                                type="button"
                                className="st-btn st-btn--primary st-btn--lg"
                                aria-label="Mở khóa bằng mã 4 chữ số"
                                onClick={() => setFriendsPasscodeOpen(true)}
                            >
                                <Lock size={17} aria-hidden="true" />
                                Mở khóa
                            </button>
                        </section>
                    </div>
                </div>
            ) : null}
        </>
    );

    return (
        <div
            className={`st-app${isFullBleedChat ? ' st-app--fullbleed' : ''}${
                isCaseOpenView ? ' st-app--case-open' : ''
            }${
                tab === 'friends' && passcodeUnlocked && mobileFriendsThreadOpen
                    ? ' st-app--friends-thread-open'
                    : ''
            }`}
        >
            <a className="skip-link" href="#st-main">
                Bỏ qua điều hướng
            </a>
            <div className={`st-shell${isFullBleedChat ? ' st-shell--fullbleed' : ''}`}>
                <aside className="st-sidebar" aria-label="Điều hướng chính">
                    <div className="st-brand">
                        <span className="st-brand-mark">
                            <KeBenBrandIcon size={22} />
                        </span>
                        <span className="st-brand-name">Kề Bên</span>
                    </div>

                    <FriendCodeSearchForm
                        className="st-friend-search"
                        inputAriaLabel="Tìm ID người dùng"
                        qrAriaLabel={supportsQRScanning ? 'Quét mã QR' : 'Hiện mã QR của tôi'}
                        qrTitle={supportsQRScanning ? 'Quét mã QR' : 'Hiện mã QR của tôi'}
                        resetKey={user.id}
                        onLookupCode={handleLookupCode}
                        onQrAction={qrActionHandler}
                    />

                    <nav ref={desktopNavRef} className="st-nav" aria-label="Danh mục chính">
                        <span
                            ref={desktopNavIndicatorRef}
                            className="sliding-indicator st-nav-indicator"
                            aria-hidden="true"
                        />
                        {TABS.map((item) => {
                            const isActive = tab === item.id;
                            const descId =
                                item.id === 'home' && (visibleUnreadCaseCount > 0 || openCaseCount > 0)
                                    ? 'st-nav-home-desc'
                                    : item.id === 'friends' && (!passcodeUnlocked || visibleUnreadFriendCount > 0)
                                      ? 'st-nav-friends-desc'
                                      : undefined;
                            return (
                                <button
                                    key={item.id}
                                    type="button"
                                    data-indicator-key={item.id}
                                    className="st-nav-item"
                                    aria-current={isActive ? 'page' : undefined}
                                    aria-describedby={descId}
                                    onClick={() => selectTab(item.id)}
                                >
                                    <span className="st-nav-icon">
                                        <item.icon size={19} strokeWidth={1.85} aria-hidden="true" />
                                    </span>
                                    <span className="st-nav-label">{item.label}</span>
                                    {item.id === 'home' && (visibleUnreadCaseCount > 0 || openCaseCount > 0) ? (
                                        <span className="st-nav-badge st-mono" aria-hidden="true">
                                            {visibleUnreadCaseCount > 0 ? visibleUnreadCaseCount : openCaseCount}
                                        </span>
                                    ) : item.id === 'friends' && visibleUnreadFriendCount > 0 ? (
                                        <span className="st-nav-badge st-mono" aria-hidden="true">
                                            {visibleUnreadFriendCount}
                                        </span>
                                    ) : item.id === 'friends' && !passcodeUnlocked ? (
                                        <span className="st-nav-lock" aria-hidden="true">
                                            <Lock size={14} />
                                        </span>
                                    ) : null}
                                </button>
                            );
                        })}
                    </nav>

                    <div className="st-sidebar-footer">
                        <button type="button" className="st-account" onClick={openProfile}>
                            <span className="st-avatar" aria-hidden="true">
                                {avatarSrc ? <img src={avatarSrc} alt="" /> : avatarInitial}
                            </span>
                            <span className="st-account-meta">
                                <span className="st-account-name">{displayName}</span>
                            </span>
                            <ChevronRight size={16} className="st-account-chevron" aria-hidden="true" />
                        </button>
                        <div className="st-sidebar-actions">
                            <button
                                type="button"
                                className="st-btn st-btn--ghost st-sidebar-settings"
                                onClick={() => setSettingsOpen(true)}
                            >
                                <Settings size={17} aria-hidden="true" />
                                Cài đặt
                            </button>
                            {themeToggle}
                        </div>
                    </div>
                </aside>

                <div className="st-column">
                    <header className="st-topbar">
                        <button
                            type="button"
                            className="st-icon-btn"
                            onClick={() => setSettingsOpen(true)}
                            aria-label="Cài đặt"
                        >
                            <Settings size={19} aria-hidden="true" />
                        </button>
                        <span className="st-topbar-title" aria-hidden={tab === 'home' ? true : undefined}>
                            {tab === 'home' ? '' : activeTab.label}
                        </span>
                        <span className="st-topbar-end">
                            <button
                                type="button"
                                className="st-topbar-profile"
                                onClick={openProfile}
                                aria-label="Hồ sơ của bạn"
                            >
                                {avatarSrc ? <img src={avatarSrc} alt="" /> : <span aria-hidden="true">{avatarInitial}</span>}
                            </button>
                            {themeToggle}
                        </span>
                    </header>

                    {tab === 'friends' && !passcodeUnlocked ? (
                        <FriendCodeSearchForm
                            className="st-mobile-friend-bar"
                            inputAriaLabel="Tìm nhanh ID người dùng"
                            qrAriaLabel={supportsQRScanning ? 'Mở máy quét mã QR' : 'Hiện mã QR của tôi'}
                            qrTitle={supportsQRScanning ? 'Quét mã QR' : 'Hiện mã QR của tôi'}
                            resetKey={user.id}
                            onLookupCode={handleLookupCode}
                            onQrAction={qrActionHandler}
                        />
                    ) : null}

                    {isOffline ? (
                        <div className="st-offline-banner" role="status" aria-live="polite">
                            <ShieldPose pose="umbrella" size={36} />
                            <span>Đang ngoại tuyến</span>
                        </div>
                    ) : null}

                    <main
                        id="st-main"
                        className={`st-main${isFullBleedChat ? ' st-main--fullbleed' : ''}${
                            isFriendsLockedView ? ' st-main--centered' : ''
                        }`}
                        tabIndex={-1}
                    >
                        <div data-page-enter>{content}</div>
                    </main>
                </div>
            </div>

            <span id="st-nav-home-desc" className="sr-only">
                {[
                    visibleUnreadCaseCount > 0 ? `${visibleUnreadCaseCount} hồ sơ có phản hồi mới` : '',
                    openCaseCount > 0 ? `${openCaseCount} hồ sơ đang mở` : '',
                ]
                    .filter(Boolean)
                    .join(', ')}
            </span>
            <span id="st-nav-friends-desc" className="sr-only">
                {[
                    visibleUnreadFriendCount > 0 ? `${visibleUnreadFriendCount} cuộc trò chuyện có tin nhắn mới` : '',
                    !passcodeUnlocked ? 'Đang khóa bằng mã 4 chữ số' : '',
                ]
                    .filter(Boolean)
                    .join(', ')}
            </span>

            <nav ref={mobileTabbarRef} className="st-tabbar" aria-label="Thanh điều hướng nhanh" data-covers-scroll-end>
                <span
                    ref={mobileTabIndicatorRef}
                    className="sliding-indicator st-tab-indicator"
                    aria-hidden="true"
                />
                {TABS.map((item) => {
                    const isActive = tab === item.id;
                    const descId =
                        item.id === 'home' && (visibleUnreadCaseCount > 0 || openCaseCount > 0)
                            ? 'st-nav-home-desc'
                            : item.id === 'friends' && (!passcodeUnlocked || visibleUnreadFriendCount > 0)
                              ? 'st-nav-friends-desc'
                              : undefined;
                    return (
                        <button
                            key={item.id}
                            type="button"
                            data-indicator-key={item.id}
                            className="st-tab"
                            aria-current={isActive ? 'page' : undefined}
                            aria-describedby={descId}
                            onClick={() => selectTab(item.id)}
                        >
                            <span className="st-tab-icon-wrap" aria-hidden="true">
                                <item.icon size={21} strokeWidth={1.85} />
                                {item.id === 'home' && (visibleUnreadCaseCount > 0 || openCaseCount > 0) ? (
                                    <span className="st-tab-badge st-mono">
                                        {visibleUnreadCaseCount > 0 ? visibleUnreadCaseCount : openCaseCount}
                                    </span>
                                ) : item.id === 'friends' && visibleUnreadFriendCount > 0 ? (
                                    <span className="st-tab-badge st-mono">{visibleUnreadFriendCount}</span>
                                ) : item.id === 'friends' && !passcodeUnlocked ? (
                                    <span className="st-tab-lock">
                                        <Lock size={10} />
                                    </span>
                                ) : null}
                            </span>
                            {item.label}
                        </button>
                    );
                })}
            </nav>

            <NotificationBanner
                item={toastNotification}
                onOpen={handleOpenToastNotification}
                onDismiss={handleDismissToast}
            />

            {reportLaunch ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey="report"
                    label="biểu mẫu báo cáo"
                    onDismiss={handleCloseReport}
                >
                    <Suspense fallback={<div className="st-suspense-toast" role="status">Đang mở báo cáo…</div>}>
                        <ReportFlow
                            launch={reportLaunch}
                            onClose={handleCloseReport}
                            onCaseCreated={handleCaseCreated}
                            onOpenCase={openCaseFromReport}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : null}

            {settingsOpen ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey="settings"
                    label="cài đặt"
                    onDismiss={handleCloseSettings}
                >
                    <Suspense fallback={<div className="st-suspense-toast" role="status">Đang mở cài đặt…</div>}>
                        <SettingsSheet
                            user={user}
                            passcodeLocked={Boolean(user.has_passcode && !passcodeUnlocked)}
                            onPasscodeUnlocked={handlePasscodeUnlocked}
                            onClose={handleCloseSettings}
                            onUserUpdated={onUserUpdated}
                            onLogout={handleLogout}
                            loggingOut={loggingOut}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : null}

            {profileOpen && passcodeUnlocked ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey="profile"
                    label="hồ sơ"
                    onDismiss={handleCloseProfile}
                >
                    <Suspense fallback={<div className="st-suspense-toast" role="status">Đang mở hồ sơ…</div>}>
                        <ProfileSheet
                            user={user}
                            initialShowQR={profileInitialShowQR}
                            canScanQR={supportsQRScanning}
                            onClose={handleCloseProfile}
                            onOpenScanner={openScanner}
                            onUserUpdated={onUserUpdated}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : null}

            {scannerOpen && supportsQRScanning && passcodeUnlocked ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey="scanner"
                    label="máy quét QR"
                    onDismiss={handleCloseScanner}
                >
                    <Suspense fallback={<div className="st-suspense-toast" role="status">Đang mở máy quét…</div>}>
                        <QRScannerSheet
                            canScanQR={supportsQRScanning}
                            onClose={handleCloseScanner}
                            onDetectedCode={handleDetectedQRCode}
                            onShowMyQR={openMyQR}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : null}

            {lookupCode && passcodeUnlocked ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey={lookupCode}
                    label="tìm bạn bè"
                    onDismiss={handleCloseLookup}
                >
                    <Suspense fallback={<div className="st-suspense-toast" role="status">Đang tìm kiếm…</div>}>
                        <FriendLookupSheet
                            key={lookupCode}
                            code={lookupCode}
                            canScanQR={supportsQRScanning}
                            onClose={handleCloseLookup}
                            onOpenScanner={openScanner}
                            onShowMyQR={openMyQR}
                            onOpenFriendChat={handleOpenFriendChat}
                            onFriendshipChanged={handleFriendshipChanged}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : null}

            {friendsPasscodeOpen ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey="passcode"
                    label="mã khóa"
                    onDismiss={handleCloseFriendsPasscode}
                >
                    <Suspense fallback={<div className="st-suspense-toast" role="status">Đang mở khóa…</div>}>
                        <PasscodeSheet
                            mode={user.has_passcode ? 'unlock' : 'setup'}
                            reason={user.has_passcode ? 'Nhập mã 4 số để mở.' : undefined}
                            onClose={handleCloseFriendsPasscode}
                            onUnlocked={handleFriendsUnlocked}
                            onUserUpdated={onUserUpdated}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : null}

            {casesPasscodeOpen ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey="cases-passcode"
                    label="mã khóa hồ sơ"
                    onDismiss={handleCloseCasesPasscode}
                >
                    <Suspense fallback={<div className="st-suspense-toast" role="status">Đang tải…</div>}>
                        <PasscodeSheet
                            mode={user.has_passcode ? 'unlock' : 'setup'}
                            reason={user.has_passcode ? 'Nhập mã 4 số để xem hồ sơ báo cáo.' : undefined}
                            onClose={handleCloseCasesPasscode}
                            onUnlocked={handleCasesUnlocked}
                            onUserUpdated={onUserUpdated}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : null}
        </div>
    );
}
