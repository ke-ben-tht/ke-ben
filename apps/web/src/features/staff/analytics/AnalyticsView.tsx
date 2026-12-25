import { memo, useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { flushSync } from 'react-dom';
import {
    AlertCircle,
    BarChart3,
    Clock3,
    Download,
    HeartPulse,
    Lock,
    MapPin,
    Printer,
    RefreshCw,
    Tag,
} from 'lucide-react';
import { ApiClient, ApiError, apiClient } from '../../../shared/api/client';
import { KeBenBrandIcon } from '../../../shared/components/KeBenBrandIcon';
import { SegmentedControl } from '../../../shared/components/ui/SegmentedControl';
import { Skeleton } from '../../../shared/components/ui/Skeleton';
import {
    HEATMAP_TIME_BUCKET_LABELS,
    formatSchoolDisplay,
    formatShortDateVI,
    getCaseCategoryLabel,
    type DailyMoodStat,
    type HeatmapBucket,
    type School,
    type SchoolHeatmap,
    type SchoolMoodSummary,
    type UserProfile,
} from '../../../shared/types/api';
import './AnalyticsView.css';

const ANALYTICS_PERIOD_DAYS = [7, 14, 30, 90] as const;
const ANALYTICS_PERIOD_OPTIONS = ANALYTICS_PERIOD_DAYS.map((period) => ({
    value: String(period),
    label: `${period} ngày`,
}));
const COLLAPSED_DAILY_LIMIT = 14;
const ONE_DAY_MS = 86_400_000;
const MIN_HEATMAP_BUCKET_COUNT = 3;
type AnalyticsPeriodDays = (typeof ANALYTICS_PERIOD_DAYS)[number];

const MOOD_LEGEND_ITEMS = [
    { label: '≥ 3,8 Tích cực', color: 'var(--analytics-bar-positive)' },
    { label: '2,8–3,7 Ổn định', color: 'var(--accent-ink)' },
    { label: '2,0–2,7 Cần chú ý', color: 'var(--analytics-bar-watch)' },
    { label: '< 2,0 Thấp', color: 'var(--analytics-bar-low)' },
] as const;

type MoodToneTier = 'positive' | 'stable' | 'watch' | 'low';

interface ScopedAnalyticsValue<T> {
    scopeKey: string;
    data: T;
}

interface ScopedAnalyticsError {
    scopeKey: string;
    message: string;
}

function formatTodayVI(): string {
    const now = new Date();
    const day = String(now.getDate()).padStart(2, '0');
    const month = String(now.getMonth() + 1).padStart(2, '0');
    return `${day}/${month}/${now.getFullYear()}`;
}

const CSV_FORMULA_PREFIX_PATTERN = /^[\s\u0000-\u001f\u200b-\u200f\u2028\u2029\u2060\ufeff]*[=+\-@|\t\r]/;

export function escapeCsvCell(value: string | number): string {
    const raw = String(value);
    const safe = typeof value === 'string' && CSV_FORMULA_PREFIX_PATTERN.test(raw) ? `'${raw}` : raw;
    if (/[",;\t\n\r]/.test(safe)) {
        return `"${safe.replace(/"/g, '""')}"`;
    }
    return safe;
}

function filterSafeHeatmapBuckets(buckets: readonly HeatmapBucket[] | undefined): HeatmapBucket[] {
    if (!buckets || buckets.length === 0) {
        return [];
    }
    return buckets.filter((bucket) => bucket.count >= MIN_HEATMAP_BUCKET_COUNT);
}

function buildAnalyticsCsv(params: {
    schoolLabel: string;
    days: AnalyticsPeriodDays;
    moodSummary: SchoolMoodSummary | null;
    heatmap: SchoolHeatmap | null;
    includeHeatmap: boolean;
}): string {
    const lines: string[] = [];
    const pushRow = (cells: Array<string | number>) => {
        lines.push(cells.map(escapeCsvCell).join(','));
    };

    pushRow(['Báo cáo thống kê ẩn danh - Kề Bên']);
    pushRow(['Trường', params.schoolLabel]);
    pushRow(['Chu kỳ', `${params.days} ngày`]);
    pushRow(['Ngày xuất', formatTodayVI()]);
    lines.push('');

    if (params.moodSummary?.sufficient_sample && params.moodSummary.daily.length > 0) {
        pushRow(['CẢM XÚC HỌC SINH THEO NGÀY']);
        pushRow(['Học sinh tham gia', params.moodSummary.unique_students ?? 0]);
        pushRow(['Ngày', 'Điểm trung bình (/5)', 'Lượt ghi nhận']);
        for (const day of params.moodSummary.daily) {
            pushRow([formatShortDateVI(day.date), day.avg_mood.toFixed(1), day.checkin_count]);
        }
        lines.push('');
    }

    if (params.includeHeatmap && params.heatmap?.sufficient_sample) {
        const total = params.heatmap.total_cases;
        pushRow(['THỐNG KÊ SỰ VIỆC TẠI TRƯỜNG']);
        pushRow(['Người gửi báo cáo', params.heatmap.distinct_reporters]);
        pushRow(['Tổng số vụ việc', total]);
        pushRow(['Phân loại', 'Nhóm', 'Số vụ việc', 'Tỷ lệ (%)']);

        const pushDimension = (
            dimensionLabel: string,
            buckets: HeatmapBucket[],
            formatLabel: (key: string) => string,
        ) => {
            for (const bucket of filterSafeHeatmapBuckets(buckets)) {
                const share = total > 0 ? Math.round((bucket.count / total) * 100) : 0;
                pushRow([dimensionLabel, formatLabel(bucket.key), bucket.count, share]);
            }
        };

        pushDimension('Địa điểm', params.heatmap.by_location ?? [], formatLocationLabel);
        pushDimension('Khung giờ', params.heatmap.by_time_bucket ?? [], formatTimeBucketLabel);
        pushDimension('Loại sự việc', params.heatmap.by_category ?? [], getCaseCategoryLabel);
    }

    return `\uFEFF${lines.join('\r\n')}`;
}

export interface AnalyticsViewProps {
    user: UserProfile;
    schools?: School[];
    selectedSchoolId?: string;
    onSelectSchool?: (schoolId: string) => void;
    schoolSelectorInHeader?: boolean;
    refreshNonce?: number;
    active?: boolean;
    client?: ApiClient;
}

function getMoodToneTier(avgMood: number): MoodToneTier {
    if (avgMood >= 3.8) {
        return 'positive';
    }
    if (avgMood >= 2.8) {
        return 'stable';
    }
    if (avgMood >= 2.0) {
        return 'watch';
    }
    return 'low';
}

function getMoodPointColor(tier: MoodToneTier): string {
    switch (tier) {
        case 'positive':
            return 'var(--analytics-bar-positive)';
        case 'stable':
            return 'var(--accent-ink)';
        case 'watch':
            return 'var(--analytics-bar-watch)';
        case 'low':
            return 'var(--analytics-bar-low)';
    }
}

function formatLocationLabel(rawKey: string): string {
    if (!rawKey || rawKey === 'unknown') {
        return 'Chưa ghi địa điểm';
    }
    return rawKey;
}

function formatTimeBucketLabel(rawKey: string): string {
    return HEATMAP_TIME_BUCKET_LABELS[rawKey] ?? rawKey;
}

interface PrivacyGateProps {
    title: string;
    minThreshold: number;
    description: string;
    currentDays?: AnalyticsPeriodDays;
    onSelectDays?: (days: AnalyticsPeriodDays) => void;
}

function PrivacyGate({
    title,
    minThreshold,
    description,
    currentDays,
    onSelectDays,
}: PrivacyGateProps) {
    const canExpandPeriod = Boolean(onSelectDays && currentDays !== undefined && currentDays < 90);
    return (
        <div className="privacy-gate" role="status" aria-live="polite">
            <div className="privacy-gate-icon" aria-hidden="true">
                <Lock size={22} />
            </div>
            <div className="privacy-gate-content">
                <h3 className="privacy-gate-title">{title}</h3>
                <p className="privacy-gate-message">
                    Cần tối thiểu {minThreshold} học sinh để hiện biểu đồ.
                </p>
                <p className="privacy-gate-desc">{description}</p>
                {canExpandPeriod && onSelectDays && currentDays !== undefined ? (
                    <div className="privacy-gate-actions">
                        {currentDays < 30 ? (
                            <button
                                type="button"
                                className="btn btn-sm"
                                onClick={() => onSelectDays(30)}
                            >
                                Thử xem 30 ngày
                            </button>
                        ) : null}
                        <button
                            type="button"
                            className="btn btn-sm"
                            onClick={() => onSelectDays(90)}
                        >
                            Thử xem 90 ngày
                        </button>
                    </div>
                ) : null}
            </div>
        </div>
    );
}

interface ComputedMoodPoint extends DailyMoodStat {
    x: number;
    y: number;
    dateMs: number;
    formattedDate: string;
    tier: MoodToneTier;
    tone: string;
    widthPercent: number;
}

interface GapBridge {
    key: string;
    x1: number;
    y1: number;
    x2: number;
    y2: number;
}

const MoodChartPoint = memo(function MoodChartPoint({
    point,
    index,
    totalPoints,
    isTabStop,
    isActive,
    isPinned,
    dotRadius,
    dotStrokeWidth,
    registerRef,
    onHover,
    onHoverEnd,
    onFocusDate,
    onBlurDate,
    onTogglePin,
    onClear,
    onNavigate,
}: {
    point: ComputedMoodPoint;
    index: number;
    totalPoints: number;
    isTabStop: boolean;
    isActive: boolean;
    isPinned: boolean;
    dotRadius: number;
    dotStrokeWidth: number;
    registerRef: (index: number, node: SVGGElement | null) => void;
    onHover: (date: string) => void;
    onHoverEnd: () => void;
    onFocusDate: (date: string) => void;
    onBlurDate: (date: string) => void;
    onTogglePin: (date: string) => void;
    onClear: () => void;
    onNavigate: (nextIndex: number) => void;
}) {
    const setPointRef = useCallback(
        (node: SVGGElement | null) => registerRef(index, node),
        [index, registerRef],
    );

    return (
        <g
            ref={setPointRef}
            tabIndex={isTabStop ? 0 : -1}
            role="button"
            aria-pressed={isPinned}
            aria-label={`${point.formattedDate}: ${point.avg_mood.toFixed(1)} / 5 (${point.checkin_count} lượt)`}
            onMouseEnter={() => onHover(point.date)}
            onMouseLeave={onHoverEnd}
            onFocus={() => onFocusDate(point.date)}
            onBlur={() => onBlurDate(point.date)}
            onClick={() => onTogglePin(point.date)}
            onKeyDown={(event) => {
                if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
                    event.preventDefault();
                    onNavigate(index + 1);
                } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
                    event.preventDefault();
                    onNavigate(index - 1);
                } else if (event.key === 'Home') {
                    event.preventDefault();
                    onNavigate(0);
                } else if (event.key === 'End') {
                    event.preventDefault();
                    onNavigate(totalPoints - 1);
                } else if (event.key === 'Enter' || event.key === ' ') {
                    event.preventDefault();
                    onTogglePin(point.date);
                } else if (event.key === 'Escape') {
                    onClear();
                }
            }}
            className="mood-point-group"
        >
            <circle
                cx={point.x}
                cy={point.y}
                r={Math.max(14, dotRadius + 10)}
                fill="transparent"
            />
            <circle
                className="mood-point-focus-ring"
                cx={point.x}
                cy={point.y}
                r={dotRadius + 5.5}
                fill="none"
                stroke="var(--focus-outline)"
                strokeWidth="2"
            />
            {isActive ? (
                <circle
                    cx={point.x}
                    cy={point.y}
                    r={dotRadius + 4.5}
                    fill={point.tone}
                    fillOpacity="0.22"
                />
            ) : null}
            <circle
                cx={point.x}
                cy={point.y}
                r={isActive ? dotRadius + 1.5 : dotRadius}
                fill={point.tone}
                stroke="var(--bg-surface)"
                strokeWidth={dotStrokeWidth}
            >
                <title>
                    {`${point.formattedDate}: ${point.avg_mood.toFixed(1)}/5 (${point.checkin_count} lượt)`}
                </title>
            </circle>
        </g>
    );
});

