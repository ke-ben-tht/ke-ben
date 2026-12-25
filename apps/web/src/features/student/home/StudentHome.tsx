import { ShieldPose } from '../../../shared/components/ShieldPose';
import { memo, useEffect, useMemo, useRef, useState } from 'react';
import {
    AlertTriangle,
    BellOff,
    BookOpen,
    Building2,
    Check,
    ChevronRight,
    Eye,
    Lock,
    OctagonAlert,
    RefreshCw,
    Search,
    ShieldCheck,
    ShieldHalf,
    Users,
    X,
} from 'lucide-react';
import { HoldButton } from '../../../shared/components/HoldButton';
import { SegmentedControl } from '../../../shared/components/ui/SegmentedControl';
import { Skeleton } from '../../../shared/components/ui/Skeleton';
import { normalizeSearchVI } from '../../../shared/ux';
import type { CaseItem, UserProfile } from '../../../shared/types/api';
import {
    categoryMeta,
    formatRelative,
    isCaseOpen,
    laneMeta,
    quickReportLabel,
    statusMeta,
    type ReportLaunch,
} from '../shared/meta';
import { CaseProgressStrip, Notice, Pill, Sheet } from '../shared/ui';
import { useRelativeTimeTick } from '../shared/relativeTimeClock';
import './StudentHome.css';

const HOLD_DURATION_MS = 2500;

const RelativeTime = memo(function RelativeTime({ timestamp }: { timestamp: string }) {
    useRelativeTimeTick();
    return <span className="st-case-row-time st-muted">{formatRelative(timestamp)}</span>;
});

interface StudentHomeProps {
    user: UserProfile;
    cases: CaseItem[];
    unreadCaseIds?: ReadonlySet<string>;
    loading: boolean;
    error: string | null;
    onRetry: () => void;
    onOpenReport: (launch: ReportLaunch) => void;
    onOpenCase: (item: CaseItem) => void;
    casesUnlocked: boolean;
    onUnlockCases: () => void;
    onLockCases: () => void;
}

const STANDARD_LAUNCH: ReportLaunch = { isWitness: false, imminentDanger: false, description: '' };
const URGENT_LAUNCH: ReportLaunch = { isWitness: false, imminentDanger: true, description: '' };
const WITNESS_LAUNCH: ReportLaunch = {
    initialCategory: 'witness',
    isWitness: true,
    imminentDanger: false,
    description: '',
};

export const StudentHome = memo(function StudentHome({
    user,
    cases,
    unreadCaseIds,
    loading,
    error,
    onRetry,
    onOpenReport,
    onOpenCase,
    casesUnlocked,
    onUnlockCases,
    onLockCases,
}: StudentHomeProps) {
    const [showsWitnessGuide, setShowsWitnessGuide] = useState(false);
    const displayName = user.name?.trim() || user.username || '';

    const silentMode = user.prefs?.silent_vibrate === true;

    return (
        <div className="st-page st-home">
            <header className="st-page-head">
                <div className="st-page-head-copy">
                    <h1 className="st-page-title">Báo cáo</h1>
                    <p className="st-page-subtitle">{displayName ? `Chào ${displayName}` : 'Chào bạn'}</p>
                </div>
                {silentMode ? (
                    <span className="st-quick-silent">
                        <BellOff size={13} aria-hidden="true" />
                        Đã tắt rung
                    </span>
                ) : null}
            </header>

            <div className="st-home-stack">
                <section className="st-home-hub" aria-label="Báo cáo">
                    <QuickReportCard
                        label={quickReportLabel(user.prefs)}
                        silentMode={silentMode}
                        onOpenStandard={() => onOpenReport(STANDARD_LAUNCH)}
                        onTriggerUrgent={() => onOpenReport(URGENT_LAUNCH)}
                    />
                    <WitnessCard
                        onReportForFriend={() => onOpenReport(WITNESS_LAUNCH)}
                        onOpenGuide={() => setShowsWitnessGuide(true)}
                    />
                </section>

                <section className="st-home-cases" aria-labelledby="st-cases-title">
                    <div className="st-cases-head">
                        <h2 className="st-section-title" id="st-cases-title">
                            Hồ sơ
                        </h2>
                        {casesUnlocked ? (
                            <div className="st-cases-head-end">
                                <button
                                    type="button"
                                    className="st-icon-btn st-icon-btn--sm"
                                    onClick={onRetry}
                                    disabled={loading}
                                    aria-label="Làm mới danh sách hồ sơ"
                                    title="Làm mới"
                                >
                                    <RefreshCw size={15} className={loading ? 'icon-spin' : ''} aria-hidden="true" />
                                </button>
                                <button
                                    type="button"
                                    className="st-icon-btn st-icon-btn--sm"
                                    onClick={onLockCases}
                                    aria-label="Khóa hồ sơ"
                                    title="Khóa hồ sơ"
                                >
                                    <Lock size={15} aria-hidden="true" />
                                </button>
                            </div>
                        ) : null}
                    </div>

                    {!casesUnlocked ? (
                        <div className="st-home-empty">
                            <span className="st-empty-icon" aria-hidden="true">
                                <Lock size={20} />
                            </span>
                            <button type="button" className="st-btn st-btn--ghost" onClick={onUnlockCases}>
                                {user.has_passcode ? 'Mở khóa hồ sơ' : 'Tạo mã khóa hồ sơ'}
                            </button>
                        </div>
                    ) : null}

                    {casesUnlocked && loading && cases.length === 0 ? (
                        <Skeleton variant="list" rows={3} label="Đang tải hồ sơ…" />
                    ) : null}

                    {casesUnlocked && error ? (
                        <div className="st-home-cases-notice">
                            <Notice tone="yellow" icon={AlertTriangle} role="alert">
                                <p>{error}</p>
                                <button type="button" className="st-btn st-btn--ghost st-home-retry" onClick={onRetry}>
                                    <RefreshCw size={15} aria-hidden="true" />
                                    Thử lại
                                </button>
                            </Notice>
                        </div>
                    ) : null}

                    {casesUnlocked && !loading && !error && cases.length === 0 ? (
                        <div className="st-home-empty">
                            <ShieldPose pose="rest" size={84} />
                            <strong>Chưa có hồ sơ</strong>
                        </div>
                    ) : null}

                    {casesUnlocked && cases.length > 0 ? (
                        <CaseList cases={cases} unreadCaseIds={unreadCaseIds} onOpenCase={onOpenCase} />
                    ) : null}
                </section>
            </div>

            {showsWitnessGuide ? (
                <WitnessGuideSheet
                    onClose={() => setShowsWitnessGuide(false)}
                    onStartReport={() => {
                        setShowsWitnessGuide(false);
                        onOpenReport(WITNESS_LAUNCH);
                    }}
                />
            ) : null}
        </div>
    );
});

