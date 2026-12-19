import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { useStickToBottom } from './useStickToBottom';

function rect(top: number, height: number): DOMRect {
    return { top, bottom: top + height, height, left: 0, right: 0, width: 0, x: 0, y: top, toJSON: () => ({}) };
}

afterEach(() => {
    cleanup();
    Reflect.deleteProperty(document, 'scrollingElement');
    document.body.innerHTML = '';
});

it('scrolls page-level transcripts so the last message sits above the elements covering the viewport bottom', () => {
    const scrollBy = vi.fn();
    Object.defineProperty(document, 'scrollingElement', { configurable: true, value: { scrollBy } });
    const container = document.createElement('div');
    const end = document.createElement('div');
    const composer = document.createElement('form');
    composer.setAttribute('data-covers-scroll-end', '');
    container.append(end);
    document.body.append(container, composer);
    const composerTop = window.innerHeight - 200;
    end.getBoundingClientRect = () => rect(899, 1);
    composer.getBoundingClientRect = () => rect(composerTop, 120);

    const { result } = renderHook(() => useStickToBottom<HTMLDivElement>());
    act(() => {
        result.current.endRef.current = end;
        result.current.setContainer(container);
    });
    scrollBy.mockClear();
    act(() => result.current.scrollToBottom(true));

    expect(scrollBy).toHaveBeenCalledWith({ top: 900 - composerTop, behavior: 'auto' });
});

it('keeps short internal-scroll containers pinned without scrolling the window', () => {
    const windowScrollBy = vi.fn();
    Object.defineProperty(document, 'scrollingElement', {
        configurable: true,
        value: { scrollBy: windowScrollBy },
    });
    const container = document.createElement('div');
    container.style.overflowY = 'auto';
    Object.defineProperty(container, 'clientHeight', { configurable: true, value: 480 });
    Object.defineProperty(container, 'scrollHeight', { configurable: true, value: 180 });
    Object.defineProperty(container, 'scrollTop', { configurable: true, writable: true, value: 0 });
    container.scrollTo = vi.fn();
    document.body.append(container);

    const { result } = renderHook(() => useStickToBottom<HTMLDivElement>());
    act(() => {
        result.current.setContainer(container);
    });
    act(() => {
        result.current.scrollToBottom(true);
    });

    expect(result.current.isPinned).toBe(true);
    expect(windowScrollBy).not.toHaveBeenCalled();
});

it('unpins immediately when the user scrolls upward in an internal-scroll container', () => {
    const container = document.createElement('div');
    container.style.overflowY = 'auto';
    Object.defineProperty(container, 'clientHeight', { configurable: true, value: 400 });
    Object.defineProperty(container, 'scrollHeight', { configurable: true, value: 1000 });
    let scrollTopValue = 600;
    Object.defineProperty(container, 'scrollTop', {
        configurable: true,
        get: () => scrollTopValue,
        set: (value: number) => {
            scrollTopValue = value;
        },
    });
    container.scrollTo = vi.fn();
    document.body.append(container);

    const { result } = renderHook(() => useStickToBottom<HTMLDivElement>());
    act(() => {
        result.current.setContainer(container);
    });
    expect(result.current.isPinned).toBe(true);

    act(() => {
        scrollTopValue = 420;
        container.dispatchEvent(new Event('scroll'));
    });

    expect(result.current.isPinned).toBe(false);
});