const MoodDailyRowItem = memo(function MoodDailyRowItem({
    day,
    isHighlighted,
    isPinned,
    onHover,
    onHoverEnd,
    onFocusDate,
    onBlurDate,
    onTogglePin,
    onClear,
}: {
    day: ComputedMoodPoint;
    isHighlighted: boolean;
    isPinned: boolean;
    onHover: (date: string) => void;
    onHoverEnd: () => void;
    onFocusDate: (date: string) => void;
    onBlurDate: (date: string) => void;
    onTogglePin: (date: string) => void;
    onClear: () => void;
}) {
    const rowLabel = `${day.formattedDate}: ${day.avg_mood.toFixed(1)} trên 5, ${day.checkin_count} lượt ghi nhận`;
    return (
        <tr
            className={`mood-daily-tr${isHighlighted ? ' mood-daily-tr--active' : ''}${isPinned ? ' mood-daily-tr--pinned' : ''}`}
            onMouseEnter={() => onHover(day.date)}
            onMouseLeave={onHoverEnd}
            onClick={() => onTogglePin(day.date)}
        >
            <th scope="row" className="mood-daily-cell mood-daily-cell--date">
                <button
                    type="button"
                    aria-pressed={isPinned}
                    aria-label={rowLabel}
                    className={`mood-daily-row-trigger${isPinned ? ' mood-daily-row-trigger--pinned' : ''}`}
                    onMouseEnter={() => onHover(day.date)}
                    onFocus={() => onFocusDate(day.date)}
                    onBlur={() => onBlurDate(day.date)}
                    onClick={(event) => {
                        event.stopPropagation();
                        onTogglePin(day.date);
                    }}
                    onKeyDown={(event) => {
                        if (event.key === 'Escape') {
                            onClear();
                        }
                    }}
                >
                    <span className="font-tabular mood-daily-date">{day.formattedDate}</span>
                </button>
            </th>
            <td className="mood-daily-cell mood-daily-cell--bar">
                <span className="mood-daily-bar-track" aria-hidden="true">
                    <span
                        className={`mood-daily-bar-fill mood-daily-bar-fill--${day.tier}`}
                        style={{ width: `${day.widthPercent}%` }}
                    />
                </span>
            </td>
            <td className="font-tabular mood-daily-cell mood-daily-score">
                {day.avg_mood.toFixed(1)} / 5
            </td>
            <td className="font-tabular mood-daily-cell mood-daily-count">
                {day.checkin_count} lượt
            </td>
        </tr>
    );
});