interface QuickReportCardProps {
    label: string;
    silentMode: boolean;
    onOpenStandard: () => void;
    onTriggerUrgent: () => void;
}

function QuickReportCard({ label, silentMode, onOpenStandard, onTriggerUrgent }: QuickReportCardProps) {
    const [earlyReleaseHint, setEarlyReleaseHint] = useState(false);
    const openNowBtnRef = useRef<HTMLButtonElement>(null);
    const focusFrameRef = useRef<number | null>(null);

    const clearPendingFocus = () => {
        if (focusFrameRef.current !== null) {
            window.cancelAnimationFrame(focusFrameRef.current);
            focusFrameRef.current = null;
        }
    };

    useEffect(() => clearPendingFocus, []);

    const triggerUrgent = () => {
        clearPendingFocus();
        setEarlyReleaseHint(false);
        if (!silentMode) navigator.vibrate?.([60, 80, 60, 80, 60]);
        onTriggerUrgent();
    };

    const showEarlyHint = () => {
        clearPendingFocus();
        setEarlyReleaseHint(true);
        focusFrameRef.current = window.requestAnimationFrame(() => {
            focusFrameRef.current = null;
            openNowBtnRef.current?.focus();
        });
    };

    return (
        <div className="st-quick-block">
            <div className="st-quick">
                <button
                    type="button"
                    className="st-quick-primary"
                    onClick={onOpenStandard}
                    aria-describedby="st-quick-primary-hint"
                >
                    <span className="st-quick-primary-icon">
                        <ShieldHalf size={24} aria-hidden="true" />
                    </span>
                    <span className="st-quick-primary-text">
                        <span className="st-quick-primary-label">{label}</span>
                        <span className="st-quick-primary-hint" id="st-quick-primary-hint">
                            Ẩn danh
                        </span>
                    </span>
                    <ChevronRight size={20} aria-hidden="true" className="st-quick-primary-chevron" />
                </button>

                <HoldButton
                    className="st-urgent-hold"
                    icon={<OctagonAlert size={22} aria-hidden="true" />}
                    doneIcon={<Check size={20} aria-hidden="true" />}
                    doneLabel="Đang mở báo khẩn"
                    backgroundColor="var(--st-urgent-surface)"
                    fillColor="var(--st-prominent-red)"
                    textColor="var(--lane-red-ink)"
                    fillTextColor="#ffffff"
                    size="lg"
                    radius={16}
                    fillDirection="right"
                    holdTime={HOLD_DURATION_MS}
                    releaseTime={200}
                    pressScale={0.97}
                    wave
                    waveAmplitude={6}
                    glow
                    resetAfter={1200}
                    hint="Giữ 2,5 giây để báo khẩn, hoặc nhấn một lần để hiện nút Mở ngay"
                    onHold={triggerUrgent}
                    onTap={showEarlyHint}
                    onEarlyRelease={showEarlyHint}
                    onHoldStart={() => {
                        clearPendingFocus();
                        setEarlyReleaseHint(false);
                    }}
                >
                    <span className="st-urgent-copy">
                        <span className="st-urgent-title">Báo khẩn</span>
                        <span className="st-urgent-hint">Giữ 2,5s</span>
                    </span>
                </HoldButton>
            </div>

            <div className="st-quick-early-slot" role="status" aria-live="polite">
                {earlyReleaseHint ? (
                    <p className="st-quick-early">
                        <span>Giữ đủ 2,5 giây để báo khẩn.</span>
                        <button
                            ref={openNowBtnRef}
                            type="button"
                            className="st-quick-early-action"
                            onClick={triggerUrgent}
                        >
                            Mở ngay
                        </button>
                    </p>
                ) : null}
            </div>
        </div>
    );
}