it('avoids querySelectorAll and getComputedStyle per window scroll after initial setup and refreshes disconnected covers', () => {
    const queuedFrames: FrameRequestCallback[] = [];
    const rafSpy = vi.spyOn(window, 'requestAnimationFrame').mockImplementation((callback) => {
        queuedFrames.push(callback);
        return queuedFrames.length;
    });
    const cancelRafSpy = vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => {});
    const querySelectorAllSpy = vi.spyOn(document, 'querySelectorAll');
    const getComputedStyleSpy = vi.spyOn(window, 'getComputedStyle');

    try {
        const scrollBy = vi.fn();
        Object.defineProperty(document, 'scrollingElement', { configurable: true, value: { scrollBy } });
        const container = document.createElement('div');
        const end = document.createElement('div');
        const composer = document.createElement('form');
        composer.setAttribute('data-covers-scroll-end', '');
        container.append(end);
        document.body.append(container, composer);
        end.getBoundingClientRect = () => rect(window.innerHeight - 120, 1);
        composer.getBoundingClientRect = () => rect(window.innerHeight - 100, 100);

        const { result } = renderHook(() => useStickToBottom<HTMLDivElement>());
        act(() => {
            result.current.endRef.current = end;
            result.current.setContainer(container);
        });

        expect(querySelectorAllSpy).toHaveBeenCalledTimes(1);
        expect(getComputedStyleSpy).toHaveBeenCalledTimes(1);
        querySelectorAllSpy.mockClear();
        getComputedStyleSpy.mockClear();
        rafSpy.mockClear();

        for (let step = 0; step < 5; step += 1) {
            act(() => {
                window.dispatchEvent(new Event('scroll'));
                while (queuedFrames.length > 0) {
                    const frame = queuedFrames.shift();
                    frame?.(16);
                }
            });
        }

        expect(rafSpy).toHaveBeenCalledTimes(5);
        expect(querySelectorAllSpy).not.toHaveBeenCalled();
        expect(getComputedStyleSpy).not.toHaveBeenCalled();

        composer.remove();
        act(() => {
            window.dispatchEvent(new Event('scroll'));
            while (queuedFrames.length > 0) {
                const frame = queuedFrames.shift();
                frame?.(32);
            }
        });

        expect(rafSpy).toHaveBeenCalledTimes(6);
        expect(querySelectorAllSpy).toHaveBeenCalledTimes(1);
        expect(getComputedStyleSpy).not.toHaveBeenCalled();
    } finally {
        rafSpy.mockRestore();
        cancelRafSpy.mockRestore();
        querySelectorAllSpy.mockRestore();
        getComputedStyleSpy.mockRestore();
    }
});

it('tracks pinned scroll offset without immediate write-then-read container.scrollTop in follow()', () => {
    const queuedFrames: FrameRequestCallback[] = [];
    const rafSpy = vi.spyOn(window, 'requestAnimationFrame').mockImplementation((callback) => {
        queuedFrames.push(callback);
        return queuedFrames.length;
    });
    const cancelRafSpy = vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => {});
    const originalResizeObserver = globalThis.ResizeObserver;
    let resizeCallback: ResizeObserverCallback | null = null;
    globalThis.ResizeObserver = class {
        constructor(callback: ResizeObserverCallback) {
            resizeCallback = callback;
        }
        observe() {}
        unobserve() {}
        disconnect() {}
    } as unknown as typeof ResizeObserver;

    try {
        const container = document.createElement('div');
        container.style.overflowY = 'auto';
        let currentScrollHeight = 1000;
        let scrollTopValue = 600;
        let scrollTopReads = 0;
        Object.defineProperty(container, 'clientHeight', { configurable: true, value: 400 });
        Object.defineProperty(container, 'scrollHeight', {
            configurable: true,
            get: () => currentScrollHeight,
        });
        Object.defineProperty(container, 'scrollTop', {
            configurable: true,
            get: () => {
                scrollTopReads += 1;
                return scrollTopValue;
            },
            set: (value: number) => {
                scrollTopValue = value;
            },
        });
        const scrollToMock = vi.fn(({ top }: ScrollToOptions) => {
            if (typeof top === 'number') {
                scrollTopValue = Math.min(top, currentScrollHeight - 400);
            }
        });
        container.scrollTo = scrollToMock as unknown as typeof container.scrollTo;
        document.body.append(container);

        const { result } = renderHook(() => useStickToBottom<HTMLDivElement>());
        act(() => {
            result.current.setContainer(container);
        });
        expect(scrollTopReads).toBe(0);

        currentScrollHeight = 1400;
        act(() => {
            resizeCallback?.([], {} as ResizeObserver);
            while (queuedFrames.length > 0) {
                const frame = queuedFrames.shift();
                frame?.(16);
            }
        });

        expect(scrollToMock).toHaveBeenLastCalledWith({ top: 1400, behavior: 'auto' });
        expect(scrollTopReads).toBe(0);

        act(() => {
            scrollTopValue = 820;
            container.dispatchEvent(new Event('scroll'));
        });
        expect(result.current.isPinned).toBe(false);
    } finally {
        globalThis.ResizeObserver = originalResizeObserver;
        rafSpy.mockRestore();
        cancelRafSpy.mockRestore();
    }
});

