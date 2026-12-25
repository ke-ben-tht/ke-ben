import { memo, useCallback, useEffect, useId, useMemo, useRef, useState } from 'react';
import { ChevronDown } from 'lucide-react';
import { StrandsOrb } from '../../../shared/components/StrandsOrb';
import { SpeakingShield } from '../../../shared/components/SpeakingShield';
import { isMotionAllowed, usePrefersReducedMotion } from '../../../shared/motion';
import type { WHO5AnalysisResult, WHO5AnalysisTone, WHO5Result } from '../../../shared/types/api';
import './WHO5AnalysisView.css';

export const WHO5_MIN_ANALYSIS_MS = 10_000;

export const WHO5_REASONING_STEPS = [
    {
        caption: 'Đang thu thập thông tin…',
        detail: 'Ghi nhận 5 câu trả lời của bạn',
        startMs: 0,
        energy: 0.44,
        speed: 0.9,
        flowSpeed: 1.05,
        waviness: 0.94,
        spread: 0.9,
    },
    {
        caption: 'Đang xử lý thông tin…',
        detail: 'Đối chiếu cảm xúc, giấc ngủ và mức năng lượng',
        startMs: 3_300,
        energy: 0.68,
        speed: 1.18,
        flowSpeed: 1.48,
        waviness: 1.12,
        spread: 1.04,
    },
    {
        caption: 'Đang phân tích…',
        detail: 'Tổng hợp nhận xét về hai tuần qua',
        startMs: 6_700,
        energy: 0.88,
        speed: 1.4,
        flowSpeed: 1.85,
        waviness: 1.24,
        spread: 1.14,
    },
] as const;

const WHO5_ITEM_LABELS = [
    'Vui vẻ & phấn chấn',
    'Bình tĩnh & thư giãn',
    'Năng động & năng lượng',
    'Sảng khoái khi thức dậy',
    'Điều thú vị hằng ngày',
] as const;

const WHO5_DOMAIN_PHRASES = [
    'tinh thần vui vẻ và thoải mái',
    'cảm giác bình tĩnh và thư giãn',
    'sự năng động và mức năng lượng',
    'cảm giác sảng khoái sau giấc ngủ',
    'sự hứng thú trong ngày',
] as const;

const WHO5_MAX_SCORE = 25;

