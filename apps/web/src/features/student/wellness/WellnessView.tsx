import { KeBenShield } from '../../../shared/components/KeBenShield';
import { useNativeShieldReaction } from '../../../shared/components/useNativeShieldReaction';
import {
    lazy,
    memo,
    Suspense,
    useCallback,
    useEffect,
    useId,
    useMemo,
    useRef,
    useState,
    type FormEvent,
    type PointerEvent as ReactPointerEvent,
} from 'react';
import {
    ArrowRight,
    Building2,
    Check,
    ChevronLeft,
    ChevronRight,
    CircleAlert,
    Clock,
    Globe,
    HeartPulse,
    House,
    Info,
    Loader2,
    Lock,
    MessageCircleHeart,
    RefreshCw,
    ShieldCheck,
    Users,
    type LucideIcon,
} from 'lucide-react';
import { ApiError, apiClient } from '../../../shared/api/client';
import { Disclosure } from '../../../shared/components/ui/Disclosure';
import { Skeleton } from '../../../shared/components/ui/Skeleton';
import { isMotionAllowed } from '../../../shared/motion';
import type {
    MoodCheckin,
    MoodCheckinResult,
    UserProfile,
    WHO5AnalysisResult,
    WHO5Assessment,
    WHO5Result,
} from '../../../shared/types/api';
import { formatShortDateTime, type WHO5ChatHandoff } from '../shared/meta';
import { MOOD_LEVELS, MOOD_META } from '../shared/wellnessMeta';
import { SectionErrorBoundary } from '../../errors/AppErrorBoundary';
import { Notice, Sheet, Spinner } from '../shared/ui';
import './WellnessView.css';
import './WellnessWho5.css';

const PasscodeSheet = lazy(() =>
    import('../shared/PasscodeSheet').then((module) => ({ default: module.PasscodeSheet })),
);
const loadWHO5AnalysisModule = () => import('./WHO5AnalysisView');
const WHO5AnalyzingStage = lazy(() =>
    loadWHO5AnalysisModule().then((module) => ({ default: module.WHO5AnalyzingStage })),
);
const WHO5ResultStage = lazy(() =>
    loadWHO5AnalysisModule().then((module) => ({ default: module.WHO5ResultStage })),
);

const WHO5_MIN_ANALYSIS_MS = 10_000;
const WHO5_REASONING_STEP_STARTS_MS = [0, 3_300, 6_700] as const;

export interface WellnessViewProps {
    user: UserProfile;
    onUserUpdated?: (user: UserProfile) => void;
    passcodeUnlocked?: boolean;
    onPasscodeUnlocked?: () => void;
    onPasscodeLocked?: () => void;
    onOpenCompanion: (handoff?: WHO5ChatHandoff) => void;
    onOpenReport: () => void;
    active?: boolean;
}

const CONTEXT_TAGS: { label: string; icon: LucideIcon }[] = [
    { label: 'Ở lớp', icon: Building2 },
    { label: 'Trên mạng', icon: Globe },
    { label: 'Ở nhà', icon: House },
    { label: 'Với bạn bè', icon: Users },
];

const WHO5_QUESTIONS = [
    'Tôi cảm thấy vui vẻ và phấn chấn',
    'Tôi cảm thấy bình tĩnh và thư giãn',
    'Tôi cảm thấy năng động và tràn đầy năng lượng',
    'Tôi thức dậy với cảm giác tươi tỉnh và khỏe khoắn',
    'Cuộc sống hằng ngày của tôi có nhiều điều thú vị',
];

const WHO5_SCORE_OPTIONS: readonly { score: number; label: string }[] = [
    { score: 5, label: 'Luôn luôn' },
    { score: 4, label: 'Hầu hết thời gian' },
    { score: 3, label: 'Hơn một nửa thời gian' },
    { score: 2, label: 'Ít hơn một nửa thời gian' },
    { score: 1, label: 'Thỉnh thoảng' },
    { score: 0, label: 'Không lúc nào' },
];

const MAX_CHECKIN_NOTE_SCALARS = 500;
const WHO5_MAX_SCORE = 25;
const WHO5_COUNSELOR_THRESHOLD = 12;
const WHO5_GOOD_THRESHOLD = 18;
const WHO5_IMPORTANCE_NOTE = 'Đánh giá cảm xúc trong 2 tuần qua.';
const MOOD_STRIP_DAYS = 14;
const MOOD_MAGNIFIER_OMEGA = 22;
const MOOD_MAGNIFIER_EPSILON = 0.001;
const MOOD_MAGNIFIER_CARD_SCALE_GAIN = 0.04;
const MOOD_MAGNIFIER_CARD_LIFT_PX = 2;
const MOOD_MAGNIFIER_ICON_SCALE_GAIN = 0.36;
const MOOD_MAGNIFIER_ICON_LIFT_PX = 3;
const weekdayFormatter = new Intl.DateTimeFormat('vi-VN', { weekday: 'narrow' });
const dayMonthFormatter = new Intl.DateTimeFormat('vi-VN', { day: '2-digit', month: '2-digit' });

function errorText(error: unknown): string {
    return error instanceof ApiError ? error.message : 'Yêu cầu thất bại. Thử lại.';
}

function localDayKey(date: Date): number {
    return date.getFullYear() * 10000 + date.getMonth() * 100 + date.getDate();
}

interface MoodStripDay {
    dayLabel: string;
    weekdayLabel: string;
    dayOfMonth: number;
    checkin: MoodCheckin | undefined;
}

function recentMoodDays(checkins: MoodCheckin[], now: Date): MoodStripDay[] {
    const latestByDay = new Map<number, { checkin: MoodCheckin; timestamp: number }>();
    for (const checkin of checkins) {
        const createdAt = Date.parse(checkin.created_at);
        if (Number.isNaN(createdAt)) continue;
        const key = localDayKey(new Date(createdAt));
        const existing = latestByDay.get(key);
        if (!existing || existing.timestamp < createdAt) {
            latestByDay.set(key, { checkin, timestamp: createdAt });
        }
    }
    return Array.from({ length: MOOD_STRIP_DAYS }, (_, index) => {
        const day = new Date(now.getFullYear(), now.getMonth(), now.getDate() - (MOOD_STRIP_DAYS - 1 - index));
        return {
            dayLabel: dayMonthFormatter.format(day),
            weekdayLabel: weekdayFormatter.format(day),
            dayOfMonth: day.getDate(),
            checkin: latestByDay.get(localDayKey(day))?.checkin,
        };
    });
}

function keepCreatedDuringLoad<T extends { id: string }>(current: T[], loaded: T[]): T[] {
    const loadedIds = new Set(loaded.map((item) => item.id));
    return [...current.filter((item) => !loadedIds.has(item.id)), ...loaded];
}

function who5Tone(score: number): 'orange' | 'blue' | 'green' {
    if (score <= WHO5_COUNSELOR_THRESHOLD) return 'orange';
    if (score < WHO5_GOOD_THRESHOLD) return 'blue';
    return 'green';
}

function formatShortDay(iso?: string): string {
    if (!iso) return '';
    const parsed = Date.parse(iso);
    return Number.isNaN(parsed) ? '' : dayMonthFormatter.format(parsed);
}

