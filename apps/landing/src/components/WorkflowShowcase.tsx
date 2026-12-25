import { memo, useCallback, useEffect, useRef, useState } from 'react';
import {
    ShowcaseVideo,
    type ShowcaseVideoHandle,
    type ShowcaseVideoPlaybackState,
} from './ShowcaseVideo';
import type { SectionMessages, WorkflowStep } from '../i18n/types';
import './WorkflowShowcase.css';

interface WorkflowShowcaseProps {
    workflow: SectionMessages['workflow'];
    playLabel: string;
    pauseLabel: string;
    replayLabel: string;
}

interface PendingSeek {
    index: number;
    targetTime: number;
    issuedAt: number;
}

const SEEK_SETTLE_WINDOW_MS = 600;
const SEEK_MATCH_TOLERANCE_S = 0.65;

function resolveChapterIndex(currentTime: number, items: readonly WorkflowStep[]): number {
    if (items.length === 0) {
        return 0;
    }
    for (let index = items.length - 1; index >= 0; index -= 1) {
        if (currentTime >= items[index].startSeconds - 0.04) {
            return index;
        }
    }
    return 0;
}

function resolveChapterProgress(currentTime: number, step: WorkflowStep | undefined): number {
    if (!step) {
        return 0;
    }
    const span = step.endSeconds - step.startSeconds;
    if (span <= 0) {
        return 1;
    }
    const raw = (currentTime - step.startSeconds) / span;
    if (raw <= 0) {
        return 0;
    }
    if (raw >= 1) {
        return 1;
    }
    return raw;
}

