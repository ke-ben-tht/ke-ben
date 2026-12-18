import { useCallback, useEffect, useRef, useState, type RefObject } from 'react';
import { prefersReducedMotion } from './motion';

export const STICK_TO_BOTTOM_THRESHOLD_PX = 96;
const SMOOTH_SCROLL_MAX_DISTANCE_PX = 1600;
const COVERS_SCROLL_END_SELECTOR = '[data-covers-scroll-end]';

export interface StickToBottom<T extends HTMLElement> {
    containerRef: RefObject<T | null>;
    setContainer: (node: T | null) => void;
    endRef: RefObject<HTMLDivElement | null>;
    isPinned: boolean;
    isPinnedRef: RefObject<boolean>;
    scrollToBottom: (instant?: boolean) => void;
}

function readInternalOverflowStyle(element: HTMLElement): boolean {
    if (typeof window === 'undefined' || typeof window.getComputedStyle !== 'function') {
        return false;
    }
    const overflowY = window.getComputedStyle(element).overflowY;
    return overflowY === 'auto' || overflowY === 'scroll' || overflowY === 'overlay';
}

function measureVisibleBottom(covers: readonly Element[]): number {
    let bottom = window.innerHeight;
    for (let index = 0; index < covers.length; index += 1) {
        const { top, height } = covers[index].getBoundingClientRect();
        if (height > 0 && top > 0) {
            bottom = Math.min(bottom, top);
        }
    }
    return bottom;
}

function scheduleFrame(callback: () => void): () => void {
    if (typeof window.requestAnimationFrame === 'function') {
        const id = window.requestAnimationFrame(callback);
        return () => window.cancelAnimationFrame(id);
    }
    const id = window.setTimeout(callback, 16);
    return () => window.clearTimeout(id);
}