function WitnessCard({ onReportForFriend, onOpenGuide }: { onReportForFriend: () => void; onOpenGuide: () => void }) {
    return (
        <div className="st-witness">
            <div className="st-witness-head">
                <span className="st-witness-icon st-tone-yellow">
                    <Users size={18} aria-hidden="true" />
                </span>
                <h2 className="st-witness-title">Thấy bạn gặp chuyện?</h2>
            </div>
            <div className="st-witness-actions">
                <button type="button" className="st-btn st-btn--tinted" onClick={onReportForFriend}>
                    <ShieldCheck size={16} aria-hidden="true" />
                    Báo hộ bạn
                </button>
                <button type="button" className="st-btn" onClick={onOpenGuide}>
                    <BookOpen size={16} aria-hidden="true" />
                    Cách giúp
                </button>
            </div>
        </div>
    );
}

const WITNESS_STEPS = [
    { title: 'Ở cạnh bạn', detail: 'Ngồi cạnh hoặc đi cùng.' },
    { title: 'Đến nơi an toàn', detail: 'Vào lớp hoặc nơi có người lớn.' },
    {
        title: 'Lưu bằng chứng',
        detail: 'Ghi giờ, nơi xảy ra hoặc chụp màn hình.',
    },
    { title: 'Báo người lớn', detail: 'Nhờ thầy cô, không tự đối đầu.' },
];

function WitnessGuideSheet({ onClose, onStartReport }: { onClose: () => void; onStartReport: () => void }) {
    return (
        <Sheet
            title="Cách giúp bạn"
            onClose={onClose}
            footer={
                <button type="button" className="st-btn st-btn--primary st-btn--block st-btn--lg" onClick={onStartReport}>
                    Báo hộ bạn
                </button>
            }
        >
            <ol className="st-guide-steps">
                {WITNESS_STEPS.map((step, index) => (
                    <li key={step.title} className="st-guide-step">
                        <span className="st-guide-step-num" aria-hidden="true">
                            {index + 1}
                        </span>
                        <div>
                            <h3>{step.title}</h3>
                            <p>{step.detail}</p>
                        </div>
                    </li>
                ))}
            </ol>
        </Sheet>
    );
}

type CaseFilter = 'all' | 'open' | 'closed' | 'unread';