function useMoodHoverMagnifier(disabled: boolean) {
    const groupRef = useRef<HTMLDivElement | null>(null);
    const buttonRefs = useRef<(HTMLButtonElement | null)[]>(MOOD_LEVELS.map(() => null));
    const iconRefs = useRef<(SVGSVGElement | null)[]>(MOOD_LEVELS.map(() => null));
    const lastZIndexRef = useRef<string[]>(MOOD_LEVELS.map(() => ''));
    const currentRef = useRef<number[]>(MOOD_LEVELS.map(() => 0));
    const targetRef = useRef<number[]>(MOOD_LEVELS.map(() => 0));
    const velocityRef = useRef<number[]>(MOOD_LEVELS.map(() => 0));
    const pointerInsideRef = useRef(false);
    const metricsRef = useRef<{ centers: number[]; radius: number } | null>(null);
    const animationFrameIdRef = useRef(0);
    const lastTimeRef = useRef(0);

    const clearStyles = useCallback(() => {
        groupRef.current?.classList.remove('is-magnifying');
        for (let index = 0; index < MOOD_LEVELS.length; index += 1) {
            const button = buttonRefs.current[index];
            if (button) {
                button.style.transform = '';
                if (lastZIndexRef.current[index] !== '') {
                    button.style.zIndex = '';
                    lastZIndexRef.current[index] = '';
                }
            }
            const icon = iconRefs.current[index];
            if (icon) {
                icon.style.transform = '';
            }
        }
    }, []);

    const applyStyles = useCallback((values: readonly number[]) => {
        for (let index = 0; index < MOOD_LEVELS.length; index += 1) {
            const button = buttonRefs.current[index];
            if (!button) continue;
            const intensity = Math.max(0, Math.min(1, values[index] ?? 0));
            const cardScale = 1 + MOOD_MAGNIFIER_CARD_SCALE_GAIN * intensity;
            const cardLift = -MOOD_MAGNIFIER_CARD_LIFT_PX * intensity;
            const rawIconScale = 1 + MOOD_MAGNIFIER_ICON_SCALE_GAIN * intensity;
            const iconScale = button.classList.contains('is-selected')
                ? Math.max(1.12, rawIconScale)
                : rawIconScale;
            const iconLift = -MOOD_MAGNIFIER_ICON_LIFT_PX * intensity;
            const layer = intensity > 0.55 ? '3' : intensity > 0.15 ? '2' : '0';
            button.style.transform = `translate3d(0, ${cardLift.toFixed(2)}px, 0) scale(${cardScale.toFixed(4)})`;
            if (lastZIndexRef.current[index] !== layer) {
                lastZIndexRef.current[index] = layer;
                button.style.zIndex = layer;
            }
            const icon = iconRefs.current[index] ?? button.querySelector('svg');
            if (icon) {
                iconRefs.current[index] = icon;
                icon.style.transform = `translate3d(0, ${iconLift.toFixed(2)}px, 0) scale(${iconScale.toFixed(4)})`;
            }
        }
    }, []);

    const measureMetrics = useCallback(() => {
        const group = groupRef.current;
        if (!group) return null;
        const rect = group.getBoundingClientRect();
        if (rect.width <= 0) return null;
        const count = MOOD_LEVELS.length;
        const gap = Number.parseFloat(window.getComputedStyle(group).columnGap) || 8;
        const slotWidth = Math.max(1, (rect.width - gap * (count - 1)) / count);
        const centers = new Array<number>(count);
        for (let index = 0; index < count; index += 1) {
            centers[index] = rect.left + index * (slotWidth + gap) + slotWidth * 0.5;
        }
        const measured = { centers, radius: Math.max(slotWidth * 1.9, 110) };
        metricsRef.current = measured;
        return measured;
    }, []);

    const step = useCallback(
        (now: number) => {
            animationFrameIdRef.current = 0;
            const previous = lastTimeRef.current || now;
            lastTimeRef.current = now;
            const deltaSeconds = Math.min(0.05, Math.max(0.001, (now - previous) / 1000));
            const decay = Math.exp(-MOOD_MAGNIFIER_OMEGA * deltaSeconds);
            const current = currentRef.current;
            const target = targetRef.current;
            const velocity = velocityRef.current;
            let settled = true;

            for (let index = 0; index < MOOD_LEVELS.length; index += 1) {
                const delta = current[index] - target[index];
                const dampingStep = (velocity[index] + MOOD_MAGNIFIER_OMEGA * delta) * deltaSeconds;
                const nextVelocity = (velocity[index] - MOOD_MAGNIFIER_OMEGA * dampingStep) * decay;
                const nextValue = target[index] + (delta + dampingStep) * decay;
                if (
                    Math.abs(target[index] - nextValue) < MOOD_MAGNIFIER_EPSILON &&
                    Math.abs(nextVelocity) < MOOD_MAGNIFIER_EPSILON
                ) {
                    current[index] = target[index];
                    velocity[index] = 0;
                } else {
                    current[index] = nextValue;
                    velocity[index] = nextVelocity;
                    settled = false;
                }
            }

            applyStyles(current);

            if (!settled) {
                animationFrameIdRef.current = window.requestAnimationFrame(step);
                return;
            }
            if (!pointerInsideRef.current) {
                clearStyles();
            }
        },
        [applyStyles, clearStyles],
    );

    const ensureRunning = useCallback(() => {
        if (animationFrameIdRef.current !== 0) return;
        groupRef.current?.classList.add('is-magnifying');
        lastTimeRef.current = performance.now();
        animationFrameIdRef.current = window.requestAnimationFrame(step);
    }, [step]);

    const resetTargets = useCallback(() => {
        pointerInsideRef.current = false;
        metricsRef.current = null;
        let hasActiveValue = false;
        for (let index = 0; index < MOOD_LEVELS.length; index += 1) {
            targetRef.current[index] = 0;
            if (currentRef.current[index] > MOOD_MAGNIFIER_EPSILON || Math.abs(velocityRef.current[index]) > MOOD_MAGNIFIER_EPSILON) {
                hasActiveValue = true;
            }
        }
        if (hasActiveValue && isMotionAllowed()) {
            ensureRunning();
            return;
        }
        if (animationFrameIdRef.current !== 0) {
            window.cancelAnimationFrame(animationFrameIdRef.current);
            animationFrameIdRef.current = 0;
        }
        for (let index = 0; index < MOOD_LEVELS.length; index += 1) {
            currentRef.current[index] = 0;
            velocityRef.current[index] = 0;
        }
        clearStyles();
    }, [clearStyles, ensureRunning]);

    useEffect(() => {
        if (disabled) {
            resetTargets();
        }
    }, [disabled, resetTargets]);

    useEffect(() => {
        const invalidateMetrics = () => {
            metricsRef.current = null;
        };
        window.addEventListener('resize', invalidateMetrics, { passive: true });
        return () => {
            window.removeEventListener('resize', invalidateMetrics);
            if (animationFrameIdRef.current !== 0) {
                window.cancelAnimationFrame(animationFrameIdRef.current);
                animationFrameIdRef.current = 0;
            }
        };
    }, []);

    const updateFromClientX = useCallback(
        (clientX: number) => {
            const metrics = metricsRef.current ?? measureMetrics();
            if (!metrics) return;
            for (let index = 0; index < MOOD_LEVELS.length; index += 1) {
                const distance = Math.abs(clientX - metrics.centers[index]);
                if (distance >= metrics.radius) {
                    targetRef.current[index] = 0;
                } else {
                    targetRef.current[index] = 0.5 * (1 + Math.cos((Math.PI * distance) / metrics.radius));
                }
            }
            ensureRunning();
        },
        [ensureRunning, measureMetrics],
    );

    const handlePointerEnter = useCallback(
        (event: ReactPointerEvent<HTMLDivElement>) => {
            if (disabled || event.pointerType === 'touch' || !isMotionAllowed()) return;
            pointerInsideRef.current = true;
            measureMetrics();
            updateFromClientX(event.clientX);
        },
        [disabled, measureMetrics, updateFromClientX],
    );

    const handlePointerMove = useCallback(
        (event: ReactPointerEvent<HTMLDivElement>) => {
            if (disabled || event.pointerType === 'touch' || !isMotionAllowed()) return;
            pointerInsideRef.current = true;
            updateFromClientX(event.clientX);
        },
        [disabled, updateFromClientX],
    );

    const handlePointerLeave = useCallback(() => {
        resetTargets();
    }, [resetTargets]);

    const buttonRefCallbacks = useMemo(
        () =>
            MOOD_LEVELS.map((_, index) => (element: HTMLButtonElement | null) => {
                buttonRefs.current[index] = element;
                iconRefs.current[index] = element?.querySelector('svg') ?? null;
            }),
        [],
    );

    return {
        groupRef,
        buttonRefCallbacks,
        handlePointerEnter,
        handlePointerMove,
        handlePointerLeave,
    };
}

