import { useSyncExternalStore } from 'react';

let relativeTimeTick = 0;
let relativeTimeIntervalId: number | null = null;
const relativeTimeListeners = new Set<() => void>();

function notifyRelativeTimeListeners(): void {
    relativeTimeTick += 1;
    for (const listener of relativeTimeListeners) {
        listener();
    }
}

function handleRelativeTimeVisibility(): void {
    if (document.visibilityState === 'visible') {
        notifyRelativeTimeListeners();
    }
}

function subscribeRelativeTime(listener: () => void): () => void {
    if (
        relativeTimeListeners.size === 0 &&
        typeof window !== 'undefined' &&
        typeof document !== 'undefined'
    ) {
        document.addEventListener('visibilitychange', handleRelativeTimeVisibility);
        relativeTimeIntervalId = window.setInterval(() => {
            if (document.visibilityState === 'visible') {
                notifyRelativeTimeListeners();
            }
        }, 60_000);
    }
    relativeTimeListeners.add(listener);
    return () => {
        relativeTimeListeners.delete(listener);
        if (relativeTimeListeners.size === 0) {
            if (relativeTimeIntervalId !== null) {
                window.clearInterval(relativeTimeIntervalId);
                relativeTimeIntervalId = null;
            }
            if (typeof document !== 'undefined') {
                document.removeEventListener('visibilitychange', handleRelativeTimeVisibility);
            }
        }
    };
}

function getRelativeTimeSnapshot(): number {
    return relativeTimeTick;
}

export function useRelativeTimeTick(): number {
    return useSyncExternalStore(
        subscribeRelativeTime,
        getRelativeTimeSnapshot,
        getRelativeTimeSnapshot,
    );
}