interface MoodTrendChartProps {
    daily: DailyMoodStat[];
    active?: boolean;
}

const EMPTY_SCHOOLS: School[] = [];
const EMPTY_HEATMAP_BUCKETS: HeatmapBucket[] = [];

const MoodTrendChart = memo(function MoodTrendChart({ daily, active = true }: MoodTrendChartProps) {
    const [hoveredDate, setHoveredDate] = useState<string | null>(null);
    const [focusedDate, setFocusedDate] = useState<string | null>(null);
    const [pinnedDate, setPinnedDate] = useState<string | null>(null);
    const [showAllDays, setShowAllDays] = useState(false);
    const pinnedDateRef = useRef<string | null>(pinnedDate);
    pinnedDateRef.current = pinnedDate;
    const pointRefs = useRef<Array<SVGGElement | null>>([]);
    const printRestoreRef = useRef<boolean | null>(null);
    const dailyTableId = useId();

    useEffect(() => {
        if (!active) {
            return;
        }
        const handleBeforePrint = () => {
            flushSync(() => {
                setShowAllDays((current) => {
                    printRestoreRef.current = current;
                    return true;
                });
            });
        };
        const handleAfterPrint = () => {
            if (printRestoreRef.current !== null) {
                setShowAllDays(printRestoreRef.current);
                printRestoreRef.current = null;
            }
        };
        window.addEventListener('beforeprint', handleBeforePrint);
        window.addEventListener('afterprint', handleAfterPrint);
        return () => {
            window.removeEventListener('beforeprint', handleBeforePrint);
            window.removeEventListener('afterprint', handleAfterPrint);
        };
    }, [active]);

    const registerPointRef = useCallback((index: number, node: SVGGElement | null) => {
        pointRefs.current[index] = node;
    }, []);

    const handleHoverDate = useCallback((date: string) => {
        setHoveredDate(date);
    }, []);

    const handleHoverEnd = useCallback(() => {
        setHoveredDate(null);
    }, []);

    const handleFocusDate = useCallback((date: string) => {
        setFocusedDate(date);
    }, []);

    const handleBlurDate = useCallback((date: string) => {
        setFocusedDate((current) => (current === date ? null : current));
    }, []);

    const handleTogglePin = useCallback((date: string) => {
        const willUnpin = pinnedDateRef.current === date;
        const nextPinnedDate = willUnpin ? null : date;
        pinnedDateRef.current = nextPinnedDate;
        setPinnedDate(nextPinnedDate);
        if (willUnpin) {
            setHoveredDate((hovered) => (hovered === date ? null : hovered));
            setFocusedDate((focused) => (focused === date ? null : focused));
        }
    }, []);

    const handleClearDate = useCallback(() => {
        pinnedDateRef.current = null;
        setHoveredDate(null);
        setFocusedDate(null);
        setPinnedDate(null);
    }, []);

    const activeDate = hoveredDate ?? focusedDate ?? pinnedDate;

    const width = 640;
    const height = 226;
    const padLeft = 40;
    const padRight = 38;
    const padTop = 22;
    const padBottom = 32;
    const plotWidth = width - padLeft - padRight;
    const plotHeight = height - padTop - padBottom;
    const baseY = padTop + plotHeight;
    const dotRadius = daily.length > 45 ? 3 : daily.length > 20 ? 4 : 5;
    const dotStrokeWidth = daily.length > 45 ? 1.25 : 2;

    const yForMood = (mood: number) => {
        const clamped = Math.max(1, Math.min(5, mood));
        const ratio = (clamped - 1) / 4;
        return baseY - ratio * plotHeight;
    };

    const { points, segments, gapBridges, midPoint, dayByDate, indexByDate } = useMemo(() => {
        const parsedMs = daily.map((item) => Date.parse(item.date));
        const hasTemporalSpan =
            daily.length > 1 &&
            parsedMs.every((value) => Number.isFinite(value)) &&
            parsedMs[parsedMs.length - 1] > parsedMs[0];
        const firstMs = parsedMs[0] ?? 0;
        const spanMs = hasTemporalSpan ? parsedMs[parsedMs.length - 1] - firstMs : 1;

        const computedPoints: ComputedMoodPoint[] = daily.map((item, index) => {
            const x =
                daily.length === 1
                    ? padLeft + plotWidth / 2
                    : hasTemporalSpan
                        ? padLeft + ((parsedMs[index] - firstMs) / spanMs) * plotWidth
                        : padLeft + (index / (daily.length - 1)) * plotWidth;
            const clamped = Math.max(1, Math.min(5, item.avg_mood));
            const ratio = (clamped - 1) / 4;
            const y = baseY - ratio * plotHeight;
            const tier = getMoodToneTier(item.avg_mood);
            return {
                ...item,
                x,
                y,
                dateMs: parsedMs[index],
                formattedDate: formatShortDateVI(item.date),
                tier,
                tone: getMoodPointColor(tier),
                widthPercent: Math.round((clamped / 5) * 100),
            };
        });

        const groupedSegments: ComputedMoodPoint[][] = [];
        const computedBridges: GapBridge[] = [];
        for (let index = 0; index < computedPoints.length; index += 1) {
            const current = computedPoints[index];
            if (index === 0) {
                groupedSegments.push([current]);
                continue;
            }
            const previous = computedPoints[index - 1];
            const hasDateGap =
                Number.isFinite(previous.dateMs) &&
                Number.isFinite(current.dateMs) &&
                current.dateMs - previous.dateMs > ONE_DAY_MS * 1.5;
            if (hasDateGap) {
                computedBridges.push({
                    key: `${previous.date}-${current.date}`,
                    x1: previous.x,
                    y1: previous.y,
                    x2: current.x,
                    y2: current.y,
                });
                groupedSegments.push([current]);
            } else {
                groupedSegments[groupedSegments.length - 1].push(current);
            }
        }

        const computedSegments = groupedSegments
            .filter((group) => group.length > 1)
            .map((group) => ({
                key: `${group[0].date}-${group[group.length - 1].date}`,
                polylinePoints: group
                    .map((point) => `${point.x.toFixed(1)},${point.y.toFixed(1)}`)
                    .join(' '),
                areaPath:
                    `M ${group[0].x.toFixed(1)} ${baseY.toFixed(1)} ` +
                    group.map((point) => `L ${point.x.toFixed(1)} ${point.y.toFixed(1)}`).join(' ') +
                    ` L ${group[group.length - 1].x.toFixed(1)} ${baseY.toFixed(1)} Z`,
            }));

        const candidateMid =
            computedPoints.length >= 3
                ? computedPoints[Math.floor(computedPoints.length / 2)]
                : null;
        const computedMid =
            candidateMid &&
            candidateMid.x - computedPoints[0].x >= 72 &&
            computedPoints[computedPoints.length - 1].x - candidateMid.x >= 72
                ? candidateMid
                : null;

        const map = new Map<string, ComputedMoodPoint>();
        const indexByDateMap = new Map<string, number>();
        for (let index = 0; index < computedPoints.length; index += 1) {
            const item = computedPoints[index];
            map.set(item.date, item);
            indexByDateMap.set(item.date, index);
        }

        return {
            points: computedPoints,
            segments: computedSegments,
            gapBridges: computedBridges,
            midPoint: computedMid,
            dayByDate: map,
            indexByDate: indexByDateMap,
        };
    }, [daily, baseY, padLeft, plotHeight, plotWidth]);

    const handleNavigateIndex = useCallback(
        (nextIndex: number) => {
            if (points.length === 0) {
                return;
            }
            const clamped = Math.max(0, Math.min(points.length - 1, nextIndex));
            const target = points[clamped];
            setFocusedDate(target.date);
            pointRefs.current[clamped]?.focus();
        },
        [points],
    );

    const activeDay = activeDate ? dayByDate.get(activeDate) ?? null : null;
    const rovingIndex = activeDate ? (indexByDate.get(activeDate) ?? 0) : 0;

    const isCollapsible = points.length > COLLAPSED_DAILY_LIMIT;
    const visibleDays =
        showAllDays || !isCollapsible ? points : points.slice(-COLLAPSED_DAILY_LIMIT);

    return (
        <div className="mood-chart-shell">
            <div className="mood-chart-toolbar">
                <div className="mood-chart-legend" aria-label="Chú giải mức cảm xúc">
                    {MOOD_LEGEND_ITEMS.map((item) => (
                        <span key={item.label} className="mood-legend-item">
                            <span
                                className="mood-legend-dot"
                                style={{ backgroundColor: item.color }}
                                aria-hidden="true"
                            />
                            <span>{item.label}</span>
                        </span>
                    ))}
                </div>

                <div className="mood-chart-readout-slot" role="status" aria-live="polite">
                    {activeDay ? (
                        <div className="mood-chart-readout font-tabular">
                            <span>{activeDay.formattedDate}</span>
                            <strong>{activeDay.avg_mood.toFixed(1)} / 5</strong>
                            <span>{activeDay.checkin_count} lượt</span>
                        </div>
                    ) : null}
                </div>
            </div>

            <svg
                className="mood-trend-svg"
                viewBox={`0 0 ${width} ${height}`}
                role="group"
                aria-label={`Biểu đồ xu hướng cảm xúc trung bình theo ngày (${daily.length} ngày đạt ngưỡng)`}
                onMouseLeave={handleHoverEnd}
            >
                {[1, 2, 3, 4, 5].map((level) => {
                    const y = yForMood(level);
                    return (
                        <g key={level}>
                            <line
                                x1={padLeft}
                                y1={y}
                                x2={width - padRight}
                                y2={y}
                                stroke="var(--border-hairline)"
                                strokeDasharray={level === 3 ? '4 4' : undefined}
                            />
                            <text
                                x={padLeft - 13}
                                y={y + 4}
                                textAnchor="end"
                                fontSize="11"
                                fill="var(--ink-muted)"
                                fontFamily="var(--font-sans)"
                            >
                                {level}
                            </text>
                            {level === 3 ? (
                                <text
                                    x={width - padRight + 13}
                                    y={y + 4}
                                    textAnchor="start"
                                    fontSize="10"
                                    fill="var(--ink-muted)"
                                    fontFamily="var(--font-sans)"
                                >
                                    TB
                                </text>
                            ) : null}
                        </g>
                    );
                })}

                {segments.map((segment) => (
                    <path
                        key={`area-${segment.key}`}
                        className="mood-trend-area"
                        d={segment.areaPath}
                    />
                ))}

                {gapBridges.map((bridge) => (
                    <line
                        key={`gap-${bridge.key}`}
                        className="mood-gap-bridge"
                        x1={bridge.x1}
                        y1={bridge.y1}
                        x2={bridge.x2}
                        y2={bridge.y2}
                    />
                ))}

                {segments.map((segment) => (
                    <polyline
                        key={`line-${segment.key}`}
                        className="mood-trend-line"
                        fill="none"
                        stroke="var(--accent-ink)"
                        strokeWidth="2.5"
                        strokeLinejoin="round"
                        strokeLinecap="round"
                        points={segment.polylinePoints}
                    />
                ))}

                {points.map((point, index) => (
                    <MoodChartPoint
                        key={point.date}
                        point={point}
                        index={index}
                        totalPoints={points.length}
                        isTabStop={index === rovingIndex}
                        isActive={activeDate === point.date}
                        isPinned={pinnedDate === point.date}
                        dotRadius={dotRadius}
                        dotStrokeWidth={dotStrokeWidth}
                        registerRef={registerPointRef}
                        onHover={handleHoverDate}
                        onHoverEnd={handleHoverEnd}
                        onFocusDate={handleFocusDate}
                        onBlurDate={handleBlurDate}
                        onTogglePin={handleTogglePin}
                        onClear={handleClearDate}
                        onNavigate={handleNavigateIndex}
                    />
                ))}

                {points.length > 0 ? (
                    <>
                        <text
                            x={points[0].x}
                            y={height - 6}
                            textAnchor={points.length === 1 ? 'middle' : 'start'}
                            fontSize="11"
                            fill="var(--ink-muted)"
                            fontFamily="var(--font-sans)"
                        >
                            {points[0].formattedDate}
                        </text>
                        {midPoint ? (
                            <text
                                x={midPoint.x}
                                y={height - 6}
                                textAnchor="middle"
                                fontSize="11"
                                fill="var(--ink-muted)"
                                fontFamily="var(--font-sans)"
                            >
                                {midPoint.formattedDate}
                            </text>
                        ) : null}
                        {points.length > 1 ? (
                            <text
                                x={points[points.length - 1].x}
                                y={height - 6}
                                textAnchor="end"
                                fontSize="11"
                                fill="var(--ink-muted)"
                                fontFamily="var(--font-sans)"
                            >
                                {points[points.length - 1].formattedDate}
                            </text>
                        ) : null}
                    </>
                ) : null}
            </svg>

            {gapBridges.length > 0 ? (
                <p className="mood-gap-note">
                    Đường nét đứt nối các ngày cách quãng không đủ ngưỡng hiển thị.
                </p>
            ) : null}

            <div className="mood-daily-table-wrap">
                <table id={dailyTableId} className="mood-daily-table" aria-label="Chi tiết mức cảm xúc theo ngày">
                    <thead>
                        <tr>
                            <th scope="col" className="mood-daily-th mood-daily-th--date">Ngày</th>
                            <th scope="col" className="mood-daily-th mood-daily-th--bar">Mức cảm xúc</th>
                            <th scope="col" className="mood-daily-th mood-daily-th--score">Điểm TB</th>
                            <th scope="col" className="mood-daily-th mood-daily-th--count">Lượt</th>
                        </tr>
                    </thead>
                    <tbody>
                        {visibleDays.map((day) => (
                            <MoodDailyRowItem
                                key={day.date}
                                day={day}
                                isHighlighted={activeDate === day.date}
                                isPinned={pinnedDate === day.date}
                                onHover={handleHoverDate}
                                onHoverEnd={handleHoverEnd}
                                onFocusDate={handleFocusDate}
                                onBlurDate={handleBlurDate}
                                onTogglePin={handleTogglePin}
                                onClear={handleClearDate}
                            />
                        ))}
                    </tbody>
                </table>
            </div>

            {isCollapsible ? (
                <div className="mood-daily-toggle">
                    <button
                        type="button"
                        className="btn btn-sm"
                        aria-expanded={showAllDays}
                        aria-controls={dailyTableId}
                        onClick={() => setShowAllDays((prev) => !prev)}
                    >
                        {showAllDays ? 'Thu gọn' : `Xem tất cả (${points.length} ngày)`}
                    </button>
                </div>
            ) : null}
        </div>
    );
});

