import { memo, useEffect, useRef, useState } from 'react';

const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';
const RELEASE_DEBOUNCE_MS = 480;
const PLAY_VISIBILITY_THRESHOLD = 0.15;
const SWITCH_HYSTERESIS = 0.08;

interface LoopMediaProps {
    src: string;
    poster: string;
    alt: string;
    className?: string;
}

interface MediaSlot {
    ratio: number;
    eligible: () => boolean;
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

    const currentStillEligible =
        currentPlayingSlot !== null &&
        activeSlots.has(currentPlayingSlot) &&
        currentPlayingSlot.eligible() &&
        !currentPlayingSlot.isCompleted() &&
        currentPlayingSlot.ratio >= PLAY_VISIBILITY_THRESHOLD;

    let winner: MediaSlot | null = currentStillEligible ? currentPlayingSlot : null;
    for (const slot of activeSlots) {
        if (!slot.eligible() || slot.isCompleted() || slot.ratio < PLAY_VISIBILITY_THRESHOLD) {
            continue;
        }
        if (!winner) {
            winner = slot;
            continue;
        }
        const requiredMargin = winner === currentPlayingSlot && slot !== currentPlayingSlot ? SWITCH_HYSTERESIS : 0;
        if (slot.ratio > winner.ratio + requiredMargin) {
            winner = slot;
        }
    }

    if (winner) {
        clearPendingRelease();
        if (currentPlayingSlot === winner) {
            if (!winner.isPlaying()) {
                winner.activate();
            }
            return;
        }
        if (currentPlayingSlot) {
            const previous = currentPlayingSlot;
            currentPlayingSlot = null;
            previous.release();
        }
        currentPlayingSlot = winner;
        winner.activate();
        return;
    }

    if (!currentPlayingSlot) {
        return;
    }

    if (
        !immediateRelease &&
        currentPlayingSlot.isCompleted() &&
        currentPlayingSlot.ratio >= PLAY_VISIBILITY_THRESHOLD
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

export const LoopMedia = memo(function LoopMedia({ src, poster, alt, className }: LoopMediaProps) {
    const stageRef = useRef<HTMLDivElement | null>(null);
    const videoRef = useRef<HTMLVideoElement | null>(null);
    const savedTimeRef = useRef<number>(0);
    const completedRef = useRef<boolean>(false);
    const [posterMounted, setPosterMounted] = useState(false);
    const [videoReady, setVideoReady] = useState(false);

    useEffect(() => {
        const stage = stageRef.current;
        const video = videoRef.current;
        if (!stage || !video || typeof window === 'undefined') {
            return;
        }
        const mediaQuery =
            typeof window.matchMedia === 'function' ? window.matchMedia(REDUCED_MOTION_QUERY) : null;

        let attachedSrc = false;
        let nearViewport = false;
        let disposed = false;

        const syncPoster = () => {
            if (disposed) {
                return;
            }
            const showPoster = (nearViewport || attachedSrc) && !document.hidden;
            setPosterMounted((prev) => (prev === showPoster ? prev : showPoster));
        };

        const releaseSource = () => {
            if (attachedSrc) {
                if (Number.isFinite(video.currentTime) && video.currentTime > 0.05) {
                    savedTimeRef.current = video.currentTime;
                }
                video.pause();
                video.removeAttribute('src');
                video.load();
                attachedSrc = false;
            }
            if (!disposed) {
                setVideoReady(false);
            }
            syncPoster();
        };

        const resumePlayback = () => {
            const playResult = video.play?.();
            if (playResult && typeof playResult.catch === 'function') {
                playResult.catch(() => {});
            }
        };

        const handleLoadedMetadata = () => {
            const saved = savedTimeRef.current;
            if (
                attachedSrc &&
                saved > 0.05 &&
                Number.isFinite(video.duration) &&
                video.duration > 0.5 &&
                saved < video.duration - 0.15
            ) {
                try {
                    video.currentTime = saved;
                } catch {}
            }
        };

        const handleVideoReady = () => {
            if (attachedSrc && !disposed && !video.seeking) {
                setVideoReady(true);
            }
        };

        const handleSeeked = () => {
            if (attachedSrc && !disposed && video.readyState >= 2) {
                setVideoReady(true);
            }
        };

        const handleEnded = () => {
            if (!attachedSrc) {
                return;
            }
            completedRef.current = true;
            savedTimeRef.current = 0;
            reconcileActiveVideo(false);
        };

        const activateSource = () => {
            if (completedRef.current || document.hidden || mediaQuery?.matches) {
                if (!completedRef.current) {
                    releaseSource();
                }
                return;
            }
            if (!attachedSrc) {
                if (!disposed) {
                    setVideoReady(false);
                }
                video.src = src;
                video.load();
                attachedSrc = true;
                syncPoster();
            } else if (video.readyState >= 2 && !video.seeking && !disposed) {
                setVideoReady(true);
            }
            resumePlayback();
        };

        const slot: MediaSlot = {
            ratio: 0,
            eligible: () => !mediaQuery?.matches,
            isCompleted: () => completedRef.current,
            isPlaying: () => attachedSrc && !video.paused,
            activate: activateSource,
            release: releaseSource,
            syncPoster,
        };
        registerSlot(slot);

        const handleMotionChange = () => {
            if (document.hidden || mediaQuery?.matches) {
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
                        slot.ratio = latest && latest.isIntersecting ? latest.intersectionRatio : 0;
                        reconcileActiveVideo(false);
                    },
                    { rootMargin: '0px', threshold: [0, 0.15, 0.45, 0.75] },
                )
                : null;

        video.addEventListener('loadedmetadata', handleLoadedMetadata);
        video.addEventListener('loadeddata', handleVideoReady);
        video.addEventListener('playing', handleVideoReady);
        video.addEventListener('seeked', handleSeeked);
        video.addEventListener('ended', handleEnded);

        if (posterObserver && playObserver) {
            posterObserver.observe(stage);
            playObserver.observe(video);
        } else {
            nearViewport = true;
            syncPoster();
            slot.ratio = mediaQuery?.matches ? 0 : 1;
            reconcileActiveVideo(false);
        }

        mediaQuery?.addEventListener?.('change', handleMotionChange);

        return () => {
            disposed = true;
            video.removeEventListener('loadedmetadata', handleLoadedMetadata);
            video.removeEventListener('loadeddata', handleVideoReady);
            video.removeEventListener('playing', handleVideoReady);
            video.removeEventListener('seeked', handleSeeked);
            video.removeEventListener('ended', handleEnded);
            posterObserver?.disconnect();
            playObserver?.disconnect();
            mediaQuery?.removeEventListener?.('change', handleMotionChange);
            unregisterSlot(slot);
            if (currentPlayingSlot === slot) {
                clearPendingRelease();
                currentPlayingSlot = null;
            }
            releaseSource();
            reconcileActiveVideo(false);
        };
    }, [poster, src]);

    return (
        <div
            ref={stageRef}
            className={className ? `loop-media-stage ${className}` : 'loop-media-stage'}
        >
            {posterMounted ? (
                <img
                    src={poster}
                    alt=""
                    aria-hidden="true"
                    loading="lazy"
                    decoding="async"
                    className="loop-media-poster"
                />
            ) : null}
            <video
                ref={videoRef}
                className={videoReady ? 'loop-media-video loop-media-video--ready' : 'loop-media-video'}
                data-media-src={src}
                muted
                playsInline
                disablePictureInPicture
                preload="none"
                aria-label={alt}
            />
        </div>
    );
});