export function buildLocalWHO5FallbackAnalysis(result: WHO5Result): WHO5AnalysisResult {
    const { assessment, suggest_counselor: suggestCounselor } = result;
    const scores = [assessment.q1, assessment.q2, assessment.q3, assessment.q4, assessment.q5];
    let minIdx = 0;
    let maxIdx = 0;
    for (let index = 1; index < scores.length; index += 1) {
        if (scores[index] < scores[minIdx]) minIdx = index;
        if (scores[index] > scores[maxIdx]) maxIdx = index;
    }

    const tone: WHO5AnalysisTone = suggestCounselor
        ? 'supportive'
        : assessment.total_score >= 18
          ? 'positive'
          : 'balanced';

    const delta = result.score_delta;
    let headline: string;
    let summary: string;
    let chatOpener: string;

    if (tone === 'positive') {
        headline = 'Trạng thái tinh thần và năng lượng duy trì ổn định';
        summary = `Tổng điểm ${assessment.total_score}/25 cho thấy bạn đang duy trì sự cân bằng tốt trong hai tuần qua, nổi bật ở ${WHO5_DOMAIN_PHRASES[maxIdx]}. Những thói quen lành mạnh hiện tại đang tạo nền tảng vững vàng cho nhịp học tập và nghỉ ngơi của bạn.`;
        chatOpener =
            'Hai tuần nay tâm trạng mình khá ổn, mình muốn chia sẻ thêm vài điều giúp mình giữ nhịp này.';
    } else if (tone === 'balanced') {
        headline = 'Nhịp tinh thần ở mức cân bằng và cần thêm hồi phục';
        summary = `Tổng điểm ${assessment.total_score}/25 phản ánh trạng thái tương đối ổn định trong hai tuần qua, song ${WHO5_DOMAIN_PHRASES[minIdx]} đang thấp hơn các khía cạnh còn lại. Dành thêm khoảng lặng để nghỉ ngơi sẽ giúp bạn duy trì sự thoải mái tốt hơn.`;
        chatOpener =
            'Hai tuần nay mình nhìn chung tạm ổn nhưng vẫn có vài lúc thấy hơi đuối, mình muốn tâm sự một chút.';
    } else if (result.deteriorated && typeof delta === 'number' && delta < 0) {
        headline = 'Mức năng lượng giảm đáng kể so với lần ghi nhận trước';
        summary = `Tổng điểm ${assessment.total_score}/25 giảm ${Math.abs(delta)} điểm so với lần trước, tập trung rõ nhất ở ${WHO5_DOMAIN_PHRASES[minIdx]}. Bạn có thể chia sẻ thêm cùng trợ lý AI hoặc trao đổi với chuyên viên tham vấn của trường khi cảm thấy sẵn sàng.`;
        chatOpener =
            'Gần đây tinh thần mình tụt xuống khá nhanh so với trước, mình muốn gỡ rối một vài áp lực đang gặp.';
    } else {
        headline = 'Mức năng lượng hai tuần qua đang ở ngưỡng cần quan tâm';
        summary = `Kết quả ${assessment.total_score}/25 cho thấy cảm giác thoải mái đang suy giảm, đáng chú ý nhất là ở ${WHO5_DOMAIN_PHRASES[minIdx]}. Khi thấy phù hợp, bạn có thể trò chuyện thêm với trợ lý AI hoặc liên hệ chuyên viên tham vấn của trường để được lắng nghe.`;
        chatOpener =
            'Hai tuần vừa rồi mình thấy khá mệt và ít năng lượng, mình muốn tâm sự một chút cho nhẹ lòng.';
    }

    return {
        assessment_id: assessment.id,
        source: 'fallback',
        tone,
        headline,
        summary,
        chat_opener: chatOpener,
        suggest_counselor: suggestCounselor,
        previous_total_score: result.previous_total_score,
        previous_created_at: result.previous_created_at,
        score_delta: result.score_delta,
    };
}

function toneTokenClass(tone: WHO5AnalysisTone): 'green' | 'blue' | 'orange' {
    if (tone === 'positive') return 'green';
    if (tone === 'balanced') return 'blue';
    return 'orange';
}

export interface WHO5AnalyzingStageProps {
    stepIndex: number;
}

export const WHO5AnalyzingStage = memo(function WHO5AnalyzingStage({ stepIndex }: WHO5AnalyzingStageProps) {
    const safeIndex = Math.max(0, Math.min(WHO5_REASONING_STEPS.length - 1, stepIndex));
    const currentStep = WHO5_REASONING_STEPS[safeIndex];

    return (
        <div className="st-who5-analyzing" role="status" aria-live="polite" aria-atomic="true">
            <div className="st-who5-orb-wrap">
                <StrandsOrb
                    size={196}
                    style={{ width: '100%', height: '100%' }}
                    energy={currentStep.energy}
                    speed={currentStep.speed}
                    flowSpeed={currentStep.flowSpeed}
                    waviness={currentStep.waviness}
                    spread={currentStep.spread}
                    pulseNonce={safeIndex}
                />
            </div>

            <div className="st-who5-reasoning-caption">
                <p key={safeIndex} className="st-who5-reasoning-text">
                    {currentStep.caption}
                </p>
                <p className="st-who5-reasoning-detail">{currentStep.detail}</p>
                <div className="st-who5-reasoning-dots" aria-hidden="true">
                    {WHO5_REASONING_STEPS.map((step, index) => (
                        <span
                            key={step.caption}
                            className={`st-who5-reasoning-dot${
                                index === safeIndex
                                    ? ' is-active'
                                    : index < safeIndex
                                      ? ' is-done'
                                      : ''
                            }`}
                        />
                    ))}
                </div>
            </div>
        </div>
    );
});