interface HeatmapDimensionProps {
    title: string;
    icon: typeof MapPin;
    buckets: HeatmapBucket[];
    totalCases: number;
    formatLabel: (key: string) => string;
    emptyText: string;
}

const HeatmapDimension = memo(function HeatmapDimension({
    title,
    icon: Icon,
    buckets,
    totalCases,
    formatLabel,
    emptyText,
}: HeatmapDimensionProps) {
    const safeBuckets = useMemo(() => filterSafeHeatmapBuckets(buckets), [buckets]);
    const maxCount = safeBuckets.reduce((max, item) => Math.max(max, item.count), 0);

    return (
        <article className="heatmap-dimension">
            <div className="heatmap-dimension-heading">
                <div className="heatmap-dimension-title">
                    <Icon size={16} color="var(--accent-ink)" aria-hidden="true" />
                    <strong>{title}</strong>
                </div>
                <span className="font-tabular panel-header-count">
                    {safeBuckets.length} nhóm
                </span>
            </div>
            <div>
                {safeBuckets.length === 0 ? (
                    <p className="detail-muted-copy">{emptyText}</p>
                ) : (
                    <ul className="heatmap-bar-list">
                        {safeBuckets.map((bucket, index) => {
                            const barWidthPct =
                                maxCount > 0 ? Math.round(6 + (bucket.count / maxCount) * 94) : 0;
                            const sharePct = totalCases > 0 ? Math.round((bucket.count / totalCases) * 100) : 0;
                            const isTopHotspot = index === 0;
                            return (
                                <li
                                    key={bucket.key}
                                    className={`heatmap-bar-item${isTopHotspot ? ' heatmap-bar-item--top' : ''}`}
                                >
                                    <div className="heatmap-bar-head">
                                        <span className="heatmap-bar-label">{formatLabel(bucket.key)}</span>
                                        <span className="font-tabular heatmap-bar-value">
                                            {bucket.count} vụ việc ({sharePct}%)
                                        </span>
                                    </div>
                                    <div className="heatmap-bar-track" aria-hidden="true">
                                        <div
                                            className={`heatmap-bar-fill${isTopHotspot ? ' heatmap-bar-fill--top' : ''}`}
                                            style={{ transform: `scaleX(${barWidthPct / 100})` }}
                                        />
                                    </div>
                                </li>
                            );
                        })}
                    </ul>
                )}
            </div>
        </article>
    );
});

