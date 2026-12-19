import { ShieldPose } from '../../../shared/components/ShieldPose';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useSlidingIndicator } from '../../../shared/components/ui/useSlidingIndicator';
import {
    AlertCircle,
    BarChart3,
    Bell,
    BellOff,
    BellRing,
    Building2,
    Inbox,
    LogOut,
    Menu,
    MessageSquare,
    RefreshCw,
    ShieldAlert,
    Users,
    Volume2,
    VolumeX,
    WifiOff,
    X,
} from 'lucide-react';
import type { SSEConnectionStatus } from '../../../shared/api/sse';
import type { WebPushPermissionState } from '../../../shared/notifications/webPush';
import {
    formatSchoolDisplay,
    resolveSchoolName,
    type CaseSSEEvent,
    type School,
    type UserProfile,
} from '../../../shared/types/api';
import { KeBenBrandMark } from '../../../shared/components/KeBenBrandIcon';
import './AppShell.css';

export type WorkspaceTab = 'cases' | 'analytics' | 'schools' | 'users';

const TAB_ORDER: Record<WorkspaceTab, number> = {
    cases: 0,
    analytics: 1,
    schools: 2,
    users: 3,
};

interface AppShellProps {
    user: UserProfile;
    activeTab: WorkspaceTab;
    onTabChange: (tab: WorkspaceTab) => void;
    schools: School[];
    selectedSchoolId: string;
    onSelectSchool: (schoolId: string) => void;
    sseStatus?: SSEConnectionStatus;
    isOffline?: boolean;
    onRefresh?: () => void;
    onRefreshQueue?: () => void;
    queueCount?: number;
    urgentCount?: number;
    liveAlert?: CaseSSEEvent | null;
    extraRedAlertsCount?: number;
    deletedCaseNotice?: string | null;
    onDismissDeletedCaseNotice?: () => void;
    idleLogoutWarning?: boolean;
    onExtendSession?: () => void;
    schoolsError?: string | null;
    onRetrySchools?: () => void;
    onOpenLiveAlert?: (caseId: string) => void;
    onDismissLiveAlert?: () => void;
    onLogout: () => void;
    loggingOut?: boolean;
    isSoundMuted?: boolean;
    onToggleSoundMute?: () => void;
    pushPermission?: WebPushPermissionState;
    pushSyncFailed?: boolean;
    onEnablePush?: () => void;
    themeToggle?: ReactNode;
    children: ReactNode;
}

const SSE_STATUS_LABELS: Record<SSEConnectionStatus, string> = {
    connecting: 'Đang kết nối…',
    connected: 'Trực tuyến',
    reconnecting: 'Đang kết nối lại…',
    disconnected: 'Mất kết nối',
    unauthorized: 'Phiên hết hạn',
    forbidden: 'Tắt cập nhật trực tiếp',
};

function formatSSEEventSummary(event: CaseSSEEvent): string {
    switch (event.type) {
        case 'red_case_created':
            return 'Vụ việc khẩn mới';
        case 'red_case_escalated':
            return 'Vụ việc lên mức khẩn';
        case 'case_message':
            return 'Tin nhắn mới';
        case 'case_updated':
            return 'Vụ việc vừa cập nhật';
        case 'case_deleted':
            return 'Hồ sơ đã bị xóa';
        default:
            return 'Cập nhật mới';
    }
}

