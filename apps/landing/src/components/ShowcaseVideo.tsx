import { memo, useCallback, useEffect, useRef, useState, type RefObject } from 'react';
import { PauseIcon, PlayIcon, ReplayIcon } from './Icons';
import { readPrefersReducedMotion, subscribeReducedMotion } from '../hooks/usePrefersReducedMotion';
import './ShowcaseVideo.css';

const RELEASE_DEBOUNCE_MS = 480;
const PLAY_VISIBILITY_THRESHOLD = 0.15;
const SWITCH_HYSTERESIS = 0.08;

export interface ShowcaseVideoPlaybackState {
    playing: boolean;
    paused: boolean;
    ended: boolean;
    ready: boolean;
}

export interface ShowcaseVideoHandle {
    seekAndPlay: (timeSeconds: number) => void;
    getCurrentTime: () => number;
    getDuration: () => number;
}

interface ShowcaseVideoProps {
    src: string;
    poster: string;
    alt: string;
    playLabel?: string;
    pauseLabel?: string;
    replayLabel?: string;
    className?: string;
    controlRef?: RefObject<ShowcaseVideoHandle | null>;
    onPlaybackStateChange?: (state: ShowcaseVideoPlaybackState) => void;
}

interface MediaSlot {
    visibilityRatio: number;
    isEligible: () => boolean;
    isManual: () => boolean;
    isPausedByUser: () => boolean;
    isCompleted: () => boolean;
    isPlaying: () => boolean;
    activate: () => void;
    release: () => void;
    syncPoster: () => void;
}

const activeSlots = new Set<MediaSlot>();
let currentPlayingSlot: MediaSlot | null = null;
let pendingReleaseTimerId: number | null = null;
let visibilityBound = false;

function isAbortError(error: unknown): boolean {
    if (error instanceof DOMException && error.name === 'AbortError') {
        return true;
    }
    return (
        typeof error === 'object' &&
        error !== null &&
        'name' in error &&
        (error as { name?: unknown }).name === 'AbortError'
    );
}

function clearPendingRelease(): void {
    if (pendingReleaseTimerId !== null) {
        window.clearTimeout(pendingReleaseTimerId);
        pendingReleaseTimerId = null;
    }
}

function handleSharedVisibilityChange(): void {
    const isHidden = typeof document !== 'undefined' && document.hidden;
    reconcileActiveVideo(isHidden);
    for (const slot of activeSlots) {
        slot.syncPoster();
    }
}

function registerSlot(slot: MediaSlot): void {
    activeSlots.add(slot);
    if (!visibilityBound && typeof document !== 'undefined') {
        document.addEventListener('visibilitychange', handleSharedVisibilityChange);
        visibilityBound = true;
    }
}

function unregisterSlot(slot: MediaSlot): void {
    activeSlots.delete(slot);
    if (visibilityBound && activeSlots.size === 0 && typeof document !== 'undefined') {
        document.removeEventListener('visibilitychange', handleSharedVisibilityChange);
        visibilityBound = false;
    }
}

function claimManualPlayback(slot: MediaSlot): void {
    clearPendingRelease();
    if (currentPlayingSlot && currentPlayingSlot !== slot) {
        const previous = currentPlayingSlot;
        currentPlayingSlot = null;
        previous.release();
    }
    currentPlayingSlot = slot;
    slot.activate();
}