const WellnessCheckinSection = memo(function WellnessCheckinSection({
    resetNonce,
    getLockGeneration,
    onCheckinSaved,
}: {
    resetNonce: number;
    getLockGeneration: () => number;
    onCheckinSaved: (result: MoodCheckinResult, generationAtStart: number) => void;
}) {
    const [selectedMood, setSelectedMood] = useState<number | null>(null);
    const artworkRef = useRef<HTMLDivElement>(null);
    const { play } = useNativeShieldReaction(artworkRef);
    const [selectedTag, setSelectedTag] = useState<string | null>(null);
    const [note, setNote] = useState('');
    const [isSubmittingCheckin, setIsSubmittingCheckin] = useState(false);
    const [checkinError, setCheckinError] = useState<string | null>(null);
    const submittingCheckinRef = useRef(false);
    const lastResetNonceRef = useRef(resetNonce);

    useEffect(() => {
        if (resetNonce === lastResetNonceRef.current) {
            return;
        }
        lastResetNonceRef.current = resetNonce;
        setSelectedMood(null);
        setSelectedTag(null);
        setNote('');
        setCheckinError(null);
    }, [resetNonce]);

    useEffect(() => {
        play('mood', { level: selectedMood });
    }, [selectedMood, play]);

    async function submitCheckin(event: FormEvent) {
        event.preventDefault();
        if (selectedMood === null || submittingCheckinRef.current || isSubmittingCheckin) return;
        submittingCheckinRef.current = true;
        setIsSubmittingCheckin(true);
        setCheckinError(null);
        const generationAtStart = getLockGeneration();
        const cleanNote = note.trim();
        try {
            const result = await apiClient.createMoodCheckin({
                mood_level: selectedMood,
                context_tag: selectedTag ?? undefined,
                note: cleanNote || undefined,
            });
            if (getLockGeneration() === generationAtStart) {
                setSelectedMood(null);
                setSelectedTag(null);
                setNote('');
                onCheckinSaved(result, generationAtStart);
            }
        } catch (error) {
            if (getLockGeneration() === generationAtStart) {
                setCheckinError(errorText(error));
            }
        } finally {
            submittingCheckinRef.current = false;
            setIsSubmittingCheckin(false);
        }
    }

    const noteCount = Array.from(note).length;
    const selectedMoodMeta = selectedMood === null ? null : MOOD_META[selectedMood];
    const moodMagnifier = useMoodHoverMagnifier(isSubmittingCheckin);

    return (
        <>
            <header className="st-well-question">
                <KeBenShield ref={artworkRef} size={64} mood="calm" />
                <h1 className="st-page-title" id="st-well-question">Hôm nay bạn thế nào?</h1>
            </header>

            <form className="st-well-checkin" onSubmit={submitCheckin}>
                    <fieldset className="st-well-fieldset" aria-labelledby="st-well-question">
                        <div
                            ref={moodMagnifier.groupRef}
                            className="st-well-moods"
                            onPointerEnter={moodMagnifier.handlePointerEnter}
                            onPointerMove={moodMagnifier.handlePointerMove}
                            onPointerLeave={moodMagnifier.handlePointerLeave}
                        >
                            {MOOD_LEVELS.map((level, index) => {
                                const meta = MOOD_META[level];
                                const Icon = meta.icon;
                                const isSelected = selectedMood === level;
                                return (
                                    <button
                                        key={level}
                                        ref={moodMagnifier.buttonRefCallbacks[index]}
                                        type="button"
                                        className={`st-well-mood st-tone-${meta.tone}${isSelected ? ' is-selected' : ''}`}
                                        aria-pressed={isSelected}
                                        aria-label={`${meta.label}, mức ${level} trên 5`}
                                        disabled={isSubmittingCheckin}
                                        onClick={() => {
                                            setCheckinError(null);
                                            setSelectedMood((current) => (current === level ? null : level));
                                        }}
                                    >
                                        <Icon size={30} strokeWidth={1.9} aria-hidden="true" />
                                        <span className="st-well-mood-label">{meta.label}</span>
                                    </button>
                                );
                            })}
                        </div>
                    </fieldset>

                    <Disclosure open={Boolean(selectedMoodMeta)}>
                        <div className="st-well-details">
                            <div className="st-field">
                                <span className="st-label" id="st-well-tag-label">
                                    Bối cảnh
                                </span>
                                <div className="st-well-tags" role="group" aria-labelledby="st-well-tag-label">
                                    {CONTEXT_TAGS.map(({ label, icon: Icon }) => {
                                        const isSelected = selectedTag === label;
                                        return (
                                            <button
                                                key={label}
                                                type="button"
                                                className={`st-well-tag${isSelected ? ' is-selected' : ''}`}
                                                aria-pressed={isSelected}
                                                disabled={isSubmittingCheckin}
                                                onClick={() => setSelectedTag(isSelected ? null : label)}
                                            >
                                                <Icon size={16} aria-hidden="true" />
                                                {label}
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>
                            <label className="st-field">
                                <span className="st-well-field-head">
                                    <span className="st-label">Ghi chú</span>
                                    {noteCount >= 350 ? (
                                        <span className="st-hint st-mono">{noteCount}/{MAX_CHECKIN_NOTE_SCALARS}</span>
                                    ) : null}
                                </span>
                                <textarea
                                    className="st-textarea"
                                    rows={2}
                                    value={note}
                                    placeholder="Ghi chú (tùy chọn)"
                                    disabled={isSubmittingCheckin}
                                    onChange={(event) => {
                                        const value = event.currentTarget.value;
                                        setNote(value.length <= MAX_CHECKIN_NOTE_SCALARS
                                            ? value
                                            : Array.from(value).slice(0, MAX_CHECKIN_NOTE_SCALARS).join(''));
                                        setCheckinError(null);
                                    }}
                                />
                            </label>
                            <button
                                type="submit"
                                className="st-btn st-btn--primary st-btn--block st-btn--lg"
                                disabled={isSubmittingCheckin}
                            >
                                {isSubmittingCheckin ? <Loader2 size={18} className="icon-spin" aria-hidden="true" /> : null}
                                {isSubmittingCheckin ? 'Đang lưu…' : 'Lưu cảm xúc'}
                            </button>
                        </div>
                    </Disclosure>

                    {checkinError ? (
                        <Notice tone="orange" icon={CircleAlert} role="alert">
                            {checkinError}
                        </Notice>
                    ) : null}
                </form>
        </>
    );
});

export const WellnessView = memo(function WellnessView({
    user,
    onUserUpdated,
    passcodeUnlocked,
    onPasscodeUnlocked,
    onPasscodeLocked,
    onOpenCompanion,
    onOpenReport,
    active = true,
}: WellnessViewProps) {
    const [lastCheckinResult, setLastCheckinResult] = useState<MoodCheckinResult | null>(null);

    const [localHistoryUnlocked, setLocalHistoryUnlocked] = useState(false);
    const [isPasscodeSheetOpen, setIsPasscodeSheetOpen] = useState(false);
    const isHistoryUnlocked = passcodeUnlocked !== undefined ? passcodeUnlocked : localHistoryUnlocked;
    const [checkins, setCheckins] = useState<MoodCheckin[]>([]);
    const [assessments, setAssessments] = useState<WHO5Assessment[]>([]);
    const [isLoadingHistory, setIsLoadingHistory] = useState(false);
    const [historyError, setHistoryError] = useState<string | null>(null);
    const [historyReloadNonce, setHistoryReloadNonce] = useState(0);
    const [checkinResetNonce, setCheckinResetNonce] = useState(0);

    const [isWHO5Open, setIsWHO5Open] = useState(false);
    const [isWHO5TouchHintOpen, setIsWHO5TouchHintOpen] = useState(false);
    const [lastWHO5Entry, setLastWHO5Entry] = useState<{
        result: WHO5Result;
        analysis: WHO5AnalysisResult;
    } | null>(null);
    const who5TriggerRef = useRef<HTMLDivElement>(null);
    const who5ButtonRef = useRef<HTMLButtonElement>(null);
    const isHistoryUnlockedRef = useRef(isHistoryUnlocked);
    isHistoryUnlockedRef.current = isHistoryUnlocked;
    const prevHistoryUnlockedRef = useRef(isHistoryUnlocked);
    const lockGenerationRef = useRef(0);

    useEffect(() => {
        lockGenerationRef.current += 1;
        setLocalHistoryUnlocked(false);
        setIsPasscodeSheetOpen(false);
        setCheckins([]);
        setAssessments([]);
        setLastCheckinResult(null);
        setLastWHO5Entry(null);
        setIsWHO5Open(false);
        setIsWHO5TouchHintOpen(false);
        setIsLoadingHistory(false);
        setHistoryError(null);
    }, [user.id]);

    useEffect(() => {
        const wasUnlocked = prevHistoryUnlockedRef.current;
        prevHistoryUnlockedRef.current = isHistoryUnlocked;
        if (!isHistoryUnlocked) {
            if (wasUnlocked) {
                lockGenerationRef.current += 1;
                setCheckinResetNonce((count) => count + 1);
                setLastCheckinResult(null);
                setLastWHO5Entry(null);
                setIsWHO5Open(false);
            }
            setCheckins([]);
            setAssessments([]);
            setHistoryError(null);
            setIsLoadingHistory(false);
            return;
        }
        const controller = new AbortController();
        setIsLoadingHistory(true);
        setHistoryError(null);
        Promise.allSettled([
            apiClient.listMoodCheckins(controller.signal),
            apiClient.listWHO5(controller.signal),
        ])
            .then(([checkinsOutcome, assessmentsOutcome]) => {
                if (controller.signal.aborted) return;
                const errors: string[] = [];
                if (checkinsOutcome.status === 'fulfilled') {
                    setCheckins((current) => keepCreatedDuringLoad(current, checkinsOutcome.value));
                } else {
                    errors.push(errorText(checkinsOutcome.reason));
                }
                if (assessmentsOutcome.status === 'fulfilled') {
                    setAssessments((current) =>
                        keepCreatedDuringLoad(current, assessmentsOutcome.value),
                    );
                } else {
                    errors.push(errorText(assessmentsOutcome.reason));
                }
                if (errors.length > 0) {
                    setHistoryError(errors[0]);
                }
            })
            .finally(() => {
                if (!controller.signal.aborted) setIsLoadingHistory(false);
            });
        return () => controller.abort();
    }, [historyReloadNonce, isHistoryUnlocked, user.id]);

    useEffect(() => {
        if (isHistoryUnlocked) return;
        function handleVisibilityChange() {
            if (document.visibilityState !== 'visible') {
                lockGenerationRef.current += 1;
                setCheckinResetNonce((count) => count + 1);
                setIsPasscodeSheetOpen(false);
                setIsWHO5Open(false);
                setLastCheckinResult(null);
                setLastWHO5Entry(null);
                setCheckins([]);
                setAssessments([]);
            }
        }
        document.addEventListener('visibilitychange', handleVisibilityChange);
        return () => document.removeEventListener('visibilitychange', handleVisibilityChange);
    }, [isHistoryUnlocked]);

    function unlockHistory() {
        if (passcodeUnlocked === undefined) {
            setLocalHistoryUnlocked(true);
        }
        onPasscodeUnlocked?.();
    }

    const lockHistory = useCallback(() => {
        lockGenerationRef.current += 1;
        setCheckinResetNonce((count) => count + 1);
        isHistoryUnlockedRef.current = false;
        prevHistoryUnlockedRef.current = false;
        if (passcodeUnlocked === undefined) {
            setLocalHistoryUnlocked(false);
        }
        setCheckins([]);
        setAssessments([]);
        setLastCheckinResult(null);
        setLastWHO5Entry(null);
        setIsWHO5Open(false);
        setHistoryError(null);
        onPasscodeLocked?.();
    }, [onPasscodeLocked, passcodeUnlocked]);

    const retryHistory = useCallback(() => {
        setHistoryReloadNonce((count) => count + 1);
    }, []);

    const getLockGeneration = useCallback(() => lockGenerationRef.current, []);

    const handleCheckinSaved = useCallback((result: MoodCheckinResult, generationAtStart: number) => {
        if (lockGenerationRef.current !== generationAtStart) {
            return;
        }
        setLastCheckinResult(result);
        if (isHistoryUnlockedRef.current) {
            setCheckins((current) => [result.checkin, ...current]);
        }
    }, []);

    useEffect(() => {
        if (!active || !isWHO5TouchHintOpen) return;
        function handleOutsidePointerDown(event: PointerEvent) {
            const target = event.target;
            if (target instanceof Node && !who5TriggerRef.current?.contains(target)) {
                setIsWHO5TouchHintOpen(false);
            }
        }
        function handleKeyDown(event: KeyboardEvent) {
            if (event.key === 'Escape') {
                setIsWHO5TouchHintOpen(false);
            }
        }
        document.addEventListener('pointerdown', handleOutsidePointerDown, true);
        window.addEventListener('keydown', handleKeyDown);
        return () => {
            document.removeEventListener('pointerdown', handleOutsidePointerDown, true);
            window.removeEventListener('keydown', handleKeyDown);
        };
    }, [active, isWHO5TouchHintOpen]);

    const handleOpenCompanionPlain = useCallback(() => {
        onOpenCompanion();
    }, [onOpenCompanion]);

    const handleCloseWHO5 = useCallback(() => {
        setIsWHO5Open(false);
    }, []);

    const handleWHO5OpenCompanion = useCallback(
        (handoff: WHO5ChatHandoff) => {
            setIsWHO5Open(false);
            onOpenCompanion(handoff);
        },
        [onOpenCompanion],
    );

    const handleWHO5OpenReport = useCallback(() => {
        setIsWHO5Open(false);
        onOpenReport();
    }, [onOpenReport]);

    const handleWHO5Click = useCallback(() => {
        setIsWHO5TouchHintOpen(false);
        setIsWHO5Open(true);
        void loadWHO5AnalysisModule().catch(() => {});
    }, []);

    const completeWHO5 = useCallback(
        (result: WHO5Result, analysis: WHO5AnalysisResult, generationAtStart: number) => {
            if (lockGenerationRef.current !== generationAtStart) {
                return;
            }
            setLastWHO5Entry({ result, analysis });
            if (isHistoryUnlockedRef.current) {
                setAssessments((current) => [result.assessment, ...current]);
            }
        },
        [],
    );

    const latestAssessment = isHistoryUnlocked ? assessments[0] : undefined;
    const latestTone = latestAssessment ? who5Tone(latestAssessment.total_score) : 'blue';
    const latestShortDay = latestAssessment ? formatShortDay(latestAssessment.created_at) : '';
    const todayKey = localDayKey(new Date());
    const moodDays = useMemo(() => recentMoodDays(checkins, new Date()), [checkins, todayKey]);

    return (
        <div className="st-page st-well">
            <WellnessCheckinSection
                key={user.id}
                resetNonce={checkinResetNonce}
                getLockGeneration={getLockGeneration}
                onCheckinSaved={handleCheckinSaved}
            />

            <div className="st-well-stack">
                <div className="st-well-feedback" role="status" aria-live="polite">
                    {lastCheckinResult ? (
                        <CheckinResultCard
                            result={lastCheckinResult}
                            onOpenCompanion={handleOpenCompanionPlain}
                            onOpenReport={onOpenReport}
                        />
                    ) : null}
                </div>

                    <section className="st-well-who5" aria-labelledby="st-well-who5-title">
                        <div
                            ref={who5TriggerRef}
                            className={`st-well-who5-trigger st-tone-${latestTone}${isWHO5TouchHintOpen ? ' is-hint-open' : ''}`}
                            data-hint-open={isWHO5TouchHintOpen ? 'true' : 'false'}
                        >
                            <div className="st-well-who5-row">
                                <button
                                    ref={who5ButtonRef}
                                    type="button"
                                    className="st-well-who5-open"
                                    aria-describedby="st-well-who5-importance"
                                    onClick={handleWHO5Click}
                                >
                                    {latestAssessment ? (
                                        <WHO5RingGauge score={latestAssessment.total_score} decorative />
                                    ) : (
                                        <span className="st-well-who5-icon" aria-hidden="true">
                                            <HeartPulse size={22} />
                                        </span>
                                    )}
                                    <span className="st-well-who5-text">
                                        <span className="st-well-who5-title" id="st-well-who5-title">
                                            Nhìn lại 2 tuần
                                        </span>
                                        {latestAssessment ? (
                                            <span className="st-well-who5-sub st-small st-mono">
                                                Gần nhất: {latestAssessment.total_score}/{WHO5_MAX_SCORE}
                                                {latestShortDay ? ` · ${latestShortDay}` : ''}
                                            </span>
                                        ) : (
                                            <span className="st-muted st-small">5 câu hỏi ngắn</span>
                                        )}
                                    </span>
                                    <ChevronRight size={18} className="st-muted" aria-hidden="true" />
                                </button>
                                <span className="st-well-who5-divider" aria-hidden="true" />
                                <button
                                    type="button"
                                    className="st-icon-btn st-well-who5-info-btn"
                                    aria-label="Tìm hiểu về Nhìn lại 2 tuần"
                                    aria-expanded={isWHO5TouchHintOpen}
                                    aria-controls="st-well-who5-importance"
                                    onClick={() => setIsWHO5TouchHintOpen((prev) => !prev)}
                                >
                                    <Info size={18} aria-hidden="true" />
                                </button>
                            </div>

                            <div className="st-well-who5-hint-shell">
                                <div className="st-well-who5-hint-inner">
                                    <p className="st-well-who5-hint" id="st-well-who5-importance">
                                        <Info size={14} className="st-well-who5-hint-icon" aria-hidden="true" />
                                        <span>{WHO5_IMPORTANCE_NOTE}</span>
                                    </p>
                                </div>
                            </div>
                        </div>

                        <div role="status" aria-live="polite">
                            {lastWHO5Entry ? (
                                <div
                                    className={`st-well-who5-banner st-tone-${
                                        lastWHO5Entry.result.suggest_counselor
                                            ? 'orange'
                                            : who5Tone(lastWHO5Entry.result.assessment.total_score)
                                    }`}
                                >
                                    <p className="st-who5-banner-headline">{lastWHO5Entry.analysis.headline}</p>
                                    <p className="st-well-guidance">{lastWHO5Entry.analysis.summary}</p>
                                    <div className="st-well-actions">
                                        <button
                                            type="button"
                                            className="st-btn st-btn--primary"
                                            onClick={() =>
                                                onOpenCompanion({
                                                    assessmentId: lastWHO5Entry.result.assessment.id,
                                                    openerMessage: lastWHO5Entry.analysis.chat_opener,
                                                })
                                            }
                                        >
                                            <MessageCircleHeart size={17} aria-hidden="true" />
                                            Trò chuyện với AI
                                        </button>
                                        {lastWHO5Entry.result.suggest_counselor ? (
                                            <button type="button" className="st-btn" onClick={onOpenReport}>
                                                <ShieldCheck size={17} aria-hidden="true" />
                                                Nhắn chuyên viên tham vấn
                                            </button>
                                        ) : null}
                                    </div>
                                </div>
                            ) : null}
                        </div>
                    </section>

                {isHistoryUnlocked ? (
                    <WellnessJournal
                        moodDays={moodDays}
                        checkins={checkins}
                        assessments={assessments}
                        isLoadingHistory={isLoadingHistory}
                        historyError={historyError}
                        onRetry={retryHistory}
                        onLock={lockHistory}
                    />
                ) : (
                    <section className="st-well-history-locked" aria-labelledby="st-well-locked-title">
                        <button
                            type="button"
                            className="st-well-history-lock-btn"
                            onClick={() => setIsPasscodeSheetOpen(true)}
                        >
                            <span className="st-well-history-lock-icon" aria-hidden="true">
                                <Lock size={20} />
                            </span>
                            <span className="st-well-history-lock-text">
                                <span className="st-well-history-lock-title" id="st-well-locked-title">
                                    Lịch sử
                                </span>
                                <span className="st-muted st-small">
                                    {user.has_passcode ? 'Nhập mã 4 số' : 'Tạo mã 4 số'}
                                </span>
                            </span>
                            <ChevronRight size={18} className="st-muted" aria-hidden="true" />
                        </button>
                    </section>
                )}
            </div>

            {isPasscodeSheetOpen ? (
                <SectionErrorBoundary
                    presentation="modal"
                    resetKey="wellness-passcode"
                    label="mã khóa"
                    onDismiss={() => setIsPasscodeSheetOpen(false)}
                >
                    <Suspense
                        fallback={
                            <div className="st-suspense-toast" role="status">
                                Đang mở khóa…
                            </div>
                        }
                    >
                        <PasscodeSheet
                            mode={user.has_passcode ? 'unlock' : 'setup'}
                            reason="Nhập mã 4 số để mở lịch sử."
                            onClose={() => setIsPasscodeSheetOpen(false)}
                            onUnlocked={unlockHistory}
                            onUserUpdated={onUserUpdated}
                        />
                    </Suspense>
                </SectionErrorBoundary>
            ) : null}

            {isWHO5Open ? (
                <WHO5Sheet
                    getLockGeneration={getLockGeneration}
                    onClose={handleCloseWHO5}
                    onCompleted={completeWHO5}
                    onOpenCompanion={handleWHO5OpenCompanion}
                    onOpenReport={handleWHO5OpenReport}
                />
            ) : null}
        </div>
    );
});

const WellnessJournal = memo(function WellnessJournal({
    moodDays,
    checkins,
    assessments,
    isLoadingHistory,
    historyError,
    onRetry,
    onLock,
}: {
    moodDays: MoodStripDay[];
    checkins: MoodCheckin[];
    assessments: WHO5Assessment[];
    isLoadingHistory: boolean;
    historyError: string | null;
    onRetry: () => void;
    onLock: () => void;
}) {
    const recordedDaysCount = moodDays.reduce((count, day) => count + (day.checkin ? 1 : 0), 0);

    return (
        <section className="st-well-journal" aria-labelledby="st-well-list-title">
            <div className="st-well-list-head">
                <h2 className="st-section-title" id="st-well-list-title">
                    Lịch sử
                    {isLoadingHistory ? <Loader2 size={16} className="icon-spin st-muted" aria-label="Đang tải" /> : null}
                </h2>
                <button type="button" className="st-btn st-btn--sm st-well-lock-btn" onClick={onLock}>
                    <Lock size={14} aria-hidden="true" />
                    Khóa
                </button>
            </div>

            {historyError ? (
                <Notice tone="orange" icon={CircleAlert} role="alert">
                    <p>{historyError}</p>
                    <button type="button" className="st-btn st-btn--ghost" onClick={onRetry}>
                        <RefreshCw size={15} aria-hidden="true" />
                        Thử lại
                    </button>
                </Notice>
            ) : null}

            {isLoadingHistory && checkins.length === 0 && assessments.length === 0 ? (
                <Skeleton variant="list" rows={3} label="Đang tải lịch sử…" />
            ) : null}

            <section className="st-well-card st-well-journal-chart" aria-labelledby="st-well-history-title">
                <div className="st-well-card-head">
                    <h3 className="st-well-card-title" id="st-well-history-title">
                        14 ngày qua
                    </h3>
                    <span className="st-well-card-meta st-mono">
                        {recordedDaysCount}/{MOOD_STRIP_DAYS} ngày
                    </span>
                </div>
                <ol className="st-well-strip" aria-label="Cảm xúc 14 ngày qua">
                    {moodDays.map(({ dayLabel, weekdayLabel, dayOfMonth, checkin }) => {
                        const meta = checkin ? MOOD_META[checkin.mood_level] : undefined;
                        const Icon = meta?.icon;
                        return (
                            <li
                                key={dayLabel}
                                className={`st-well-strip-day${meta ? ` st-tone-${meta.tone} is-filled` : ''}`}
                                title={meta ? `${dayLabel}: ${meta.label}` : `${dayLabel}: chưa ghi`}
                            >
                                <span className="sr-only">
                                    {meta ? `${dayLabel}: ${meta.label}` : `${dayLabel}: chưa ghi`}
                                </span>
                                <span className="st-well-strip-icon" aria-hidden="true">
                                    {Icon ? <Icon size={15} /> : null}
                                </span>
                                <span className="st-well-strip-track" aria-hidden="true">
                                    <span
                                        className="st-well-strip-bar"
                                        style={{
                                            transform: `scaleY(${checkin ? checkin.mood_level / 5 : 0})`,
                                        }}
                                    />
                                </span>
                                <span className="st-well-strip-day-label" aria-hidden="true">
                                    {weekdayLabel}
                                    <br />
                                    {dayOfMonth}
                                </span>
                            </li>
                        );
                    })}
                </ol>
            </section>

            {!isLoadingHistory && !historyError && checkins.length === 0 && assessments.length === 0 ? (
                <div className="st-well-card st-empty st-well-empty">
                    <span>Chưa có dữ liệu.</span>
                </div>
            ) : null}

            {checkins.length > 0 ? (
                <div className="st-well-card st-well-group">
                    <div className="st-well-group-head">
                        <h3 className="st-well-card-title">Ghi nhận cảm xúc</h3>
                        <span className="st-well-card-meta st-mono">{checkins.length}</span>
                    </div>
                    <ul className="st-well-list">
                        {checkins.map((item) => {
                            const meta = MOOD_META[item.mood_level];
                            const Icon = meta?.icon ?? Clock;
                            return (
                                <li key={item.id} className="st-well-row">
                                    <span className={`st-well-row-icon st-tone-${meta?.tone ?? 'neutral'}`}>
                                        <Icon size={17} aria-hidden="true" />
                                    </span>
                                    <div className="st-well-row-body">
                                        <div className="st-well-row-head">
                                            <strong>{meta?.label ?? `Mức ${item.mood_level}`}</strong>
                                            {item.context_tag ? (
                                                <span className="st-muted st-small">· {item.context_tag}</span>
                                            ) : null}
                                            <span className="st-muted st-well-row-time">
                                                {formatShortDateTime(item.created_at)}
                                            </span>
                                        </div>
                                        {item.note ? <p className="st-muted st-small st-well-row-note">{item.note}</p> : null}
                                    </div>
                                </li>
                            );
                        })}
                    </ul>
                </div>
            ) : null}

            {assessments.length > 0 ? (
                <div className="st-well-card st-well-group">
                    <div className="st-well-group-head">
                        <h3 className="st-well-card-title">Nhìn lại 2 tuần</h3>
                        <span className="st-well-card-meta st-mono">{assessments.length}</span>
                    </div>
                    <ul className="st-well-list">
                        {assessments.map((item) => (
                            <li key={item.id} className="st-well-row">
                                <span className={`st-well-row-icon st-tone-${who5Tone(item.total_score)}`}>
                                    <HeartPulse size={17} aria-hidden="true" />
                                </span>
                                <div className="st-well-row-body">
                                    <div className="st-well-row-head">
                                        <strong>Điểm nhìn lại</strong>
                                        <span className="st-muted st-well-row-time">
                                            {formatShortDateTime(item.created_at)}
                                        </span>
                                    </div>
                                    <div className={`st-well-mini st-tone-${who5Tone(item.total_score)}`}>
                                        <span className="st-well-mini-track" aria-hidden="true">
                                            <span
                                                className="st-well-mini-fill"
                                                style={{
                                                    transform: `scaleX(${Math.max(0, Math.min(1, item.total_score / WHO5_MAX_SCORE))})`,
                                                }}
                                            />
                                        </span>
                                        <strong className="st-mono">
                                            {item.total_score}/{WHO5_MAX_SCORE}
                                        </strong>
                                    </div>
                                </div>
                            </li>
                        ))}
                    </ul>
                </div>
            ) : null}
        </section>
    );
});

const CheckinResultCard = memo(function CheckinResultCard({
    result,
    onOpenCompanion,
    onOpenReport,
}: {
    result: MoodCheckinResult;
    onOpenCompanion: () => void;
    onOpenReport: () => void;
}) {
    const meta = MOOD_META[result.checkin.mood_level];
    const Icon = meta?.icon ?? MessageCircleHeart;
    return (
        <div className="st-well-result">
            <p className="st-well-result-title">
                <span className={`st-well-row-icon st-tone-${meta?.tone ?? 'neutral'}`}>
                    <Icon size={18} aria-hidden="true" />
                </span>
                Đã lưu: {meta?.label}
            </p>
            {result.suggest_support ? (
                <>
                    <p className="st-muted st-small">Bạn muốn trò chuyện với ai?</p>
                    <div className="st-well-actions">
                        <button type="button" className="st-btn st-btn--primary" onClick={onOpenCompanion}>
                            Mở trợ lý AI
                        </button>
                        <button type="button" className="st-btn" onClick={onOpenReport}>
                            Nhắn tư vấn viên
                        </button>
                    </div>
                </>
            ) : null}
        </div>
    );
});

function WHO5RingGauge({
    score,
    large = false,
    tone,
    decorative = false,
}: {
    score: number;
    large?: boolean;
    tone?: 'orange' | 'blue' | 'green';
    decorative?: boolean;
}) {
    const resolvedTone = tone ?? who5Tone(score);
    const ratio = Math.min(1, Math.max(0, score / WHO5_MAX_SCORE));
    const size = large ? 132 : 44;
    const strokeWidth = large ? 11 : 4;
    const center = size / 2;
    const radius = center - strokeWidth / 2;
    const circumference = 2 * Math.PI * radius;
    const dashOffset = circumference * (1 - ratio);

    return (
        <div
            className={`st-well-ring st-tone-${resolvedTone}${large ? ' st-well-ring--large' : ''}`}
            role={decorative ? undefined : 'meter'}
            aria-hidden={decorative ? true : undefined}
            aria-valuemin={decorative ? undefined : 0}
            aria-valuemax={decorative ? undefined : WHO5_MAX_SCORE}
            aria-valuenow={decorative ? undefined : score}
            aria-label={decorative ? undefined : 'Điểm Nhìn lại 2 tuần'}
        >
            <svg viewBox={`0 0 ${size} ${size}`} width={size} height={size} className="st-well-ring-svg" aria-hidden="true">
                <circle
                    cx={center}
                    cy={center}
                    r={radius}
                    strokeWidth={strokeWidth}
                    className="st-well-ring-track"
                />
                <circle
                    cx={center}
                    cy={center}
                    r={radius}
                    strokeWidth={strokeWidth}
                    strokeDasharray={circumference}
                    strokeDashoffset={dashOffset}
                    transform={`rotate(-90 ${center} ${center})`}
                    className="st-well-ring-arc"
                />
            </svg>
            <div className="st-well-ring-center st-mono" aria-hidden="true">
                <span className="st-well-ring-score">{score}</span>
                {large ? <span className="st-well-ring-max">/ {WHO5_MAX_SCORE}</span> : null}
            </div>
        </div>
    );
}

function WHO5Sheet({
    getLockGeneration,
    onClose,
    onCompleted,
    onOpenCompanion,
    onOpenReport,
}: {
    getLockGeneration: () => number;
    onClose: () => void;
    onCompleted: (result: WHO5Result, analysis: WHO5AnalysisResult, generationAtStart: number) => void;
    onOpenCompanion: (handoff: WHO5ChatHandoff) => void;
    onOpenReport: () => void;
}) {
    const [stage, setStage] = useState<'questions' | 'analyzing' | 'result'>('questions');
    const [currentIndex, setCurrentIndex] = useState(0);
    const [stepDirection, setStepDirection] = useState<'forward' | 'backward' | null>(null);
    const [answers, setAnswers] = useState<(number | null)[]>(() => WHO5_QUESTIONS.map(() => null));
    const [isSubmitting, setIsSubmitting] = useState(false);
    const [analyzingStepIndex, setAnalyzingStepIndex] = useState(0);
    const [result, setResult] = useState<WHO5Result | null>(null);
    const [analysis, setAnalysis] = useState<WHO5AnalysisResult | null>(null);
    const [errorMessage, setErrorMessage] = useState<string | null>(null);
    const [cooldownSeconds, setCooldownSeconds] = useState(0);
    const questionHeadingId = useId();
    const questionHeadingRef = useRef<HTMLHeadingElement>(null);
    const resultHeadingRef = useRef<HTMLDivElement>(null);
    const hasMountedRef = useRef(false);
    const submittingRef = useRef(false);
    const analysisAbortRef = useRef<AbortController | null>(null);
    const stepTimersRef = useRef<number[]>([]);

    const clearAnalysisTimers = useCallback(() => {
        for (const timerId of stepTimersRef.current) {
            window.clearTimeout(timerId);
        }
        stepTimersRef.current = [];
    }, []);

    useEffect(() => {
        void loadWHO5AnalysisModule().catch(() => {});
        return () => {
            clearAnalysisTimers();
            analysisAbortRef.current?.abort();
            analysisAbortRef.current = null;
        };
    }, [clearAnalysisTimers]);

    useEffect(() => {
        if (cooldownSeconds <= 0) return;
        const intervalId = window.setInterval(() => {
            setCooldownSeconds((prev) => (prev > 1 ? prev - 1 : 0));
        }, 1000);
        return () => window.clearInterval(intervalId);
    }, [cooldownSeconds > 0]);

    useEffect(() => {
        if (!hasMountedRef.current) {
            hasMountedRef.current = true;
            return;
        }
        if (stage === 'questions') {
            questionHeadingRef.current?.focus();
        }
    }, [currentIndex, stage]);

    useEffect(() => {
        if (stage === 'result') {
            resultHeadingRef.current?.focus();
        }
    }, [stage]);

    const answeredCount = answers.filter((answer) => answer !== null).length;
    const isComplete = answeredCount === WHO5_QUESTIONS.length;
    const isLastQuestion = currentIndex === WHO5_QUESTIONS.length - 1;
    const currentAnswer = answers[currentIndex];

    function goToQuestion(targetIndex: number) {
        const clamped = Math.min(Math.max(targetIndex, 0), WHO5_QUESTIONS.length - 1);
        if (clamped !== currentIndex) {
            setStepDirection(clamped > currentIndex ? 'forward' : 'backward');
            setCurrentIndex(clamped);
        }
    }

    function handleClose() {
        if (submittingRef.current || isSubmitting || stage === 'analyzing') {
            return;
        }
        onClose();
    }

    async function submit() {
        const [q1, q2, q3, q4, q5] = answers;
        if (
            q1 == null ||
            q2 == null ||
            q3 == null ||
            q4 == null ||
            q5 == null ||
            submittingRef.current ||
            isSubmitting ||
            cooldownSeconds > 0
        ) {
            return;
        }
        submittingRef.current = true;
        setIsSubmitting(true);
        setErrorMessage(null);
        const generationAtStart = getLockGeneration();
        let createdResult: WHO5Result;
        try {
            createdResult = await apiClient.createWHO5({ q1, q2, q3, q4, q5 });
            if (getLockGeneration() !== generationAtStart) {
                return;
            }
        } catch (error) {
            if (getLockGeneration() === generationAtStart) {
                if (error instanceof ApiError && error.status === 429 && error.retryAfterSeconds) {
                    setCooldownSeconds(error.retryAfterSeconds);
                }
                setErrorMessage(errorText(error));
            }
            submittingRef.current = false;
            setIsSubmitting(false);
            return;
        }

        setResult(createdResult);
        setAnalyzingStepIndex(0);
        setStage('analyzing');

        clearAnalysisTimers();
        for (let stepIdx = 1; stepIdx < WHO5_REASONING_STEP_STARTS_MS.length; stepIdx += 1) {
            const stepTimer = window.setTimeout(() => {
                setAnalyzingStepIndex(stepIdx);
            }, WHO5_REASONING_STEP_STARTS_MS[stepIdx]);
            stepTimersRef.current.push(stepTimer);
        }

        const controller = new AbortController();
        analysisAbortRef.current = controller;
        const minWaitPromise = new Promise<void>((resolve) => {
            const waitTimer = window.setTimeout(resolve, WHO5_MIN_ANALYSIS_MS);
            stepTimersRef.current.push(waitTimer);
        });
        const analysisPromise = apiClient
            .analyzeWHO5(createdResult.assessment.id, controller.signal)
            .catch(async () => {
                const analysisModule = await loadWHO5AnalysisModule();
                return analysisModule.buildLocalWHO5FallbackAnalysis(createdResult);
            });

        try {
            const [resolvedAnalysis] = await Promise.all([analysisPromise, minWaitPromise]);
            if (controller.signal.aborted || getLockGeneration() !== generationAtStart) {
                return;
            }
            clearAnalysisTimers();
            setAnalysis(resolvedAnalysis);
            setStage('result');
            onCompleted(createdResult, resolvedAnalysis, generationAtStart);
        } finally {
            if (analysisAbortRef.current === controller) {
                analysisAbortRef.current = null;
            }
            submittingRef.current = false;
            setIsSubmitting(false);
        }
    }

    if (stage === 'analyzing') {
        return (
            <Sheet title="Nhìn lại 2 tuần" onClose={handleClose} preventClose>
                <Suspense fallback={<Spinner label="Đang phân tích…" />}>
                    <WHO5AnalyzingStage stepIndex={analyzingStepIndex} />
                </Suspense>
            </Sheet>
        );
    }

    if (stage === 'result' && result && analysis) {
        return (
            <Sheet
                title="Nhìn lại 2 tuần"
                onClose={onClose}
                footer={
                    <div className="st-well-who5-result-actions">
                        <button
                            type="button"
                            className="st-btn st-btn--primary st-btn--block st-btn--lg"
                            onClick={() =>
                                onOpenCompanion({
                                    assessmentId: result.assessment.id,
                                    openerMessage: analysis.chat_opener,
                                })
                            }
                        >
                            <MessageCircleHeart size={18} aria-hidden="true" />
                            Trò chuyện với AI
                        </button>
                        {result.suggest_counselor ? (
                            <button
                                type="button"
                                className="st-btn st-btn--block st-btn--lg"
                                onClick={onOpenReport}
                            >
                                <ShieldCheck size={18} aria-hidden="true" />
                                Nhắn chuyên viên tham vấn
                            </button>
                        ) : null}
                        <button
                            type="button"
                            className="st-btn st-btn--ghost st-btn--block st-btn--lg"
                            onClick={onClose}
                        >
                            Hoàn tất
                        </button>
                    </div>
                }
            >
                <Suspense fallback={<Spinner label="Đang tải kết quả…" />}>
                    <WHO5ResultStage result={result} analysis={analysis} focusRef={resultHeadingRef} />
                </Suspense>
            </Sheet>
        );
    }

    const firstMissingIndex = answers.findIndex((answer) => answer === null);

    return (
        <Sheet
            title="Nhìn lại 2 tuần"
            headerAside={
                <span className="st-well-step-count st-mono">
                    Câu {currentIndex + 1}/{WHO5_QUESTIONS.length}
                </span>
            }
            onClose={handleClose}
            preventClose={isSubmitting}
            confirmBeforeClose={answeredCount > 0 && !isSubmitting}
            confirmDiscardText="Bạn đã trả lời một phần Nhìn lại 2 tuần. Bỏ các câu trả lời và đóng?"
            footer={
                <div className="st-well-who5-footer">
                    {currentIndex > 0 ? (
                        <button
                            type="button"
                            className="st-btn st-well-who5-back"
                            onClick={() => goToQuestion(currentIndex - 1)}
                            disabled={isSubmitting}
                            aria-label="Câu trước"
                        >
                            <ChevronLeft size={20} aria-hidden="true" />
                        </button>
                    ) : null}
                    <button
                        type="button"
                        className="st-btn st-btn--primary st-btn--lg st-well-who5-next"
                        disabled={
                            isSubmitting ||
                            (isLastQuestion ? !isComplete || cooldownSeconds > 0 : currentAnswer === null)
                        }
                        onClick={() => {
                            if (isLastQuestion) {
                                void submit();
                            } else {
                                goToQuestion(currentIndex + 1);
                            }
                        }}
                    >
                        {isSubmitting ? <Loader2 size={18} className="icon-spin" aria-hidden="true" /> : null}
                        <span>
                            {isSubmitting
                                ? 'Đang lưu…'
                                : isLastQuestion
                                  ? cooldownSeconds > 0
                                      ? `Chờ ${cooldownSeconds}s`
                                      : 'Xem kết quả'
                                  : 'Tiếp theo'}
                        </span>
                        {!isLastQuestion && !isSubmitting ? <ArrowRight size={17} aria-hidden="true" /> : null}
                    </button>
                </div>
            }
        >
            <div className="st-well-step-shell">
                <div className="st-well-segments" role="group" aria-label="Tiến độ 5 câu hỏi Nhìn lại 2 tuần">
                    {WHO5_QUESTIONS.map((question, questionIndex) => {
                        const isAnswered = answers[questionIndex] !== null;
                        const canJump =
                            !isSubmitting &&
                            (questionIndex <= currentIndex || isAnswered || (questionIndex > 0 && answers[questionIndex - 1] !== null));
                        return (
                            <button
                                key={question}
                                type="button"
                                className={`st-well-segment${
                                    questionIndex === currentIndex ? ' is-current' : isAnswered ? ' is-reached' : ''
                                }`}
                                disabled={!canJump}
                                aria-current={questionIndex === currentIndex ? 'step' : undefined}
                                aria-label={`Câu ${questionIndex + 1}${isAnswered ? ', đã trả lời' : ''}`}
                                onClick={() => goToQuestion(questionIndex)}
                            >
                                <span className="st-well-segment-bar" aria-hidden="true" />
                            </button>
                        );
                    })}
                </div>

                <div className="st-well-step-main">
                    <p className="st-well-step-timeframe">Trong 2 tuần qua</p>
                    <section
                        key={currentIndex}
                        className="st-well-who5-question st-well-step-stage"
                        data-dir={stepDirection ?? undefined}
                        aria-labelledby={questionHeadingId}
                    >
                        <h3 id={questionHeadingId} ref={questionHeadingRef} tabIndex={-1} className="st-well-step-question">
                            {WHO5_QUESTIONS[currentIndex]}
                        </h3>
                        <div
                            className="st-well-option-list"
                            role="radiogroup"
                            aria-labelledby={questionHeadingId}
                        >
                            {WHO5_SCORE_OPTIONS.map((option, rowIndex) => {
                                const isSelected = currentAnswer === option.score;
                                return (
                                    <button
                                        key={option.score}
                                        type="button"
                                        role="radio"
                                        className={`st-well-option${isSelected ? ' is-selected' : ''}`}
                                        aria-checked={isSelected}
                                        tabIndex={isSelected || (currentAnswer === null && rowIndex === 0) ? 0 : -1}
                                        disabled={isSubmitting}
                                        onKeyDown={(event) => {
                                            if (event.key === 'ArrowDown' || event.key === 'ArrowRight') {
                                                event.preventDefault();
                                                setErrorMessage(null);
                                                const nextIndex = (rowIndex + 1) % WHO5_SCORE_OPTIONS.length;
                                                const nextScore = WHO5_SCORE_OPTIONS[nextIndex].score;
                                                setAnswers((current) =>
                                                    current.map((answer, index) =>
                                                        index === currentIndex ? nextScore : answer,
                                                    ),
                                                );
                                                const buttons = event.currentTarget
                                                    .closest('[role="radiogroup"]')
                                                    ?.querySelectorAll<HTMLButtonElement>('[role="radio"]');
                                                buttons?.[nextIndex]?.focus();
                                            } else if (event.key === 'ArrowUp' || event.key === 'ArrowLeft') {
                                                event.preventDefault();
                                                setErrorMessage(null);
                                                const prevIndex =
                                                    (rowIndex - 1 + WHO5_SCORE_OPTIONS.length) % WHO5_SCORE_OPTIONS.length;
                                                const prevScore = WHO5_SCORE_OPTIONS[prevIndex].score;
                                                setAnswers((current) =>
                                                    current.map((answer, index) =>
                                                        index === currentIndex ? prevScore : answer,
                                                    ),
                                                );
                                                const buttons = event.currentTarget
                                                    .closest('[role="radiogroup"]')
                                                    ?.querySelectorAll<HTMLButtonElement>('[role="radio"]');
                                                buttons?.[prevIndex]?.focus();
                                            }
                                        }}
                                        onClick={() => {
                                            setErrorMessage(null);
                                            setAnswers((current) =>
                                                current.map((answer, index) =>
                                                    index === currentIndex ? option.score : answer,
                                                ),
                                            );
                                        }}
                                    >
                                        <span className="st-well-option-score st-mono" aria-hidden="true">
                                            {option.score}
                                        </span>
                                        <span className="st-well-option-label">{option.label}</span>
                                        {isSelected ? (
                                            <Check size={17} strokeWidth={2.4} className="st-well-option-check" aria-hidden="true" />
                                        ) : null}
                                    </button>
                                );
                            })}
                        </div>
                    </section>
                </div>

                {isLastQuestion && !isComplete && firstMissingIndex >= 0 && firstMissingIndex !== currentIndex ? (
                    <p className="st-hint">
                        Còn thiếu câu {firstMissingIndex + 1}.{' '}
                        <button
                            type="button"
                            className="st-well-jump-missing"
                            onClick={() => goToQuestion(firstMissingIndex)}
                        >
                            Đi tới câu {firstMissingIndex + 1}
                        </button>
                    </p>
                ) : null}

                <p className="st-muted st-small st-well-who5-disclaimer">
                    Chỉ để tham khảo, không thay thế chẩn đoán y tế.
                </p>

                {errorMessage ? (
                    <Notice tone="orange" icon={CircleAlert} role="alert">
                        {errorMessage}
                    </Notice>
                ) : null}
            </div>
        </Sheet>
    );
}