function MiniScoreRing({ score, tone }: { score: number; tone: WHO5AnalysisTone }) {
    const ratio = Math.min(1, Math.max(0, score / WHO5_MAX_SCORE));
    const size = 56;
    const strokeWidth = 4;
    const center = size / 2;
    const radius = center - strokeWidth / 2;
    const circumference = 2 * Math.PI * radius;
    const dashOffset = circumference * (1 - ratio);

    return (
        <div
            className={`st-who5-mini-ring st-tone-${toneTokenClass(tone)}`}
            role="meter"
            aria-valuemin={0}
            aria-valuemax={WHO5_MAX_SCORE}
            aria-valuenow={score}
            aria-valuetext={`${score} trên ${WHO5_MAX_SCORE} điểm, ${score * 4}%`}
            aria-label="Điểm Nhìn lại 2 tuần"
        >
            <svg viewBox={`0 0 ${size} ${size}`} width={size} height={size} aria-hidden="true">
                <circle cx={center} cy={center} r={radius} strokeWidth={strokeWidth} className="st-who5-mini-track" />
                <circle
                    cx={center}
                    cy={center}
                    r={radius}
                    strokeWidth={strokeWidth}
                    strokeDasharray={circumference}
                    strokeDashoffset={dashOffset}
                    transform={`rotate(-90 ${center} ${center})`}
                    className="st-who5-mini-arc"
                />
            </svg>
            <span className="st-who5-mini-val st-mono" aria-hidden="true">
                {score * 4}%
            </span>
        </div>
    );
}

const StreamingSummaryText = memo(function StreamingSummaryText({
    summary,
    reducedMotion,
    showAll,
    onComplete,
}: {
    summary: string;
    reducedMotion: boolean;
    showAll: boolean;
    onComplete: () => void;
}) {
    const words = useMemo(() => summary.trim().split(/\s+/).filter(Boolean), [summary]);
    const [revealedCount, setRevealedCount] = useState(0);
    const onCompleteRef = useRef(onComplete);
    onCompleteRef.current = onComplete;

    useEffect(() => {
        if (reducedMotion || showAll || !words.length) {
            onCompleteRef.current();
            return;
        }
        setRevealedCount(0);
        let current = 0;
        const step = () => {
            current += 1;
            setRevealedCount(current);
            if (current < words.length) {
                const currentWord = words[current - 1] ?? '';
                const delay = /[.!?…]$/.test(currentWord) ? 140 : /[,;:]$/.test(currentWord) ? 85 : 36;
                timer = window.setTimeout(step, delay);
            } else {
                onCompleteRef.current();
            }
        };
        let timer = window.setTimeout(step, 120);
        return () => window.clearTimeout(timer);
    }, [reducedMotion, showAll, words]);

    const isStreaming = !reducedMotion && !showAll && revealedCount < words.length;
    const visibleSummary = isStreaming ? words.slice(0, revealedCount).join(' ') : summary;

    return (
        <p className="st-who5-summary">
            <span className="sr-only">{summary}</span>
            <span aria-hidden="true">{visibleSummary}</span>
            {isStreaming ? (
                <span aria-hidden="true" className="st-who5-summary-pending">
                    {revealedCount > 0 ? ' ' : ''}{words.slice(revealedCount).join(' ')}
                </span>
            ) : null}
        </p>
    );
});

export interface WHO5ResultStageProps {
    result: WHO5Result;
    analysis: WHO5AnalysisResult;
    focusRef?: React.RefObject<HTMLDivElement | null>;
}