function reconcileActiveVideo(immediateRelease = false): void {
    if (typeof document !== 'undefined' && document.hidden) {
        clearPendingRelease();
        if (currentPlayingSlot) {
            const previous = currentPlayingSlot;
            currentPlayingSlot = null;
            previous.release();
        }
        return;
    }

    const currentIsManualActive =
        currentPlayingSlot !== null &&
        activeSlots.has(currentPlayingSlot) &&
        currentPlayingSlot.isManual() &&
        currentPlayingSlot.isEligible() &&
        !currentPlayingSlot.isCompleted() &&
        currentPlayingSlot.visibilityRatio > 0;

    if (currentIsManualActive && currentPlayingSlot) {
        clearPendingRelease();
        if (!currentPlayingSlot.isPlaying()) {
            currentPlayingSlot.activate();
        }
        return;
    }

    const currentStillEligible =
        currentPlayingSlot !== null &&
        activeSlots.has(currentPlayingSlot) &&
        currentPlayingSlot.isEligible() &&
        !currentPlayingSlot.isCompleted() &&
        currentPlayingSlot.visibilityRatio >= PLAY_VISIBILITY_THRESHOLD;

    let selectedSlot: MediaSlot | null = currentStillEligible ? currentPlayingSlot : null;
    for (const slot of activeSlots) {
        if (!slot.isEligible() || slot.isCompleted() || slot.visibilityRatio < PLAY_VISIBILITY_THRESHOLD) {
            continue;
        }
        if (!selectedSlot) {
            selectedSlot = slot;
            continue;
        }
        const requiredMargin =
            selectedSlot === currentPlayingSlot && slot !== currentPlayingSlot ? SWITCH_HYSTERESIS : 0;
        if (slot.visibilityRatio > selectedSlot.visibilityRatio + requiredMargin) {
            selectedSlot = slot;
        }
    }

    if (selectedSlot) {
        clearPendingRelease();
        if (currentPlayingSlot === selectedSlot) {
            if (!selectedSlot.isPlaying()) {
                selectedSlot.activate();
            }
            return;
        }
        if (currentPlayingSlot) {
            const previous = currentPlayingSlot;
            currentPlayingSlot = null;
            previous.release();
        }
        currentPlayingSlot = selectedSlot;
        selectedSlot.activate();
        return;
    }

    if (!currentPlayingSlot) {
        return;
    }

    if (
        !immediateRelease &&
        (currentPlayingSlot.isCompleted() || currentPlayingSlot.isPausedByUser()) &&
        currentPlayingSlot.visibilityRatio >= PLAY_VISIBILITY_THRESHOLD
    ) {
        clearPendingRelease();
        return;
    }

    if (immediateRelease) {
        clearPendingRelease();
        const previous = currentPlayingSlot;
        currentPlayingSlot = null;
        previous.release();
        return;
    }

    if (pendingReleaseTimerId === null) {
        pendingReleaseTimerId = window.setTimeout(() => {
            pendingReleaseTimerId = null;
            reconcileActiveVideo(true);
        }, RELEASE_DEBOUNCE_MS);
    }
}