export function AppShell({
    user,
    activeTab,
    onTabChange,
    schools,
    selectedSchoolId,
    onSelectSchool,
    sseStatus = 'disconnected',
    isOffline = false,
    onRefresh,
    onRefreshQueue,
    queueCount,
    urgentCount = 0,
    liveAlert = null,
    extraRedAlertsCount = 0,
    deletedCaseNotice = null,
    onDismissDeletedCaseNotice,
    idleLogoutWarning = false,
    onExtendSession,
    schoolsError = null,
    onRetrySchools,
    onOpenLiveAlert,
    onDismissLiveAlert,
    onLogout,
    loggingOut = false,
    isSoundMuted = false,
    onToggleSoundMute,
    pushPermission = 'unsupported',
    pushSyncFailed = false,
    onEnablePush,
    themeToggle,
    children,
}: AppShellProps) {
    const [mobileMenuOpen, setMobileMenuOpen] = useState(false);
    const mobileMenuButtonRef = useRef<HTMLButtonElement | null>(null);
    const mobileCloseButtonRef = useRef<HTMLButtonElement | null>(null);
    const sidebarRef = useRef<HTMLElement | null>(null);
    const sidebarNavRef = useRef<HTMLElement | null>(null);
    const mainWorkspaceRef = useRef<HTMLElement | null>(null);
    const navIndicator = useSlidingIndicator(sidebarNavRef, activeTab, `${user.role}:${mobileMenuOpen}`);
    const pendingFocusTargetRef = useRef<'menuButton' | 'main' | null>(null);
    const tabHistoryRef = useRef<{
        current: WorkspaceTab;
        previous: WorkspaceTab | null;
    }>({ current: activeTab, previous: null });

    const tabDirection: 'initial' | 'forward' | 'backward' =
        tabHistoryRef.current.current !== activeTab
            ? TAB_ORDER[activeTab] >= TAB_ORDER[tabHistoryRef.current.current]
                ? 'forward'
                : 'backward'
            : tabHistoryRef.current.previous === null
                ? 'initial'
                : TAB_ORDER[activeTab] >= TAB_ORDER[tabHistoryRef.current.previous]
                    ? 'forward'
                    : 'backward';

    useEffect(() => {
        if (tabHistoryRef.current.current !== activeTab) {
            tabHistoryRef.current = {
                previous: tabHistoryRef.current.current,
                current: activeTab,
            };
        }
    }, [activeTab]);

    useEffect(() => {
        if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
            return;
        }
        const mobileQuery = window.matchMedia('(max-width: 960px)');
        if (!mobileQuery) {
            return;
        }
        const handleViewportChange = () => {
            if (!mobileQuery.matches) {
                setMobileMenuOpen(false);
            }
        };
        mobileQuery.addEventListener?.('change', handleViewportChange);
        return () => mobileQuery.removeEventListener?.('change', handleViewportChange);
    }, []);

    useEffect(() => {
        if (!mobileMenuOpen) {
            const focusTarget = pendingFocusTargetRef.current;
            pendingFocusTargetRef.current = null;
            if (focusTarget === 'menuButton') {
                mobileMenuButtonRef.current?.focus();
            } else if (focusTarget === 'main') {
                mainWorkspaceRef.current?.focus();
            }
            return;
        }
        const previousOverflow = document.body.style.overflow;
        document.body.style.overflow = 'hidden';
        mobileCloseButtonRef.current?.focus();
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape') {
                pendingFocusTargetRef.current = 'menuButton';
                setMobileMenuOpen(false);
                return;
            }
            if (event.key !== 'Tab') {
                return;
            }
            const sidebar = sidebarRef.current;
            if (!sidebar) {
                return;
            }
            const focusables = Array.from(
                sidebar.querySelectorAll<HTMLElement>(
                    'a[href], button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), [tabindex]:not([tabindex="-1"])',
                ),
            );
            if (focusables.length === 0) {
                return;
            }
            const first = focusables[0];
            const last = focusables[focusables.length - 1];
            const active = document.activeElement as HTMLElement | null;
            if (event.shiftKey) {
                if (!active || !sidebar.contains(active) || active === first) {
                    event.preventDefault();
                    last.focus();
                }
            } else if (!active || !sidebar.contains(active) || active === last) {
                event.preventDefault();
                first.focus();
            }
        };
        window.addEventListener('keydown', handleKeyDown);
        return () => {
            document.body.style.overflow = previousOverflow;
            window.removeEventListener('keydown', handleKeyDown);
        };
    }, [mobileMenuOpen]);

    const isCounselor = user.role === 'counselor';
    const isSchoolStaff = user.role === 'school_staff';
    const isAdmin = user.role === 'admin';
    const hasLiveEvents = isCounselor || isSchoolStaff;
    const isSchoolContextTab = activeTab === 'cases' || activeTab === 'analytics';
    const isAnalyticsWithoutSchools = activeTab === 'analytics' && schools.length === 0;
    const isAnalyticsWithAutoSchool =
        activeTab === 'analytics' && !selectedSchoolId && schools.length > 0;
    const topbarSchoolValue = isAnalyticsWithoutSchools
        ? ''
        : isAnalyticsWithAutoSchool
            ? schools[0].id
            : selectedSchoolId;
    const showAllSchoolsOption = activeTab !== 'analytics';
    const showSSEForbiddenBanner = hasLiveEvents && sseStatus === 'forbidden';
    const showConnectionBanner =
        isOffline || (hasLiveEvents && (sseStatus === 'disconnected' || sseStatus === 'reconnecting'));
    const connectionBannerMessage = isOffline
        ? 'Mất mạng. Dữ liệu có thể cũ.'
        : sseStatus === 'disconnected'
            ? 'Mất kết nối. Chưa nhận thông báo tự động.'
            : 'Đang kết nối lại thông báo tự động…';
    const casesTabLabel = 'Vụ việc';
    const displayName = user.name?.trim() || user.username?.trim() || 'Người dùng';
    const accountInitial = ([...displayName][0] ?? 'K').toLocaleUpperCase('vi-VN');
    const assignedSchoolLabel =
        resolveSchoolName(user.school_id, schools, user) || user.school_id || 'Chưa gắn';
    const showSchoolSelector =
        isCounselor || (isAdmin && !user.school_id && isSchoolContextTab);
    const showScopedSchoolBadge = !isCounselor && !(isAdmin && !user.school_id);
    const isRedLiveAlert = Boolean(
        liveAlert &&
        (liveAlert.type === 'red_case_created' ||
            liveAlert.type === 'red_case_escalated'),
    );
    const showSchoolsWarningBanner = Boolean(
        schoolsError && isSchoolContextTab && showSchoolSelector,
    );
    const liveAlertSchoolLabel = liveAlert?.school_id
        ? resolveSchoolName(liveAlert.school_id, schools, user) ?? liveAlert.school_id
        : null;
    const liveAlertAnnouncement = liveAlert
        ? [
            formatSSEEventSummary(liveAlert),
            liveAlert.case_code,
            liveAlertSchoolLabel,
            isRedLiveAlert && extraRedAlertsCount > 0
                ? `và ${extraRedAlertsCount} vụ khẩn khác`
                : '',
        ]
            .filter(Boolean)
            .join(' — ')
        : '';

    const closeMobileMenu = () => {
        pendingFocusTargetRef.current = 'menuButton';
        setMobileMenuOpen(false);
    };

    const handleTabSelect = (tab: WorkspaceTab) => {
        if (mobileMenuOpen) {
            pendingFocusTargetRef.current = 'main';
        }
        onTabChange(tab);
        setMobileMenuOpen(false);
    };

    const handleBannerRefresh = onRefresh ?? onRefreshQueue;

    const renderCasesNavButton = () => (
        <button
            type="button"
            data-indicator-key="cases"
            className={`nav-item${activeTab === 'cases' ? ' nav-item--active' : ''}`}
            aria-current={activeTab === 'cases' ? 'page' : undefined}
            onClick={() => handleTabSelect('cases')}
        >
            <span className="nav-item-label">
                <Inbox size={17} aria-hidden="true" />
                <span>{casesTabLabel}</span>
            </span>
            {typeof queueCount === 'number' ? (
                <span
                    className={`nav-count${urgentCount > 0 ? ' nav-count--urgent' : ''}`}
                    title={urgentCount > 0 ? `${urgentCount} vụ việc Làn Đỏ đang mở` : undefined}
                >
                    {queueCount}
                </span>
            ) : null}
        </button>
    );

    const renderAnalyticsNavButton = () => (
        <button
            type="button"
            data-indicator-key="analytics"
            className={`nav-item${activeTab === 'analytics' ? ' nav-item--active' : ''}`}
            aria-current={activeTab === 'analytics' ? 'page' : undefined}
            onClick={() => handleTabSelect('analytics')}
        >
            <span className="nav-item-label">
                <BarChart3 size={17} aria-hidden="true" />
                <span>Thống kê</span>
            </span>
        </button>
    );

    return (
        <div className="workbench">
            <a
                href="#main-workspace"
                className="skip-link"
                inert={mobileMenuOpen || undefined}
            >
                Chuyển tới nội dung chính
            </a>

            <header className="topbar" inert={mobileMenuOpen || undefined}>
                <div className="topbar-left">
                    <button
                        ref={mobileMenuButtonRef}
                        type="button"
                        className="btn btn-ghost btn-sm mobile-menu-btn"
                        aria-expanded={mobileMenuOpen}
                        aria-controls="workbench-sidebar"
                        aria-label={mobileMenuOpen ? 'Đóng thanh điều hướng' : 'Mở thanh điều hướng'}
                        onClick={() => setMobileMenuOpen((prev) => !prev)}
                    >
                        {mobileMenuOpen ? <X size={18} aria-hidden="true" /> : <Menu size={18} aria-hidden="true" />}
                    </button>

                    <div className="topbar-brand">
                        <KeBenBrandMark size={32} />
                        <span className="brand-wordmark topbar-wordmark">
                            Kề Bên
                        </span>
                    </div>

                    <span className={`topbar-title-tag${isAdmin ? ' topbar-title-tag--admin' : ''}`}>
                        {isCounselor ? 'Tư vấn' : isAdmin ? 'Quản trị' : 'Nhà trường'}
                    </span>
                </div>

                {(showSchoolSelector || showScopedSchoolBadge || hasLiveEvents) ? (
                    <div className="topbar-right">
                        {hasLiveEvents ? (
                            <div
                                className={`sse-pill sse-pill--${sseStatus}`}
                                role="status"
                                aria-live="polite"
                                title="Trạng thái nhận thông báo tự động"
                            >
                                <span className="sse-dot" aria-hidden="true" />
                                <span>{SSE_STATUS_LABELS[sseStatus]}</span>
                            </div>
                        ) : null}

                        {onToggleSoundMute ? (
                            <button
                                type="button"
                                className="btn btn-ghost btn-sm topbar-notify-btn"
                                aria-pressed={isSoundMuted}
                                aria-label={isSoundMuted ? 'Bật âm thanh thông báo' : 'Tắt âm thanh thông báo'}
                                title={isSoundMuted ? 'Bật âm thanh thông báo' : 'Tắt âm thanh thông báo'}
                                onClick={onToggleSoundMute}
                            >
                                {isSoundMuted ? <VolumeX size={16} aria-hidden="true" /> : <Volume2 size={16} aria-hidden="true" />}
                            </button>
                        ) : null}

                        {onEnablePush && pushPermission !== 'unsupported' ? (
                            <button
                                type="button"
                                className={`btn btn-ghost btn-sm topbar-notify-btn${pushPermission === 'granted' && !pushSyncFailed ? ' is-granted' : ''}`}
                                disabled={pushPermission === 'denied'}
                                aria-label={
                                    pushPermission === 'granted'
                                        ? pushSyncFailed
                                            ? 'Chưa đăng ký được thông báo nền — nhấn để thử lại'
                                            : 'Thông báo trình duyệt đang bật'
                                        : pushPermission === 'denied'
                                            ? 'Trình duyệt đã chặn thông báo'
                                            : 'Bật thông báo đẩy'
                                }
                                title={
                                    pushPermission === 'granted'
                                        ? pushSyncFailed
                                            ? 'Đã cấp quyền nhưng chưa đăng ký được thông báo nền — nhấn để thử lại'
                                            : 'Thông báo đẩy đang bật'
                                        : pushPermission === 'denied'
                                            ? 'Đã chặn thông báo trong trình duyệt'
                                            : 'Bật thông báo đẩy'
                                }
                                onClick={onEnablePush}
                            >
                                {pushPermission === 'denied' ? (
                                    <BellOff size={16} aria-hidden="true" />
                                ) : pushPermission === 'granted' && !pushSyncFailed ? (
                                    <BellRing size={16} aria-hidden="true" />
                                ) : (
                                    <Bell size={16} aria-hidden="true" />
                                )}
                            </button>
                        ) : null}

                        {showSchoolSelector ? (
                            <select
                                aria-label="Chọn trường"
                                className="select topbar-school-select"
                                value={topbarSchoolValue}
                                disabled={isAnalyticsWithoutSchools}
                                onChange={(event) => onSelectSchool(event.target.value)}
                            >
                                {showAllSchoolsOption ? (
                                    <option value="">Tất cả trường</option>
                                ) : isAnalyticsWithoutSchools ? (
                                    <option value="">Chưa có trường</option>
                                ) : null}
                                {schools.map((school) => (
                                    <option key={school.id} value={school.id}>
                                        {formatSchoolDisplay(school)}
                                    </option>
                                ))}
                            </select>
                        ) : showScopedSchoolBadge ? (
                            <span
                                className="topbar-title-tag topbar-school-tag"
                                title={`Trường phụ trách: ${assignedSchoolLabel}`}
                            >
                                <Building2 size={13} className="icon-shrink" aria-hidden="true" />
                                <span className="topbar-school-tag-text">
                                    Trường: <span className="font-tabular">{assignedSchoolLabel}</span>
                                </span>
                            </span>
                        ) : null}
                    </div>
                ) : null}
            </header>

            <div className="workbench-body">
                {mobileMenuOpen ? (
                    <div
                        className="sidebar-backdrop"
                        aria-hidden="true"
                        onClick={closeMobileMenu}
                    />
                ) : null}

                <aside
                    ref={sidebarRef}
                    id="workbench-sidebar"
                    className={`sidebar${mobileMenuOpen ? ' sidebar--open' : ''}`}
                    role={mobileMenuOpen ? 'dialog' : undefined}
                    aria-modal={mobileMenuOpen ? true : undefined}
                    aria-label={mobileMenuOpen ? 'Điều hướng chính' : undefined}
                    data-scroll-contain
                >
                    {mobileMenuOpen ? (
                        <div className="sidebar-mobile-header">
                            <span className="brand-wordmark">Kề Bên</span>
                            <button
                                ref={mobileCloseButtonRef}
                                type="button"
                                className="btn btn-ghost btn-sm sidebar-mobile-close"
                                aria-label="Đóng menu"
                                onClick={closeMobileMenu}
                            >
                                <X size={18} aria-hidden="true" />
                            </button>
                        </div>
                    ) : null}

                    <nav
                        ref={sidebarNavRef}
                        aria-label={mobileMenuOpen ? 'Danh mục điều hướng' : 'Điều hướng chính'}
                        className="sidebar-nav"
                    >
                        <span
                            className="sliding-indicator nav-item-indicator"
                            style={navIndicator.style}
                            data-ready={navIndicator.ready ? 'true' : undefined}
                            data-animated={navIndicator.animated ? 'true' : undefined}
                            aria-hidden="true"
                        />
                        {isAdmin ? (
                            <>
                                <div className="sidebar-section">
                                    <p className="sidebar-section-label">Theo dõi</p>
                                    <div className="nav-list">
                                        {renderCasesNavButton()}
                                        {renderAnalyticsNavButton()}
                                    </div>
                                </div>

                                <div className="sidebar-section">
                                    <p className="sidebar-section-label">Quản lý</p>
                                    <div className="nav-list">
                                        <button
                                            type="button"
                                            data-indicator-key="schools"
                                            className={`nav-item${activeTab === 'schools' ? ' nav-item--active' : ''}`}
                                            aria-current={activeTab === 'schools' ? 'page' : undefined}
                                            onClick={() => handleTabSelect('schools')}
                                        >
                                            <span className="nav-item-label">
                                                <Building2 size={17} aria-hidden="true" />
                                                <span>Trường học</span>
                                            </span>
                                            {schools.length > 0 ? (
                                                <span className="nav-count">{schools.length}</span>
                                            ) : null}
                                        </button>

                                        <button
                                            type="button"
                                            data-indicator-key="users"
                                            className={`nav-item${activeTab === 'users' ? ' nav-item--active' : ''}`}
                                            aria-current={activeTab === 'users' ? 'page' : undefined}
                                            onClick={() => handleTabSelect('users')}
                                        >
                                            <span className="nav-item-label">
                                                <Users size={17} aria-hidden="true" />
                                                <span>Tài khoản</span>
                                            </span>
                                        </button>
                                    </div>
                                </div>
                            </>
                        ) : (
                            <div className="nav-list">
                                {renderCasesNavButton()}
                                {renderAnalyticsNavButton()}
                            </div>
                        )}
                    </nav>

                    <div className="sidebar-footer">
                        <div className="sidebar-account">
                            <span className="sidebar-account-avatar" aria-hidden="true">
                                {accountInitial}
                            </span>
                            <div className="sidebar-account-meta">
                                <span className="user-chip">{displayName}</span>
                                {user.username ? (
                                    <span className="sidebar-account-handle font-tabular">@{user.username}</span>
                                ) : null}
                            </div>
                        </div>

                        <div className="sidebar-footer-actions">
                            {themeToggle}
                            <button
                                type="button"
                                className="btn btn-ghost btn-sm sidebar-logout"
                                aria-label={loggingOut ? 'Đang thoát…' : 'Đăng xuất'}
                                onClick={onLogout}
                                disabled={loggingOut}
                            >
                                <LogOut size={15} aria-hidden="true" />
                                <span>{loggingOut ? 'Đang thoát…' : 'Đăng xuất'}</span>
                            </button>
                        </div>
                    </div>
                </aside>

                <main
                    ref={mainWorkspaceRef}
                    id="main-workspace"
                    className={`main-workspace${activeTab === 'cases' ? ' main-workspace--workbench' : ''}`}
                    tabIndex={-1}
                    inert={mobileMenuOpen || undefined}
                >
                    {showSSEForbiddenBanner ? (
                        <div className="alert alert-danger live-alert-banner" role="alert">
                            <div className="live-alert-copy">
                                <AlertCircle size={18} className="icon-shrink" aria-hidden="true" />
                                <span>
                                    Chưa có quyền nhận thông báo tự động. Liên hệ quản trị viên hoặc bấm Làm mới.
                                </span>
                            </div>
                            {handleBannerRefresh ? (
                                <button type="button" className="btn btn-sm" onClick={handleBannerRefresh}>
                                    <RefreshCw size={14} aria-hidden="true" />
                                    <span>Làm mới</span>
                                </button>
                            ) : null}
                        </div>
                    ) : null}

                    {showConnectionBanner ? (
                        <div className="alert alert-warn live-alert-banner" role="status" aria-live="polite">
                            <div className="live-alert-copy">
                                {isOffline ? (
                                    <ShieldPose pose="umbrella" size={24} />
                                ) : (
                                    <WifiOff size={18} className="icon-shrink" aria-hidden="true" />
                                )}
                                <span>{connectionBannerMessage}</span>
                            </div>
                            {handleBannerRefresh ? (
                                <button type="button" className="btn btn-sm" onClick={handleBannerRefresh}>
                                    <RefreshCw size={14} aria-hidden="true" />
                                    <span>Làm mới</span>
                                </button>
                            ) : null}
                        </div>
                    ) : null}

                    {showSchoolsWarningBanner ? (
                        <div className="alert alert-warn live-alert-banner" role="status" aria-live="polite">
                            <div className="live-alert-copy">
                                <AlertCircle size={18} className="icon-shrink" aria-hidden="true" />
                                <span>Không tải được danh sách trường ({schoolsError}).</span>
                            </div>
                            {onRetrySchools ? (
                                <button type="button" className="btn btn-sm" onClick={onRetrySchools}>
                                    <RefreshCw size={14} aria-hidden="true" />
                                    <span>Thử lại</span>
                                </button>
                            ) : null}
                        </div>
                    ) : null}

                    {idleLogoutWarning ? (
                        <div className="alert alert-warn live-alert-banner" role="alert">
                            <div className="live-alert-copy">
                                <AlertCircle size={18} className="icon-shrink" aria-hidden="true" />
                                <span>
                                    Phiên làm việc sắp tự động đăng xuất sau dưới 1 phút do không hoạt động.
                                </span>
                            </div>
                            {onExtendSession ? (
                                <button type="button" className="btn btn-sm" onClick={onExtendSession}>
                                    Tiếp tục làm việc
                                </button>
                            ) : null}
                        </div>
                    ) : null}

                    {deletedCaseNotice ? (
                        <div className="alert alert-info live-alert-banner" role="status" aria-live="polite">
                            <div className="live-alert-copy">
                                <AlertCircle size={18} className="icon-shrink" aria-hidden="true" />
                                <span>{deletedCaseNotice}</span>
                            </div>
                            {onDismissDeletedCaseNotice ? (
                                <button
                                    type="button"
                                    className="btn btn-ghost btn-sm"
                                    onClick={onDismissDeletedCaseNotice}
                                >
                                    Đóng
                                </button>
                            ) : null}
                        </div>
                    ) : null}

                    <div
                        className="sr-only"
                        aria-live="assertive"
                        aria-atomic="true"
                        data-testid="live-red-alert-region"
                    >
                        {isRedLiveAlert ? liveAlertAnnouncement : ''}
                    </div>
                    <div
                        className="sr-only"
                        aria-live="polite"
                        aria-atomic="true"
                        data-testid="live-routine-alert-region"
                    >
                        {liveAlert && !isRedLiveAlert ? liveAlertAnnouncement : ''}
                    </div>

                    {liveAlert ? (
                        <div
                            className={isRedLiveAlert ? 'live-red-banner' : 'alert alert-info live-alert-banner'}
                            role={isRedLiveAlert ? 'alert' : 'status'}
                            aria-live="off"
                            aria-atomic="true"
                        >
                            <div className="live-alert-copy">
                                {isRedLiveAlert ? (
                                    <ShieldAlert size={18} className="icon-shrink" aria-hidden="true" />
                                ) : (
                                    <MessageSquare size={18} className="icon-shrink" aria-hidden="true" />
                                )}
                                <strong>{formatSSEEventSummary(liveAlert)}</strong>
                                {liveAlert.case_code ? (
                                    <span className="font-tabular live-alert-code">
                                        {liveAlert.case_code}
                                    </span>
                                ) : null}
                                {liveAlertSchoolLabel ? (
                                    <span className="live-alert-school">· {liveAlertSchoolLabel}</span>
                                ) : null}
                                {isRedLiveAlert && extraRedAlertsCount > 0 ? (
                                    <span className="live-alert-extra-pill font-tabular">
                                        +{extraRedAlertsCount} khẩn khác
                                    </span>
                                ) : null}
                            </div>
                            <div className="live-alert-actions">
                                {liveAlert.case_id && onOpenLiveAlert ? (
                                    <button
                                        type="button"
                                        className="btn btn-sm"
                                        onClick={() => onOpenLiveAlert(liveAlert.case_id)}
                                    >
                                        Xem ngay
                                    </button>
                                ) : null}
                                {onDismissLiveAlert ? (
                                    <button
                                        type="button"
                                        className="btn btn-ghost btn-sm"
                                        onClick={onDismissLiveAlert}
                                    >
                                        Đóng
                                    </button>
                                ) : null}
                            </div>
                        </div>
                    ) : null}

                    <div
                        className={`workspace-page-stage workspace-page-stage--${tabDirection}${
                            activeTab === 'cases' ? ' workspace-page-stage--workbench' : ''
                        }`}
                    >
                        {children}
                    </div>
                </main>
            </div>
        </div>
    );
}
