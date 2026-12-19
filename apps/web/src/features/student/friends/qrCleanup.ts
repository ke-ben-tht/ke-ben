let registeredTerminator: (() => void) | null = null;
let registeredCacheCleaner: (() => void) | null = null;

export function registerSharedQRWorkerTerminator(terminator: () => void): void {
    registeredTerminator = terminator;
}

export function terminateSharedQRWorker(): void {
    registeredTerminator?.();
}

export function registerQRCodeCacheCleaner(cleaner: () => void): void {
    registeredCacheCleaner = cleaner;
}

export function clearQRCodeCache(): void {
    registeredCacheCleaner?.();
}