export const WorkflowShowcase = memo(function WorkflowShowcase({
    workflow,
    playLabel,
    pauseLabel,
    replayLabel,
}: WorkflowShowcaseProps) {
    const videoControlRef = useRef<ShowcaseVideoHandle | null>(null);
    const progressBarRefs = useRef<Array<HTMLSpanElement | null>>([]);
    const lastBarScalesRef = useRef<Float32Array>(new Float32Array(0));
    const pendingSeekRef = useRef<PendingSeek | null>(null);
    const activeIndexRef = useRef<number>(0);

    const [activeIndex, setActiveIndex] = useState(0);
    const [playbackState, setPlaybackState] = useState<ShowcaseVideoPlaybackState>({
        playing: false,
        paused: false,
        ended: false,
        ready: false,
    });

    activeIndexRef.current = activeIndex;

    const applyBarProgress = useCallback(
        (currentActiveIndex: number, activeProgress: number, ended: boolean, idleResting: boolean) => {
            const bars = progressBarRefs.current;
            const itemCount = workflow.items.length;
            let lastScales = lastBarScalesRef.current;
            if (lastScales.length !== itemCount) {
                lastScales = new Float32Array(itemCount).fill(-1);
                lastBarScalesRef.current = lastScales;
            }
            for (let index = 0; index < itemCount; index += 1) {
                const bar = bars[index];
                if (!bar) {
                    continue;
                }
                let scale = 0;
                if (ended || index < currentActiveIndex) {
                    scale = 1;
                } else if (index === currentActiveIndex) {
                    scale = idleResting ? 1 : activeProgress;
                }
                const quantized = Math.round(scale * 1000) / 1000;
                if (quantized === lastScales[index]) {
                    continue;
                }
                lastScales[index] = quantized;
                bar.style.transform = `scaleX(${quantized})`;
            }
        },
        [workflow.items.length],
    );

    const handlePlaybackStateChange = useCallback((nextState: ShowcaseVideoPlaybackState) => {
        setPlaybackState(nextState);
    }, []);

    useEffect(() => {
        const isIdleResting = !playbackState.playing && !playbackState.paused && !playbackState.ended && !playbackState.ready;
        if (playbackState.ended) {
            pendingSeekRef.current = null;
            const lastIndex = Math.max(0, workflow.items.length - 1);
            if (activeIndexRef.current !== lastIndex) {
                activeIndexRef.current = lastIndex;
                setActiveIndex(lastIndex);
            }
            applyBarProgress(lastIndex, 1, true, false);
            return;
        }

        if (!playbackState.playing) {
            const currentTime = videoControlRef.current?.getCurrentTime() ?? 0;
            const currentIndex = activeIndexRef.current;
            const progress = isIdleResting
                ? 1
                : resolveChapterProgress(currentTime, workflow.items[currentIndex]);
            applyBarProgress(currentIndex, progress, false, isIdleResting);
            return;
        }

        let rafId = 0;
        const tick = () => {
            const currentTime = videoControlRef.current?.getCurrentTime() ?? 0;
            const pending = pendingSeekRef.current;
            let nextIndex: number;
            let nextProgress: number;

            if (pending) {
                const settled =
                    Math.abs(currentTime - pending.targetTime) <= SEEK_MATCH_TOLERANCE_S ||
                    performance.now() - pending.issuedAt >= SEEK_SETTLE_WINDOW_MS;
                if (settled) {
                    pendingSeekRef.current = null;
                    nextIndex = resolveChapterIndex(currentTime, workflow.items);
                    nextProgress = resolveChapterProgress(currentTime, workflow.items[nextIndex]);
                } else {
                    nextIndex = pending.index;
                    nextProgress = 0;
                }
            } else {
                nextIndex = resolveChapterIndex(currentTime, workflow.items);
                nextProgress = resolveChapterProgress(currentTime, workflow.items[nextIndex]);
            }

            if (nextIndex !== activeIndexRef.current) {
                activeIndexRef.current = nextIndex;
                setActiveIndex(nextIndex);
            }
            applyBarProgress(nextIndex, nextProgress, false, false);
            rafId = window.requestAnimationFrame(tick);
        };

        rafId = window.requestAnimationFrame(tick);
        return () => {
            window.cancelAnimationFrame(rafId);
        };
    }, [applyBarProgress, playbackState, workflow.items]);

    const handleSelectChapter = useCallback(
        (index: number) => {
            const targetStep = workflow.items[index];
            if (!targetStep) {
                return;
            }
            pendingSeekRef.current = {
                index,
                targetTime: targetStep.startSeconds,
                issuedAt: typeof performance !== 'undefined' ? performance.now() : 0,
            };
            activeIndexRef.current = index;
            setActiveIndex(index);
            applyBarProgress(index, 0, false, false);
            videoControlRef.current?.seekAndPlay(targetStep.startSeconds);
        },
        [applyBarProgress, workflow.items],
    );

    const isIdleResting =
        !playbackState.playing && !playbackState.paused && !playbackState.ended && !playbackState.ready;

    return (
        <div className="workflow-showcase" data-scroll-reveal>
            <div className="workflow-stage-wrap" data-scroll-parallax>
                <div className="showcase-frame showcase-frame--landscape workflow-stage-frame">
                    <ShowcaseVideo
                        src={workflow.src}
                        poster={workflow.poster}
                        alt={workflow.alt}
                        playLabel={`${playLabel}: ${workflow.heading}`}
                        pauseLabel={`${pauseLabel}: ${workflow.heading}`}
                        replayLabel={`${replayLabel}: ${workflow.heading}`}
                        controlRef={videoControlRef}
                        onPlaybackStateChange={handlePlaybackStateChange}
                        className="showcase-media showcase-media--landscape"
                    />
                </div>
            </div>

            <ol
                className={
                    isIdleResting
                        ? 'workflow-chapters workflow-chapters--idle'
                        : 'workflow-chapters'
                }
                aria-label={workflow.stepsNavLabel}
            >
                {workflow.items.map((item, index) => {
                    const isActive = index === activeIndex;
                    const isCompleted = playbackState.ended || index < activeIndex;
                    const chapterClassName = [
                        'workflow-chapter',
                        isActive ? 'workflow-chapter--active' : '',
                        isCompleted ? 'workflow-chapter--completed' : '',
                    ]
                        .filter(Boolean)
                        .join(' ');

                    return (
                        <li key={item.stepNumber} className={chapterClassName}>
                            <span className="workflow-chapter-track" aria-hidden="true">
                                <span
                                    ref={(element) => {
                                        progressBarRefs.current[index] = element;
                                    }}
                                    className="workflow-chapter-progress"
                                />
                            </span>

                            <button
                                type="button"
                                className="workflow-chapter-trigger"
                                aria-current={isActive ? 'step' : undefined}
                                onClick={() => handleSelectChapter(index)}
                            >
                                <span className="workflow-chapter-head">
                                    <span className="workflow-step-number font-tabular" aria-hidden="true">
                                        {item.stepNumber}
                                    </span>
                                    <span className="workflow-step-title">{item.title}</span>
                                </span>
                                <span className="workflow-chapter-body-wrap">
                                    <span className="workflow-chapter-body-inner">
                                        <span className="workflow-step-body">{item.body}</span>
                                    </span>
                                </span>
                            </button>
                        </li>
                    );
                })}
            </ol>
        </div>
    );
});