export const ShowcaseVideo = memo(function ShowcaseVideo({
    src,
    poster,
    alt,
    playLabel = 'Phát video minh họa',
    pauseLabel = 'Tạm dừng video minh họa',
    replayLabel = 'Xem lại video minh họa',
    className,
    controlRef,
    onPlaybackStateChange,
}: ShowcaseVideoProps) {
    const containerRef = useRef<HTMLDivElement | null>(null);
    const videoRef = useRef<HTMLVideoElement | null>(null);
    const savedTimeRef = useRef<number>(0);
    const completedRef = useRef<boolean>(false);
    const manualPlayRef = useRef<(() => void) | null>(null);
    const manualPauseRef = useRef<(() => void) | null>(null);
    const manualSeekRef = useRef<((timeSeconds: number) => void) | null>(null);
    const onPlaybackStateChangeRef = useRef(onPlaybackStateChange);
    onPlaybackStateChangeRef.current = onPlaybackStateChange;
    const [posterMounted, setPosterMounted] = useState(false);
    const [videoReady, setVideoReady] = useState(false);
    const [playbackPlaying, setPlaybackPlaying] = useState(false);
    const [playbackPaused, setPlaybackPaused] = useState(false);
    const [playbackEnded, setPlaybackEnded] = useState(false);
    const [playbackBlocked, setPlaybackBlocked] = useState(false);
    const [playbackBusy, setPlaybackBusy] = useState(false);
    const [reducedMotion, setReducedMotion] = useState(readPrefersReducedMotion);

    useEffect(() => {
        const container = containerRef.current;
        const video = videoRef.current;
        if (!container || !video || typeof window === 'undefined') {
            return;
        }

        let reducedMotionActive = readPrefersReducedMotion();
        completedRef.current = false;
        savedTimeRef.current = 0;
        setPlaybackPlaying(false);
        setPlaybackPaused(false);
        setPlaybackEnded(false);
        setPlaybackBlocked(false);
        setPlaybackBusy(false);
        setReducedMotion(reducedMotionActive);

        let hasAttachedSource = false;
        let nearViewport = false;
        let blocked = false;
        let manualOverride = false;
        let userPaused = false;
        let playbackAttemptId = 0;
        let disposed = false;

        const syncPoster = () => {
            if (disposed) {
                return;
            }
            const showPoster = nearViewport || hasAttachedSource;
            setPosterMounted((wasMounted) => (wasMounted === showPoster ? wasMounted : showPoster));
        };

        const releaseSource = () => {
            playbackAttemptId += 1;
            if (hasAttachedSource) {
                if (!completedRef.current && Number.isFinite(video.currentTime) && video.currentTime > 0.05) {
                    savedTimeRef.current = video.currentTime;
                }
                hasAttachedSource = false;
                video.pause();
                video.removeAttribute('src');
                video.load();
            }
            manualOverride = false;
            if (!disposed) {
                setVideoReady(false);
                setPlaybackPlaying(false);
                setPlaybackBusy(false);
            }
            syncPoster();
        };

        const handlePlaybackFailure = (reconcileOthers: boolean) => {
            if (disposed || !hasAttachedSource) {
                return;
            }
            blocked = true;
            if (currentPlayingSlot === slot) {
                clearPendingRelease();
                currentPlayingSlot = null;
            }
            releaseSource();
            setPlaybackBlocked(true);
            setPlaybackBusy(false);
            if (reconcileOthers) {
                reconcileActiveVideo(false);
            }
        };

        const resumePlayback = () => {
            const attemptId = ++playbackAttemptId;
            const playResult = video.play?.();
            if (playResult && typeof playResult.then === 'function') {
                playResult.then(
                    () => {
                        if (disposed || attemptId !== playbackAttemptId || !hasAttachedSource || userPaused) {
                            return;
                        }
                        blocked = false;
                        setPlaybackBlocked(false);
                        setPlaybackBusy(false);
                        setPlaybackPlaying(true);
                        if (video.readyState >= 2 && !video.seeking && !video.paused) {
                            setVideoReady(true);
                        }
                    },
                    (error: unknown) => {
                        if (disposed || attemptId !== playbackAttemptId) {
                            return;
                        }
                        if (isAbortError(error)) {
                            setPlaybackBusy(false);
                            return;
                        }
                        handlePlaybackFailure(true);
                    },
                );
            } else if (!disposed && hasAttachedSource && !userPaused) {
                setPlaybackBusy(false);
                setPlaybackPlaying(true);
            }
        };

        const pausePlayback = () => {
            if (disposed || !hasAttachedSource) {
                return;
            }
            playbackAttemptId += 1;
            userPaused = true;
            manualOverride = false;
            if (!completedRef.current && Number.isFinite(video.currentTime) && video.currentTime > 0.05) {
                savedTimeRef.current = video.currentTime;
            }
            video.pause();
            setPlaybackPlaying(false);
            setPlaybackPaused(true);
            setPlaybackBusy(false);
        };

        const handleLoadedMetadata = () => {
            const savedTimeSeconds = savedTimeRef.current;
            if (
                hasAttachedSource &&
                savedTimeSeconds > 0.05 &&
                Number.isFinite(video.duration) &&
                video.duration > 0.5 &&
                savedTimeSeconds < video.duration - 0.15
            ) {
                try {
                    video.currentTime = savedTimeSeconds;
                } catch {}
            }
        };

        const handleVideoPlaying = () => {
            if (hasAttachedSource && !disposed && !video.seeking && !blocked && !userPaused) {
                setVideoReady(true);
                setPlaybackPlaying(true);
                setPlaybackBusy(false);
            }
        };

        const handleSeeked = () => {
            if (hasAttachedSource && !disposed && !blocked && !userPaused && !video.paused && video.readyState >= 2) {
                setVideoReady(true);
            }
        };

        const handleEnded = () => {
            if (!hasAttachedSource) {
                return;
            }
            completedRef.current = true;
            savedTimeRef.current = 0;
            manualOverride = false;
            userPaused = false;
            if (!disposed) {
                setPlaybackPlaying(false);
                setPlaybackPaused(false);
                setPlaybackBusy(false);
                setPlaybackEnded(true);
            }
            reconcileActiveVideo(false);
        };

        const handleError = () => {
            handlePlaybackFailure(false);
        };

        const activateSource = () => {
            if (
                document.hidden ||
                userPaused ||
                (!manualOverride && (completedRef.current || reducedMotionActive || blocked))
            ) {
                if (!completedRef.current && !userPaused) {
                    releaseSource();
                }
                return;
            }
            if (!hasAttachedSource) {
                if (!disposed) {
                    setVideoReady(false);
                }
                video.src = src;
                video.load();
                hasAttachedSource = true;
                syncPoster();
            }
            resumePlayback();
        };

        const slot: MediaSlot = {
            visibilityRatio: 0,
            isEligible: () => (!reducedMotionActive || manualOverride) && !blocked && !userPaused,
            isManual: () => manualOverride,
            isPausedByUser: () => userPaused,
            isCompleted: () => completedRef.current,
            isPlaying: () => hasAttachedSource && !video.paused && !userPaused,
            activate: activateSource,
            release: releaseSource,
            syncPoster,
        };
        registerSlot(slot);

        manualPlayRef.current = () => {
            if (disposed || document.hidden) {
                return;
            }
            const shouldRestartFromBeginning = completedRef.current || !userPaused;
            completedRef.current = false;
            if (shouldRestartFromBeginning) {
                savedTimeRef.current = 0;
            }
            userPaused = false;
            blocked = false;
            manualOverride = true;
            setPlaybackEnded(false);
            setPlaybackPaused(false);
            setPlaybackBlocked(false);
            setPlaybackBusy(true);
            if (hasAttachedSource && shouldRestartFromBeginning) {
                try {
                    video.currentTime = 0;
                } catch {}
            }
            claimManualPlayback(slot);
        };

        manualPauseRef.current = pausePlayback;

        manualSeekRef.current = (targetSeconds: number) => {
            if (disposed || document.hidden) {
                return;
            }
            const clampedSeconds = Number.isFinite(targetSeconds) && targetSeconds > 0 ? targetSeconds : 0;
            completedRef.current = false;
            savedTimeRef.current = clampedSeconds;
            userPaused = false;
            blocked = false;
            manualOverride = true;
            setPlaybackEnded(false);
            setPlaybackPaused(false);
            setPlaybackBlocked(false);
            if (!hasAttachedSource) {
                setPlaybackBusy(true);
            } else {
                try {
                    video.currentTime = clampedSeconds;
                } catch {}
            }
            claimManualPlayback(slot);
        };

        const handleMotionChange = (nextReduced: boolean) => {
            reducedMotionActive = nextReduced;
            if (!disposed) {
                setReducedMotion(nextReduced);
            }
            if (document.hidden || nextReduced) {
                manualOverride = false;
                reconcileActiveVideo(true);
                syncPoster();
                return;
            }
            syncPoster();
            reconcileActiveVideo(false);
        };

        const posterObserver =
            typeof IntersectionObserver !== 'undefined'
                ? new IntersectionObserver(
                    (entries) => {
                        nearViewport = entries.some((entry) => entry.isIntersecting);
                        syncPoster();
                    },
                    { rootMargin: '220px 0px' },
                )
                : null;

        const playObserver =
            typeof IntersectionObserver !== 'undefined'
                ? new IntersectionObserver(
                    (entries) => {
                        const latest = entries[entries.length - 1];
                        slot.visibilityRatio = latest && latest.isIntersecting ? latest.intersectionRatio : 0;
                        reconcileActiveVideo(false);
                    },
                    { rootMargin: '0px', threshold: [0, 0.15, 0.45, 0.75] },
                )
                : null;

        video.addEventListener('loadedmetadata', handleLoadedMetadata);
        video.addEventListener('playing', handleVideoPlaying);
        video.addEventListener('seeked', handleSeeked);
        video.addEventListener('ended', handleEnded);
        video.addEventListener('error', handleError);

        if (posterObserver && playObserver) {
            posterObserver.observe(container);
            playObserver.observe(video);
        } else {
            nearViewport = true;
            syncPoster();
            slot.visibilityRatio = reducedMotionActive ? 0 : 1;
            reconcileActiveVideo(false);
        }

        const unsubscribeReducedMotion = subscribeReducedMotion(handleMotionChange);

        return () => {
            disposed = true;
            manualPlayRef.current = null;
            manualPauseRef.current = null;
            manualSeekRef.current = null;
            video.removeEventListener('loadedmetadata', handleLoadedMetadata);
            video.removeEventListener('playing', handleVideoPlaying);
            video.removeEventListener('seeked', handleSeeked);
            video.removeEventListener('ended', handleEnded);
            video.removeEventListener('error', handleError);
            posterObserver?.disconnect();
            playObserver?.disconnect();
            unsubscribeReducedMotion();
            unregisterSlot(slot);
            if (currentPlayingSlot === slot) {
                clearPendingRelease();
                currentPlayingSlot = null;
            }
            releaseSource();
            reconcileActiveVideo(false);
        };
    }, [poster, src]);

    useEffect(() => {
        if (!controlRef) {
            return;
        }
        controlRef.current = {
            seekAndPlay: (timeSeconds: number) => {
                manualSeekRef.current?.(timeSeconds);
            },
            getCurrentTime: () => {
                const video = videoRef.current;
                return video && Number.isFinite(video.currentTime) ? video.currentTime : savedTimeRef.current;
            },
            getDuration: () => {
                const video = videoRef.current;
                return video && Number.isFinite(video.duration) && video.duration > 0 ? video.duration : 0;
            },
        };
        return () => {
            controlRef.current = null;
        };
    }, [controlRef]);

    useEffect(() => {
        onPlaybackStateChangeRef.current?.({
            playing: playbackPlaying,
            paused: playbackPaused,
            ended: playbackEnded,
            ready: videoReady,
        });
    }, [playbackPlaying, playbackPaused, playbackEnded, videoReady]);

    const handleControlClick = useCallback(() => {
        if (playbackPlaying) {
            manualPauseRef.current?.();
            return;
        }
        manualPlayRef.current?.();
    }, [playbackPlaying]);

    const showControl =
        playbackPlaying ||
        playbackPaused ||
        playbackEnded ||
        playbackBlocked ||
        playbackBusy ||
        (reducedMotion && !videoReady);
    const isPauseAction = playbackPlaying;
    const isReplayAction = !isPauseAction && playbackEnded && !playbackBlocked && !playbackPaused;
    const controlLabel = isPauseAction ? pauseLabel : isReplayAction ? replayLabel : playLabel;
    const needsFallbackContainerLabel = !posterMounted && !videoReady;

    return (
        <div
            ref={containerRef}
            className={className ? `showcase-video-container ${className}` : 'showcase-video-container'}
            role={needsFallbackContainerLabel ? 'img' : undefined}
            aria-label={needsFallbackContainerLabel ? alt : undefined}
        >
            {posterMounted ? (
                <img
                    src={poster}
                    alt={videoReady ? '' : alt}
                    aria-hidden={videoReady ? true : undefined}
                    loading="lazy"
                    decoding="async"
                    className="showcase-video-poster"
                />
            ) : null}
            <video
                ref={videoRef}
                className={videoReady ? 'showcase-video-player showcase-video-player--ready' : 'showcase-video-player'}
                data-media-src={src}
                muted
                playsInline
                disablePictureInPicture
                preload="none"
                aria-label={videoReady ? alt : undefined}
                aria-hidden={videoReady ? undefined : true}
            />
            {showControl ? (
                <button
                    type="button"
                    className="showcase-video-control"
                    aria-label={controlLabel}
                    aria-busy={playbackBusy || undefined}
                    disabled={playbackBusy}
                    onClick={handleControlClick}
                >
                    {isPauseAction ? (
                        <PauseIcon size={14} />
                    ) : isReplayAction ? (
                        <ReplayIcon size={14} />
                    ) : (
                        <PlayIcon size={14} />
                    )}
                </button>
            ) : null}
        </div>
    );
});