it('unpins on small upward window scrolls within threshold and observes late-mounted covers without child getComputedStyle', () => {
    const queuedFrames: FrameRequestCallback[] = [];
    const rafSpy = vi.spyOn(window, 'requestAnimationFrame').mockImplementation((callback) => {
        queuedFrames.push(callback);
        return queuedFrames.length;
    });
    const cancelRafSpy = vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => {});
    const getComputedStyleSpy = vi.spyOn(window, 'getComputedStyle');
    const originalResizeObserver = globalThis.ResizeObserver;
    const originalScrollY = Object.getOwnPropertyDescriptor(window, 'scrollY');
    const observedTargets = new Set<Element>();
    let resizeCallback: ResizeObserverCallback | null = null;
    globalThis.ResizeObserver = class {
        constructor(callback: ResizeObserverCallback) {
            resizeCallback = callback;
        }
        observe(target: Element) {
            observedTargets.add(target);
        }
        unobserve(target: Element) {
            observedTargets.delete(target);
        }
        disconnect() {
            observedTargets.clear();
        }
    } as unknown as typeof ResizeObserver;

    let currentScrollY = 400;
    Object.defineProperty(window, 'scrollY', {
        configurable: true,
        get: () => currentScrollY,
    });

    try {
        const scrollBy = vi.fn();
        Object.defineProperty(document, 'scrollingElement', { configurable: true, value: { scrollBy } });
        const container = document.createElement('div');
        const message = document.createElement('div');
        const end = document.createElement('div');
        container.append(message, end);
        document.body.append(container);

        let endBottom = window.innerHeight;
        end.getBoundingClientRect = () => rect(endBottom - 1, 1);

        const { result } = renderHook(() => useStickToBottom<HTMLDivElement>());
        act(() => {
            result.current.endRef.current = end;
            result.current.setContainer(container);
        });

        act(() => {
            window.dispatchEvent(new Event('scroll'));
            while (queuedFrames.length > 0) {
                queuedFrames.shift()?.(16);
            }
        });
        expect(result.current.isPinned).toBe(true);

        currentScrollY = 370;
        endBottom = window.innerHeight + 30;
        act(() => {
            window.dispatchEvent(new Event('scroll'));
            while (queuedFrames.length > 0) {
                queuedFrames.shift()?.(32);
            }
        });
        expect(result.current.isPinned).toBe(false);

        const lateCover = document.createElement('div');
        lateCover.setAttribute('data-covers-scroll-end', '');
        lateCover.getBoundingClientRect = () => rect(window.innerHeight - 120, 120);
        document.body.append(lateCover);

        act(() => {
            result.current.scrollToBottom(true);
        });
        expect(observedTargets.has(lateCover)).toBe(true);

        getComputedStyleSpy.mockClear();
        scrollBy.mockClear();
        act(() => {
            resizeCallback?.([{ target: message } as unknown as ResizeObserverEntry], {} as ResizeObserver);
            while (queuedFrames.length > 0) {
                queuedFrames.shift()?.(48);
            }
        });
        expect(getComputedStyleSpy).not.toHaveBeenCalled();
        expect(scrollBy).toHaveBeenCalledTimes(1);
    } finally {
        globalThis.ResizeObserver = originalResizeObserver;
        if (originalScrollY) {
            Object.defineProperty(window, 'scrollY', originalScrollY);
        } else {
            Reflect.deleteProperty(window, 'scrollY');
        }
        rafSpy.mockRestore();
        cancelRafSpy.mockRestore();
        getComputedStyleSpy.mockRestore();
    }
});