export const WHO5ResultStage = memo(function WHO5ResultStage({
    result,
    analysis,
    focusRef,
}: WHO5ResultStageProps) {
    const [breakdownOpen, setBreakdownOpen] = useState(false);
    const breakdownId = useId();
    const reducedMotion = usePrefersReducedMotion();
    const hasSummaryWords = analysis.summary.trim().length > 0;
    const [showAll, setShowAll] = useState(() => !isMotionAllowed());
    const [isSpeaking, setIsSpeaking] = useState(
        () => !reducedMotion && isMotionAllowed() && hasSummaryWords,
    );

    useEffect(() => {
        if (reducedMotion || showAll || !hasSummaryWords) {
            setShowAll(true);
            setIsSpeaking(false);
            return;
        }
        setIsSpeaking(true);
    }, [analysis.summary, hasSummaryWords, reducedMotion, showAll]);

    const handleStreamComplete = useCallback(() => {
        setIsSpeaking(false);
    }, []);

    const totalScore = result.assessment.total_score;
    const previousScore = analysis.previous_total_score ?? result.previous_total_score;
    const scoreDelta = analysis.score_delta ?? result.score_delta
        ?? (previousScore == null ? undefined : totalScore - previousScore);
    const itemScores = [
        result.assessment.q1,
        result.assessment.q2,
        result.assessment.q3,
        result.assessment.q4,
        result.assessment.q5,
    ];
    const toneClass = toneTokenClass(analysis.tone);

    return (
        <div
            ref={focusRef}
            className={`st-who5-result-stage st-tone-${toneClass}`}
            tabIndex={-1}
        >
            <div className="st-who5-score-row">
                <SpeakingShield tone={analysis.tone} speaking={isSpeaking} size={56} />
                <div className="st-who5-score-meta">
                    <span className="st-who5-score-line st-mono" aria-hidden="true">
                        {totalScore}/{WHO5_MAX_SCORE} điểm
                    </span>
                    {typeof scoreDelta === 'number' ? (
                        <span className={`st-who5-delta${scoreDelta > 0 ? ' is-up' : scoreDelta < 0 ? ' is-down' : ''}`}>
                            {scoreDelta === 0
                                ? 'Bằng lần trước'
                                : `${scoreDelta > 0 ? '+' : ''}${scoreDelta} điểm so với lần trước`}
                        </span>
                    ) : null}
                </div>
                <MiniScoreRing score={totalScore} tone={analysis.tone} />
            </div>

            <article className="st-who5-speech-card">
                <h3 className="st-who5-headline">{analysis.headline}</h3>
                <StreamingSummaryText
                    summary={analysis.summary}
                    reducedMotion={reducedMotion}
                    showAll={showAll}
                    onComplete={handleStreamComplete}
                />
                {isSpeaking ? (
                    <button
                        type="button"
                        className="st-btn st-btn--ghost st-btn--sm st-who5-read-all"
                        onClick={() => {
                            setShowAll(true);
                            setIsSpeaking(false);
                            focusRef?.current?.focus({ preventScroll: true });
                        }}
                    >
                        Đọc toàn bộ
                    </button>
                ) : null}
                <p className="st-who5-disclaimer">
                    Kết quả chỉ mang tính tham khảo, không thay thế chẩn đoán y tế.
                </p>
            </article>

            <button
                type="button"
                className="st-who5-breakdown-btn"
                aria-expanded={breakdownOpen}
                aria-controls={breakdownId}
                onClick={() => setBreakdownOpen((open) => !open)}
            >
                <span>Chi tiết 5 câu</span>
                <ChevronDown size={18} aria-hidden="true" />
            </button>
            <ul id={breakdownId} className="st-who5-breakdown" aria-label="Chi tiết 5 câu hỏi WHO-5" hidden={!breakdownOpen}>
                {WHO5_ITEM_LABELS.map((label, index) => {
                    const score = itemScores[index];
                    return (
                        <li key={label} className="st-who5-breakdown-row">
                            <span className="st-who5-breakdown-label">{label}</span>
                            <span className="st-who5-breakdown-score st-mono">{score}/5</span>
                            <span className="st-who5-breakdown-track" aria-hidden="true">
                                <span
                                    className="st-who5-breakdown-fill"
                                    style={{ transform: `scaleX(${Math.max(0, Math.min(1, score / 5))})` }}
                                />
                            </span>
                        </li>
                    );
                })}
            </ul>
        </div>
    );
});