function CaseList({ cases, unreadCaseIds, onOpenCase }: Pick<StudentHomeProps, 'cases' | 'unreadCaseIds' | 'onOpenCase'>) {
    const [query, setQuery] = useState('');
    const [filter, setFilter] = useState<CaseFilter>('all');
    const searchRef = useRef<HTMLInputElement>(null);
    const search = normalizeSearchVI(query.trim());
    const { open, closed, unread, results } = useMemo(() => {
        const open: CaseItem[] = [];
        const closed: CaseItem[] = [];
        for (const item of cases) {
            if (search) {
                const text = [item.case_code, categoryMeta(item.category).label, statusMeta(item.status).label];
                if (!normalizeSearchVI(text.join(' ')).includes(search)) continue;
            }
            (isCaseOpen(item) ? open : closed).push(item);
        }
        const all = [...open, ...closed];
        const unread = all.filter((item) => unreadCaseIds?.has(item.id));
        return { open, closed, unread, results: { all, open, closed, unread }[filter] };
    }, [cases, unreadCaseIds, filter, search]);

    const showTools = cases.length > 1 || query !== '' || filter !== 'all';
    const clearSearch = () => {
        setQuery('');
        searchRef.current?.focus();
    };

    return (
        <>
            {showTools ? (
                <div className="st-case-tools">
                    <div className="st-case-search">
                        <Search size={16} aria-hidden="true" />
                        <input
                            ref={searchRef}
                            className="st-input"
                            type="search"
                            aria-label="Tìm hồ sơ"
                            placeholder="Mã, loại sự việc, trạng thái"
                            autoComplete="off"
                            spellCheck={false}
                            value={query}
                            onChange={(event) => setQuery(event.target.value)}
                        />
                        {query ? (
                            <button
                                type="button"
                                className="st-icon-btn st-case-clear"
                                aria-label="Xóa từ khóa"
                                title="Xóa từ khóa"
                                onClick={clearSearch}
                            >
                                <X size={16} aria-hidden="true" />
                            </button>
                        ) : null}
                    </div>
                    <SegmentedControl<CaseFilter>
                        label="Lọc hồ sơ"
                        value={filter}
                        onValueChange={setFilter}
                        fullWidth
                        options={[
                            { value: 'all', label: 'Tất cả' },
                            { value: 'open', label: 'Đang mở', accessory: String(open.length) },
                            { value: 'closed', label: 'Đã đóng', accessory: String(closed.length) },
                            { value: 'unread', label: 'Chưa đọc', accessory: String(unread.length) },
                        ]}
                    />
                    <span className="sr-only" role="status">{results.length} hồ sơ</span>
                </div>
            ) : null}
            {results.length === 0 ? (
                <div className="st-home-empty">
                    <strong>{filter === 'unread' && !search ? 'Đã đọc hết phản hồi' : 'Không có hồ sơ phù hợp'}</strong>
                    <button
                        type="button"
                        className="st-btn st-btn--ghost"
                        onClick={() => {
                            clearSearch();
                            setFilter('all');
                        }}
                    >
                        Xem tất cả hồ sơ
                    </button>
                </div>
            ) : (
                <ul className="st-case-list">
                    {results.map((item) => (
                        <li key={item.id}>
                            <CaseSummaryRow
                                item={item}
                                hasUnreadReply={Boolean(unreadCaseIds?.has(item.id))}
                                onOpen={onOpenCase}
                            />
                        </li>
                    ))}
                </ul>
            )}
        </>
    );
}

const CaseSummaryRow = memo(function CaseSummaryRow({
    item,
    hasUnreadReply = false,
    onOpen,
}: {
    item: CaseItem;
    hasUnreadReply?: boolean;
    onOpen: (item: CaseItem) => void;
}) {
    const lane = laneMeta(item.lane);
    const status = statusMeta(item.status);
    const category = categoryMeta(item.category);
    const CategoryIcon = category.icon;
    const isOpen = isCaseOpen(item);
    const extraParts = [
        hasUnreadReply ? 'Phản hồi mới' : '',
        item.is_witness ? 'Báo hộ bạn' : '',
        item.escalated_to_school ? 'Phối hợp trường' : '',
        `bước ${status.step} trên 4`,
    ].filter(Boolean);

    return (
        <button
            type="button"
            className={`st-case-row st-tone-${lane.tone}${isOpen ? '' : ' st-case-row--closed'}`}
            onClick={() => onOpen(item)}
            aria-label={`Hồ sơ ${item.case_code}, ${category.label}, ${lane.label}, ${status.label}, ${extraParts.join(', ')}`}
        >
            <span className="st-case-row-icon" aria-hidden="true">
                <CategoryIcon size={19} />
            </span>
            <span className="st-case-row-body">
                <span className="st-case-row-top">
                    <span className="st-case-row-title-group">
                        <span className="st-case-row-category">{category.label}</span>
                        <span className="st-case-row-code st-mono">{item.case_code}</span>
                    </span>
                    <span className="st-case-row-badges">
                        {hasUnreadReply ? <Pill icon={ShieldCheck} label="Phản hồi mới" tone="blue" /> : null}
                        <Pill icon={lane.icon} label={lane.label} tone={lane.tone} />
                        {item.is_witness ? <Pill icon={Eye} label="Báo hộ bạn" tone="blue" /> : null}
                        {item.escalated_to_school ? <Pill icon={Building2} label="Phối hợp trường" tone="blue" /> : null}
                    </span>
                </span>
                <CaseProgressStrip status={item.status} />
                <span className="st-case-row-foot">
                    <span className="st-case-row-foot-main">
                        <span className={`st-case-status st-tone-${status.tone}`}>
                            <span className="st-case-status-dot" aria-hidden="true" />
                            {status.label}
                        </span>
                        {isOpen && lane.sla ? <span className="st-muted">· {lane.sla}</span> : null}
                    </span>
                    <RelativeTime timestamp={item.updated_at || item.created_at} />
                </span>
            </span>
            <ChevronRight size={18} className="st-case-row-chevron" aria-hidden="true" />
        </button>
    );
});