export const AnalyticsView = memo(function AnalyticsView({
    user,
    schools = EMPTY_SCHOOLS,
    selectedSchoolId = '',
    onSelectSchool,
    schoolSelectorInHeader = false,
    refreshNonce = 0,
    active = true,
    client = apiClient,
}: AnalyticsViewProps) {
    const isCounselor = user.role === 'counselor';
    const isAdmin = user.role === 'admin';
    const usesSchoolPicker = isCounselor || (isAdmin && !user.school_id);
    const [days, setDays] = useState<AnalyticsPeriodDays>(30);
    const [reloadNonce, setReloadNonce] = useState(0);

    const effectiveSchoolId = usesSchoolPicker
        ? selectedSchoolId || schools[0]?.id || ''
        : user.school_id ?? '';
    const hasActiveScope = !usesSchoolPicker || Boolean(effectiveSchoolId);
    const currentScopeKey = `${user.id}:${effectiveSchoolId}:${days}`;

    const selectedSchool = useMemo(
        () => schools.find((item) => item.id === effectiveSchoolId) ?? null,
        [schools, effectiveSchoolId],
    );

    const [moodState, setMoodState] = useState<ScopedAnalyticsValue<SchoolMoodSummary> | null>(null);
    const [moodLoading, setMoodLoading] = useState(false);
    const [moodErrorState, setMoodErrorState] = useState<ScopedAnalyticsError | null>(null);

    const [heatmapState, setHeatmapState] = useState<ScopedAnalyticsValue<SchoolHeatmap> | null>(null);
    const [heatmapLoading, setHeatmapLoading] = useState(false);
    const [heatmapErrorState, setHeatmapErrorState] = useState<ScopedAnalyticsError | null>(null);
    const lastLoadedKeyRef = useRef<string | null>(null);
    const lastLoadedAtRef = useRef(0);

    const fetchAnalytics = useCallback(() => {
        setReloadNonce((prev) => prev + 1);
    }, []);

    useEffect(() => {
        if (!active) {
            return;
        }
        if (usesSchoolPicker && !effectiveSchoolId) {
            lastLoadedKeyRef.current = null;
            lastLoadedAtRef.current = 0;
            setMoodState(null);
            setMoodErrorState(null);
            setMoodLoading(false);
            setHeatmapState(null);
            setHeatmapErrorState(null);
            setHeatmapLoading(false);
            return;
        }

        const fullRequestKey = `${currentScopeKey}:${reloadNonce}:${refreshNonce}`;
        const isFreshCache =
            lastLoadedKeyRef.current === fullRequestKey &&
            Date.now() - lastLoadedAtRef.current < 60_000;
        if (isFreshCache) {
            return;
        }
        lastLoadedKeyRef.current = null;

        let cancelled = false;
        const controller = new AbortController();
        const requestScopeKey = currentScopeKey;
        setMoodLoading(true);
        setMoodErrorState(null);

        const isAbortFailure = (err: unknown): boolean =>
            cancelled ||
            controller.signal.aborted ||
            (err instanceof Error && err.name === 'AbortError');

        if (!isCounselor) {
            setHeatmapLoading(true);
            setHeatmapErrorState(null);

            const moodPromise = isAdmin
                ? client.getSchoolMoodSummary({ school_id: effectiveSchoolId, days }, controller.signal)
                : client.getSchoolMoodSummary({ days }, controller.signal);
            const heatmapPromise =
                isAdmin && !user.school_id
                    ? client.getSchoolHeatmap(days, effectiveSchoolId, controller.signal)
                    : client.getSchoolHeatmap(days, undefined, controller.signal);

            void Promise.allSettled([moodPromise, heatmapPromise]).then(
                ([moodResult, heatmapResult]) => {
                    if (cancelled || controller.signal.aborted) {
                        return;
                    }
                    if (
                        moodResult.status === 'fulfilled' &&
                        heatmapResult.status === 'fulfilled'
                    ) {
                        lastLoadedKeyRef.current = fullRequestKey;
                        lastLoadedAtRef.current = Date.now();
                    }
                    if (moodResult.status === 'fulfilled') {
                        setMoodState({ scopeKey: requestScopeKey, data: moodResult.value });
                    } else if (!isAbortFailure(moodResult.reason)) {
                        setMoodState(null);
                        const err = moodResult.reason;
                        setMoodErrorState({
                            scopeKey: requestScopeKey,
                            message:
                                err instanceof ApiError
                                    ? err.message
                                    : 'Không tải được thống kê cảm xúc.',
                        });
                    }

                    if (heatmapResult.status === 'fulfilled') {
                        setHeatmapState({ scopeKey: requestScopeKey, data: heatmapResult.value });
                    } else if (!isAbortFailure(heatmapResult.reason)) {
                        setHeatmapState(null);
                        const err = heatmapResult.reason;
                        setHeatmapErrorState({
                            scopeKey: requestScopeKey,
                            message:
                                err instanceof ApiError
                                    ? err.message
                                    : 'Không tải được thống kê sự việc.',
                        });
                    }

                    setMoodLoading(false);
                    setHeatmapLoading(false);
                },
            );

            return () => {
                cancelled = true;
                controller.abort();
            };
        }

        setHeatmapState(null);
        setHeatmapErrorState(null);
        setHeatmapLoading(false);

        void client
            .getSchoolMoodSummary({ school_id: effectiveSchoolId, days }, controller.signal)
            .then((summary) => {
                if (!cancelled && !controller.signal.aborted) {
                    lastLoadedKeyRef.current = fullRequestKey;
                    lastLoadedAtRef.current = Date.now();
                    setMoodState({ scopeKey: requestScopeKey, data: summary });
                }
            })
            .catch((err) => {
                if (!isAbortFailure(err)) {
                    setMoodState(null);
                    setMoodErrorState({
                        scopeKey: requestScopeKey,
                        message:
                            err instanceof ApiError
                                ? err.message
                                : 'Không tải được thống kê cảm xúc.',
                    });
                }
            })
            .finally(() => {
                if (!cancelled && !controller.signal.aborted) {
                    setMoodLoading(false);
                }
            });

        return () => {
            cancelled = true;
            controller.abort();
        };
    }, [
        active,
        isCounselor,
        isAdmin,
        user.id,
        user.school_id,
        usesSchoolPicker,
        effectiveSchoolId,
        currentScopeKey,
        days,
        client,
        reloadNonce,
        refreshNonce,
    ]);

    const moodSummary =
        moodState && moodState.scopeKey === currentScopeKey ? moodState.data : null;
    const moodError =
        moodErrorState && moodErrorState.scopeKey === currentScopeKey
            ? moodErrorState.message
            : null;
    const heatmap =
        heatmapState && heatmapState.scopeKey === currentScopeKey ? heatmapState.data : null;
    const heatmapError =
        heatmapErrorState && heatmapErrorState.scopeKey === currentScopeKey
            ? heatmapErrorState.message
            : null;

    const isMoodLoadingView =
        hasActiveScope && (moodLoading || (!moodSummary && !moodError));
    const isHeatmapLoadingView =
        !isCounselor &&
        hasActiveScope &&
        (heatmapLoading || (!heatmap && !heatmapError));

    const dailyMood = moodSummary?.daily ?? [];

    const moodTotals = useMemo(() => {
        if (!moodSummary || !moodSummary.sufficient_sample) {
            return { dailyAvg: null as number | null, totalCheckins: 0 };
        }
        let dailySum = 0;
        let totalCheckins = 0;
        for (const day of dailyMood) {
            dailySum += day.avg_mood;
            totalCheckins += day.checkin_count;
        }
        return {
            dailyAvg: dailyMood.length > 0 ? dailySum / dailyMood.length : null,
            totalCheckins,
        };
    }, [moodSummary, dailyMood]);

    const hasSafeHeatmapExport = useMemo(() => {
        if (isCounselor || !heatmap?.sufficient_sample) {
            return false;
        }
        const hasAnySafeBucket =
            filterSafeHeatmapBuckets(heatmap.by_location).length > 0 ||
            filterSafeHeatmapBuckets(heatmap.by_time_bucket).length > 0 ||
            filterSafeHeatmapBuckets(heatmap.by_category).length > 0;
        return hasAnySafeBucket || heatmap.total_cases > 0;
    }, [heatmap, isCounselor]);

    const anyLoading = isMoodLoadingView || isHeatmapLoadingView;
    const hasExportableData = Boolean(
        (moodSummary?.sufficient_sample && dailyMood.length > 0) || hasSafeHeatmapExport,
    );
    const reportSchoolLabel = selectedSchool
        ? formatSchoolDisplay(selectedSchool)
        : effectiveSchoolId || 'Trường hiện tại';

    const handleExportCsv = useCallback(() => {
        if (!hasExportableData || typeof URL.createObjectURL !== 'function') {
            return;
        }
        const csv = buildAnalyticsCsv({
            schoolLabel: reportSchoolLabel,
            days,
            moodSummary,
            heatmap,
            includeHeatmap: !isCounselor,
        });
        const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
        const objectUrl = URL.createObjectURL(blob);
        const anchor = document.createElement('a');
        anchor.href = objectUrl;
        const safeSchoolCode = (effectiveSchoolId || 'truong').replace(/[^a-zA-Z0-9_-]/g, '_');
        anchor.download = `thong-ke-ke-ben-${safeSchoolCode}-${days}ngay.csv`;
        document.body.appendChild(anchor);
        anchor.click();
        anchor.remove();
        window.setTimeout(() => URL.revokeObjectURL(objectUrl), 1000);
    }, [hasExportableData, reportSchoolLabel, days, moodSummary, heatmap, isCounselor, effectiveSchoolId]);

    const printDateLabel = formatTodayVI();

    const handlePrintReport = useCallback(() => {
        if (typeof window.print === 'function') {
            window.print();
        }
    }, []);

    const showStandaloneContextBar = Boolean(onSelectSchool) || !selectedSchoolId;
    const standaloneContextNote = !selectedSchoolId
        ? schools.length > 1
            ? onSelectSchool
                ? 'Đang xem trường đầu tiên. Chọn trường khác để đổi.'
                : 'Đang xem trường đầu tiên. Chọn trường ở thanh trên để đổi.'
            : isCounselor
                ? 'Trường phụ trách.'
                : 'Trường mặc định.'
        : isCounselor
            ? 'Chỉ hiển thị xu hướng cảm xúc.'
            : null;

    return (
        <section className="analytics-page" aria-labelledby="analytics-heading">
            <div className="print-only-header" aria-hidden="true">
                <strong>Báo cáo thống kê ẩn danh · Kề Bên</strong>
                <div>
                    {reportSchoolLabel} · Chu kỳ: {days} ngày · Ngày xuất: {printDateLabel}
                </div>
            </div>

            <div className="workspace-header analytics-header" data-page-enter>
                <div className="analytics-header-copy">
                    <h1 id="analytics-heading" className="workspace-title">
                        Thống kê
                    </h1>
                    <p className="workspace-subtitle">
                        {isCounselor
                            ? 'Xu hướng cảm xúc ẩn danh theo chu kỳ.'
                            : 'Báo cáo tổng hợp ẩn danh theo chu kỳ.'}
                    </p>
                </div>

                <div className="analytics-controls">
                    <SegmentedControl
                        label="Khoảng thời gian thống kê"
                        value={String(days)}
                        onValueChange={(nextValue) => setDays(Number(nextValue) as AnalyticsPeriodDays)}
                        options={ANALYTICS_PERIOD_OPTIONS}
                        size="sm"
                    />

                    <div className="analytics-action-group">
                        <button
                            type="button"
                            className="btn btn-sm"
                            onClick={handleExportCsv}
                            disabled={anyLoading || !hasExportableData}
                        >
                            <Download size={14} aria-hidden="true" />
                            <span>Xuất CSV</span>
                        </button>

                        <button
                            type="button"
                            className="btn btn-sm"
                            onClick={handlePrintReport}
                            disabled={anyLoading || !hasExportableData}
                        >
                            <Printer size={14} aria-hidden="true" />
                            <span>In báo cáo</span>
                        </button>

                        <button
                            type="button"
                            className="btn btn-sm"
                            onClick={fetchAnalytics}
                            disabled={anyLoading || (usesSchoolPicker && !effectiveSchoolId)}
                        >
                            <RefreshCw size={14} className={anyLoading ? 'icon-spin' : undefined} aria-hidden="true" />
                            <span>{anyLoading ? 'Đang tải…' : 'Làm mới'}</span>
                        </button>
                    </div>
                </div>
            </div>

            {usesSchoolPicker && (!effectiveSchoolId || !schoolSelectorInHeader) ? (
                <div className="analytics-school-context" data-page-enter>
                    {!effectiveSchoolId ? (
                        <div className="alert alert-warn" role="status">
                            <AlertCircle size={18} className="alert-icon" aria-hidden="true" />
                            <div className="alert-body">
                                <span>
                                    {isCounselor
                                        ? 'Chưa gắn trường phụ trách. Liên hệ quản trị viên.'
                                        : 'Chưa có trường để xem thống kê.'}
                                </span>
                            </div>
                        </div>
                    ) : showStandaloneContextBar ? (
                        <div className="analytics-context-banner">
                            <div className="analytics-context-copy">
                                <KeBenBrandIcon size={18} className="icon-accent icon-shrink" />
                                <div className="analytics-context-text">
                                    <strong className="analytics-context-school">{reportSchoolLabel}</strong>
                                    {standaloneContextNote ? (
                                        <span className="analytics-context-note">{standaloneContextNote}</span>
                                    ) : null}
                                </div>
                            </div>

                            {schools.length > 1 && onSelectSchool ? (
                                <select
                                    aria-label="Chọn trường xem thống kê"
                                    className="select analytics-school-select"
                                    value={effectiveSchoolId}
                                    onChange={(event) => onSelectSchool(event.target.value)}
                                >
                                    {schools.map((school) => (
                                        <option key={school.id} value={school.id}>
                                            {formatSchoolDisplay(school)}
                                        </option>
                                    ))}
                                </select>
                            ) : null}
                        </div>
                    ) : (
                        <div className="analytics-context-inline">
                            <span className="analytics-school-pill">
                                <KeBenBrandIcon size={14} className="icon-accent icon-shrink" />
                                <span className="analytics-school-pill-name">{reportSchoolLabel}</span>
                            </span>
                            {isCounselor ? (
                                <span className="analytics-context-note">
                                    Chỉ hiển thị xu hướng cảm xúc
                                </span>
                            ) : null}
                        </div>
                    )}
                </div>
            ) : null}

            <div className="analytics-stack" data-page-enter>
                <section className="panel analytics-panel" aria-labelledby="mood-summary-heading">
                    <div className="panel-header">
                        <div className="analytics-panel-heading">
                            <span className="analytics-section-icon" aria-hidden="true">
                                <HeartPulse size={17} color="var(--accent-ink)" />
                            </span>
                            <div className="analytics-panel-heading-copy">
                                <h2 id="mood-summary-heading" className="analytics-section-title">
                                    Cảm xúc học sinh theo ngày
                                </h2>
                                <p className="analytics-section-subtitle">
                                    Thang điểm 1–5 · {days} ngày gần nhất
                                </p>
                            </div>
                        </div>
                    </div>

                    <div className="panel-body">
                        {isMoodLoadingView ? (
                            <Skeleton variant="chart" label="Đang tải dữ liệu cảm xúc…" />
                        ) : moodError ? (
                            <div className="alert alert-danger" role="alert">
                                <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                                <div className="alert-body">
                                    <div>{moodError}</div>
                                    <button
                                        type="button"
                                        className="btn btn-sm alert-action-btn"
                                        onClick={fetchAnalytics}
                                    >
                                        Thử lại
                                    </button>
                                </div>
                            </div>
                        ) : usesSchoolPicker && !effectiveSchoolId ? (
                            <p className="detail-muted-copy">
                                Chọn trường để xem thống kê cảm xúc.
                            </p>
                        ) : moodSummary && !moodSummary.sufficient_sample ? (
                            <PrivacyGate
                                title="Chưa đủ dữ liệu cảm xúc"
                                minThreshold={moodSummary.min_students || 10}
                                description="Biểu đồ sẽ hiện khi đủ học sinh ghi nhận trong chu kỳ."
                                currentDays={days}
                                onSelectDays={setDays}
                            />
                        ) : moodSummary && moodSummary.sufficient_sample ? (
                            <>
                                <div className="analytics-kpi-row">
                                    <div className="analytics-stat">
                                        <span className="eyebrow">Học sinh tham gia</span>
                                        <p className="kpi-value">{moodSummary.unique_students ?? 0}</p>
                                    </div>
                                    <div className="analytics-stat">
                                        <span className="eyebrow">Điểm trung bình</span>
                                        <p className="kpi-value">
                                            {moodTotals.dailyAvg !== null
                                                ? `${moodTotals.dailyAvg.toFixed(1)} / 5`
                                                : '—'}
                                        </p>
                                    </div>
                                    <div className="analytics-stat">
                                        <span className="eyebrow">Lượt ghi nhận (ngày đạt ngưỡng)</span>
                                        <p className="kpi-value">{moodTotals.totalCheckins}</p>
                                    </div>
                                </div>

                                {dailyMood.length === 0 ? (
                                    <p className="detail-muted-copy">
                                        Đã đủ {moodSummary.min_students || 10} học sinh, nhưng chưa có ngày nào từ 3 học sinh trở lên.
                                    </p>
                                ) : (
                                    <MoodTrendChart key={currentScopeKey} daily={dailyMood} active={active} />
                                )}
                            </>
                        ) : null}
                    </div>
                </section>

                {!isCounselor ? (
                    <section className="panel analytics-panel" aria-labelledby="heatmap-heading">
                        <div className="panel-header">
                            <div className="analytics-panel-heading">
                                <span className="analytics-section-icon" aria-hidden="true">
                                    <BarChart3 size={17} color="var(--accent-ink)" />
                                </span>
                                <div className="analytics-panel-heading-copy">
                                    <h2 id="heatmap-heading" className="analytics-section-title">
                                        Thống kê sự việc tại trường
                                    </h2>
                                    <p className="analytics-section-subtitle">
                                        Địa điểm, khung giờ và loại sự việc · {days} ngày gần nhất
                                    </p>
                                </div>
                            </div>
                        </div>

                        <div className="panel-body">
                            {isHeatmapLoadingView ? (
                                <Skeleton variant="chart" label="Đang tải thống kê sự việc…" />
                            ) : heatmapError ? (
                                <div className="alert alert-danger" role="alert">
                                    <AlertCircle size={16} className="alert-icon" aria-hidden="true" />
                                    <div className="alert-body">
                                        <div>{heatmapError}</div>
                                        <button
                                            type="button"
                                            className="btn btn-sm alert-action-btn"
                                            onClick={fetchAnalytics}
                                        >
                                            Thử lại
                                        </button>
                                    </div>
                                </div>
                            ) : heatmap && !heatmap.sufficient_sample ? (
                                <PrivacyGate
                                    title="Chưa đủ dữ liệu thống kê"
                                    minThreshold={heatmap.min_reporters || 10}
                                    description="Thống kê sẽ hiện khi đủ người gửi báo cáo."
                                    currentDays={days}
                                    onSelectDays={setDays}
                                />
                            ) : heatmap && heatmap.sufficient_sample ? (
                                <>
                                    <div className="analytics-kpi-row analytics-kpi-row--pair">
                                        <div className="analytics-stat">
                                            <span className="eyebrow">Người gửi báo cáo</span>
                                            <p className="kpi-value">{heatmap.distinct_reporters}</p>
                                        </div>
                                        <div className="analytics-stat">
                                            <span className="eyebrow">Tổng số vụ việc</span>
                                            <p className="kpi-value">{heatmap.total_cases}</p>
                                        </div>
                                    </div>

                                    <p className="policy-inline-note policy-spacer-lg">
                                        <Lock size={14} aria-hidden="true" />
                                        <span>
                                            Ẩn các nhóm dưới 3 người gửi báo cáo để giữ ẩn danh.
                                        </span>
                                    </p>

                                    <div className="heatmap-grid">
                                        <HeatmapDimension
                                            title="Theo địa điểm"
                                            icon={MapPin}
                                            buckets={heatmap.by_location ?? EMPTY_HEATMAP_BUCKETS}
                                            totalCases={heatmap.total_cases}
                                            formatLabel={formatLocationLabel}
                                            emptyText="Chưa có địa điểm đạt ngưỡng hiển thị."
                                        />

                                        <HeatmapDimension
                                            title="Theo khung giờ"
                                            icon={Clock3}
                                            buckets={heatmap.by_time_bucket ?? EMPTY_HEATMAP_BUCKETS}
                                            totalCases={heatmap.total_cases}
                                            formatLabel={formatTimeBucketLabel}
                                            emptyText="Chưa có khung giờ đạt ngưỡng hiển thị."
                                        />

                                        <HeatmapDimension
                                            title="Theo loại sự việc"
                                            icon={Tag}
                                            buckets={heatmap.by_category ?? EMPTY_HEATMAP_BUCKETS}
                                            totalCases={heatmap.total_cases}
                                            formatLabel={getCaseCategoryLabel}
                                            emptyText="Chưa có loại sự việc đạt ngưỡng hiển thị."
                                        />
                                    </div>
                                </>
                            ) : null}
                        </div>
                    </section>
                ) : null}
            </div>
        </section>
    );
});
