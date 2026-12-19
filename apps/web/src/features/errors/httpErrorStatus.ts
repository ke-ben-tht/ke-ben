export type HttpErrorStatus = 400 | 401 | 403 | 404 | 429 | 500 | 502 | 503;

const SUPPORTED_STATUS_SET = new Set<number>([400, 401, 403, 404, 429, 500, 502, 503]);

export function normalizeHttpErrorStatus(status: number): HttpErrorStatus {
    if (SUPPORTED_STATUS_SET.has(status)) {
        return status as HttpErrorStatus;
    }
    if (status >= 500) {
        return 500;
    }
    return 404;
}

export function resolveErrorStatusFromPath(pathname: string): HttpErrorStatus | null {
    const cleaned = pathname.replace(/\/+$/, '') || '/';
    if (cleaned === '/' || cleaned === '/index.html') {
        return null;
    }

    const explicitMatch = cleaned.match(/^\/(?:errors\/)?(400|401|403|404|429|500|502|503)$/);
    if (explicitMatch) {
        return Number(explicitMatch[1]) as HttpErrorStatus;
    }

    return 404;
}
