import { useEffect } from 'react';

interface ScreenWakeLockSentinelLike {
    released?: boolean;
    release(): Promise<void>;
    addEventListener?: (type: 'release', listener: () => void) => void;
    removeEventListener?: (type: 'release', listener: () => void) => void;
}

interface WakeLockNavigatorLike {
    wakeLock?: {
        request(type: 'screen'): Promise<ScreenWakeLockSentinelLike>;
    };
}

export function useScreenWakeLock(active: boolean): void {
    useEffect(() => {
        if (!active) {
            return;
        }
        const wakeLockApi = (navigator as unknown as WakeLockNavigatorLike).wakeLock;
        if (!wakeLockApi || typeof wakeLockApi.request !== 'function') {
            return;
        }
        let disposed = false;
        let requestSequence = 0;
        let activeSentinel: ScreenWakeLockSentinelLike | null = null;
        let activeReleaseCleanup: (() => void) | null = null;

        const detachActiveSentinel = () => {
            activeReleaseCleanup?.();
            activeReleaseCleanup = null;
            const sentinel = activeSentinel;
            activeSentinel = null;
            return sentinel;
        };

        const releaseLock = () => {
            requestSequence += 1;
            const sentinel = detachActiveSentinel();
            if (sentinel && !sentinel.released) {
                void sentinel.release().catch(() => {});
            }
        };

        const acquireLock = () => {
            if (disposed || document.hidden || (activeSentinel && !activeSentinel.released)) {
                return;
            }
            requestSequence += 1;
            const currentRequestSequence = requestSequence;
            void wakeLockApi
                .request('screen')
                .then((sentinel) => {
                    if (disposed || document.hidden || currentRequestSequence !== requestSequence) {
                        if (!sentinel.released) {
                            void sentinel.release().catch(() => {});
                        }
                        return;
                    }
                    if (sentinel.released) {
                        return;
                    }
                    const previousSentinel = detachActiveSentinel();
                    if (
                        previousSentinel &&
                        previousSentinel !== sentinel &&
                        !previousSentinel.released
                    ) {
                        void previousSentinel.release().catch(() => {});
                    }
                    activeSentinel = sentinel;
                    if (typeof sentinel.addEventListener === 'function') {
                        const handleSentinelRelease = () => {
                            if (activeSentinel === sentinel) {
                                activeSentinel = null;
                                activeReleaseCleanup = null;
                            }
                        };
                        sentinel.addEventListener('release', handleSentinelRelease);
                        activeReleaseCleanup = () => {
                            sentinel.removeEventListener?.('release', handleSentinelRelease);
                        };
                    }
                })
                .catch(() => {});
        };

        const handleVisibilityChange = () => {
            if (document.hidden) {
                releaseLock();
            } else {
                acquireLock();
            }
        };

        document.addEventListener('visibilitychange', handleVisibilityChange);
        acquireLock();

        return () => {
            disposed = true;
            document.removeEventListener('visibilitychange', handleVisibilityChange);
            releaseLock();
        };
    }, [active]);
}
