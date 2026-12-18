export function normalizeSearchVI(value: string): string {
    return value
        .normalize('NFD')
        .replace(/[\u0300-\u036f]/g, '')
        .replace(/[đĐ]/g, 'd')
        .toLowerCase();
}

let cachedFieldSizingSupport: boolean | null = null;

export function supportsFieldSizingContent(): boolean {
    if (cachedFieldSizingSupport === null) {
        cachedFieldSizingSupport =
            typeof CSS !== 'undefined' &&
            typeof CSS.supports === 'function' &&
            CSS.supports('field-sizing', 'content');
    }
    return cachedFieldSizingSupport;
}

export function isImeComposing(event: { nativeEvent?: { isComposing?: boolean }; keyCode?: number }): boolean {
    return Boolean(event.nativeEvent?.isComposing || event.keyCode === 229);
}

const pendingTextareaFrames = new WeakMap<HTMLTextAreaElement, number>();

function applyTextareaHeight(textarea: HTMLTextAreaElement, maxHeightPx: number): void {
    const previousScrollTop = textarea.scrollTop;
    textarea.style.height = 'auto';
    const nextHeight = `${Math.max(40, Math.min(textarea.scrollHeight, maxHeightPx))}px`;
    if (textarea.style.height !== nextHeight) {
        textarea.style.height = nextHeight;
    }
    textarea.scrollTop = previousScrollTop;
}

export function syncTextareaHeight(textarea: HTMLTextAreaElement | null, maxHeightPx = 148): void {
    if (!textarea || supportsFieldSizingContent()) {
        return;
    }
    if (typeof window === 'undefined' || typeof window.requestAnimationFrame !== 'function') {
        applyTextareaHeight(textarea, maxHeightPx);
        return;
    }
    const existingFrame = pendingTextareaFrames.get(textarea);
    if (existingFrame !== undefined) {
        window.cancelAnimationFrame(existingFrame);
    }
    const frameId = window.requestAnimationFrame(() => {
        pendingTextareaFrames.delete(textarea);
        if (!textarea.isConnected) {
            return;
        }
        applyTextareaHeight(textarea, maxHeightPx);
    });
    pendingTextareaFrames.set(textarea, frameId);
}

export function isCoarsePointerDevice(): boolean {
    return (
        typeof window !== 'undefined' &&
        typeof window.matchMedia === 'function' &&
        window.matchMedia('(pointer: coarse)').matches
    );
}