export function useStickToBottom<T extends HTMLElement = HTMLDivElement>(
    threshold = STICK_TO_BOTTOM_THRESHOLD_PX,
): StickToBottom<T> {
    const containerRef = useRef<T | null>(null);
    const endRef = useRef<HTMLDivElement | null>(null);
    const coversRef = useRef<Element[]>([]);
    const coversDirtyRef = useRef(true);
    const hasInternalOverflowStyleRef = useRef(false);
    const overflowStyleDirtyRef = useRef(true);
    const [container, setContainerState] = useState<T | null>(null);
    const [isPinned, setIsPinned] = useState(true);
    const isPinnedRef = useRef(true);
    const settledRef = useRef(false);

    const refreshInternalOverflowStyle = useCallback((element: HTMLElement): boolean => {
        const hasOverflow = readInternalOverflowStyle(element);
        hasInternalOverflowStyleRef.current = hasOverflow;
        overflowStyleDirtyRef.current = false;
        return hasOverflow;
    }, []);

    const scrollsInternally = useCallback(
        (element: HTMLElement): boolean => {
            if (element.scrollHeight - element.clientHeight > 1) {
                return true;
            }
            if (overflowStyleDirtyRef.current) {
                return refreshInternalOverflowStyle(element);
            }
            return hasInternalOverflowStyleRef.current;
        },
        [refreshInternalOverflowStyle],
    );

    const resolveCovers = useCallback((): Element[] => {
        const cached = coversRef.current;
        if (!coversDirtyRef.current) {
            let allConnected = true;
            for (let index = 0; index < cached.length; index += 1) {
                if (!cached[index].isConnected) {
                    allConnected = false;
                    break;
                }
            }
            if (allConnected) {
                return cached;
            }
        }
        const queried = Array.from(document.querySelectorAll(COVERS_SCROLL_END_SELECTOR));
        coversRef.current = queried;
        coversDirtyRef.current = false;
        return queried;
    }, []);

    const setContainer = useCallback((node: T | null) => {
        containerRef.current = node;
        coversDirtyRef.current = true;
        overflowStyleDirtyRef.current = true;
        setContainerState(node);
    }, []);

    const setPinned = useCallback((value: boolean) => {
        if (isPinnedRef.current === value) {
            return;
        }
        isPinnedRef.current = value;
        setIsPinned(value);
    }, []);

    const stick = useCallback(
        (instant: boolean): number | undefined => {
            const element = containerRef.current;
            if (!element) {
                return undefined;
            }
            const internal = scrollsInternally(element);
            if (internal) {
                const maxScrollable = element.scrollHeight - element.clientHeight;
                if (maxScrollable <= 1) {
                    if (element.childElementCount > 0) {
                        settledRef.current = true;
                    }
                    return Math.max(0, maxScrollable);
                }
                const smooth =
                    !instant &&
                    settledRef.current &&
                    !prefersReducedMotion() &&
                    Math.abs(maxScrollable - element.scrollTop) <= SMOOTH_SCROLL_MAX_DISTANCE_PX;
                const behavior: ScrollBehavior = smooth ? 'smooth' : 'auto';
                if (typeof element.scrollTo === 'function') {
                    element.scrollTo({ top: element.scrollHeight, behavior });
                } else {
                    element.scrollTop = element.scrollHeight;
                }
                if (element.childElementCount > 0) {
                    settledRef.current = true;
                }
                return smooth ? undefined : maxScrollable;
            }
            const anchor = endRef.current ?? element;
            const distance =
                anchor.getBoundingClientRect().bottom - measureVisibleBottom(resolveCovers());
            const smooth =
                !instant &&
                settledRef.current &&
                !prefersReducedMotion() &&
                Math.abs(distance) <= SMOOTH_SCROLL_MAX_DISTANCE_PX;
            const behavior: ScrollBehavior = smooth ? 'smooth' : 'auto';
            document.scrollingElement?.scrollBy?.({ top: distance, behavior });
            if (element.childElementCount > 0) {
                settledRef.current = true;
            }
            return undefined;
        },
        [resolveCovers, scrollsInternally],
    );

    const scrollToBottom = useCallback(
        (instant = false) => {
            coversDirtyRef.current = true;
            setPinned(true);
            stick(instant);
        },
        [setPinned, stick],
    );

    useEffect(() => {
        if (!container) {
            return;
        }
        settledRef.current = false;
        coversDirtyRef.current = true;
        refreshInternalOverflowStyle(container);
        resolveCovers();
        let lastContainerOffset: number | undefined;
        let lastWindowOffset: number | undefined;
        let movedUpSinceFlush = false;
        let cancelFollowFrame: (() => void) | null = null;
        let cancelContainerScrollFrame: (() => void) | null = null;
        let cancelWindowScrollFrame: (() => void) | null = null;

        const follow = () => {
            if (cancelFollowFrame) {
                return;
            }
            cancelFollowFrame = scheduleFrame(() => {
                cancelFollowFrame = null;
                if (isPinnedRef.current) {
                    movedUpSinceFlush = false;
                    const nextOffset = stick(true);
                    if (nextOffset !== undefined) {
                        lastContainerOffset = nextOffset;
                    }
                    return;
                }
                if (
                    scrollsInternally(container) &&
                    container.scrollHeight - container.clientHeight <= 1
                ) {
                    setPinned(true);
                }
            });
        };

        const handleResize = () => {
            coversDirtyRef.current = true;
            refreshInternalOverflowStyle(container);
            follow();
        };

        const flushContainerScroll = () => {
            cancelContainerScrollFrame = null;
            if (!scrollsInternally(container)) {
                return;
            }
            const offset = container.scrollTop;
            const movedUp =
                movedUpSinceFlush ||
                (lastContainerOffset !== undefined && offset < lastContainerOffset - 1);
            movedUpSinceFlush = false;
            lastContainerOffset = offset;
            const maxScrollable = container.scrollHeight - container.clientHeight;
            if (maxScrollable <= 1) {
                setPinned(true);
                return;
            }
            const distance = maxScrollable - offset;
            if (movedUp && distance > 4) {
                setPinned(false);
            } else if (distance <= threshold) {
                setPinned(true);
            }
        };

        const handleContainerScroll = (event: Event) => {
            if (event.target !== container) {
                return;
            }
            const offset = container.scrollTop;
            if (lastContainerOffset !== undefined && offset < lastContainerOffset - 1) {
                movedUpSinceFlush = true;
                const distance = container.scrollHeight - offset - container.clientHeight;
                if (distance > 4) {
                    setPinned(false);
                }
            }
            if (cancelContainerScrollFrame) {
                return;
            }
            cancelContainerScrollFrame = scheduleFrame(flushContainerScroll);
        };

        const flushWindowScroll = () => {
            cancelWindowScrollFrame = null;
            if (scrollsInternally(container)) {
                return;
            }
            const offset = window.scrollY;
            const movedUp = lastWindowOffset !== undefined && offset < lastWindowOffset - 1;
            lastWindowOffset = offset;
            const distance =
                (endRef.current ?? container).getBoundingClientRect().bottom -
                measureVisibleBottom(resolveCovers());
            const scrolledPast = distance < -window.innerHeight / 2;
            if (distance <= threshold && !scrolledPast) {
                setPinned(true);
            } else if (movedUp || scrolledPast) {
                setPinned(false);
            }
        };

        const handleWindowScroll = (event: Event) => {
            if (
                event.target !== window &&
                event.target !== event.currentTarget &&
                event.target !== document &&
                event.target !== document.documentElement &&
                event.target !== document.scrollingElement
            ) {
                return;
            }
            if (cancelWindowScrollFrame) {
                return;
            }
            cancelWindowScrollFrame = scheduleFrame(flushWindowScroll);
        };

        const resizeObserver = typeof ResizeObserver === 'function' ? new ResizeObserver(handleResize) : null;
        const observedDirectChildren = new WeakSet<Element>();
        const observeDirectChildren = () => {
            if (!resizeObserver) {
                return;
            }
            for (let index = 0; index < container.children.length; index += 1) {
                const child = container.children[index];
                if (!observedDirectChildren.has(child)) {
                    observedDirectChildren.add(child);
                    resizeObserver.observe(child);
                }
            }
        };

        if (resizeObserver) {
            resizeObserver.observe(container);
            observeDirectChildren();
            if (!scrollsInternally(container)) {
                for (const cover of coversRef.current) {
                    resizeObserver.observe(cover);
                }
            }
        }

        const mutationObserver =
            typeof MutationObserver === 'function'
                ? new MutationObserver((records) => {
                      if (resizeObserver) {
                          for (const record of records) {
                              for (let index = 0; index < record.removedNodes.length; index += 1) {
                                  const node = record.removedNodes[index];
                                  if (node instanceof Element) {
                                      resizeObserver.unobserve(node);
                                      observedDirectChildren.delete(node);
                                  }
                              }
                          }
                          observeDirectChildren();
                      }
                      follow();
                  })
                : null;
        mutationObserver?.observe(container, { childList: true });

        container.addEventListener('scroll', handleContainerScroll, { passive: true });
        window.addEventListener('scroll', handleWindowScroll, { passive: true });
        window.addEventListener('resize', handleResize, { passive: true });
        const visualViewport = typeof window !== 'undefined' ? window.visualViewport : null;
        visualViewport?.addEventListener('resize', handleResize);
        if (isPinnedRef.current) {
            const nextOffset = stick(true);
            if (nextOffset !== undefined) {
                lastContainerOffset = nextOffset;
            }
        }

        return () => {
            cancelFollowFrame?.();
            cancelContainerScrollFrame?.();
            cancelWindowScrollFrame?.();
            mutationObserver?.disconnect();
            resizeObserver?.disconnect();
            container.removeEventListener('scroll', handleContainerScroll);
            window.removeEventListener('scroll', handleWindowScroll);
            window.removeEventListener('resize', handleResize);
            visualViewport?.removeEventListener('resize', handleResize);
            coversRef.current = [];
            coversDirtyRef.current = true;
            hasInternalOverflowStyleRef.current = false;
            overflowStyleDirtyRef.current = true;
        };
    }, [container, refreshInternalOverflowStyle, resolveCovers, scrollsInternally, setPinned, stick, threshold]);

    return { containerRef, setContainer, endRef, isPinned, isPinnedRef, scrollToBottom };
}
