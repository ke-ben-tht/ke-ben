export interface QueueSummary {
    total: number;
    openRedCount: number;
    unassignedCount: number;
    urgentSLACount: number;
    topCaseId: string | null;
}

const NARROW_WORKBENCH_MEDIA_QUERY = '(max-width: 1120px)';
let cachedMatchMediaFn: typeof window.matchMedia | undefined;
let cachedNarrowViewportQuery: MediaQueryList | null = null;

export function isNarrowWorkbenchViewport(): boolean {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        cachedMatchMediaFn = undefined;
        cachedNarrowViewportQuery = null;
        return false;
    }
    if (cachedMatchMediaFn !== window.matchMedia) {
        cachedMatchMediaFn = window.matchMedia;
        cachedNarrowViewportQuery = window.matchMedia(NARROW_WORKBENCH_MEDIA_QUERY);
    }
    return Boolean(cachedNarrowViewportQuery?.matches);
}
