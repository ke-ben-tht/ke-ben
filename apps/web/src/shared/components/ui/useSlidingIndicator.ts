import { useLayoutEffect, useRef, type RefObject } from 'react';
import { prefersReducedMotion } from '../../motion';

interface IndicatorRect {
    x: number;
    y: number;
    width: number;
    height: number;
}

function measureRelativeRect(container: HTMLElement, target: HTMLElement): IndicatorRect | null {
    let x = 0;
    let y = 0;
    let node: HTMLElement | null = target;
    let reachedContainer = false;

    while (node && node !== container) {
        x += node.offsetLeft;
        y += node.offsetTop;
        const parent = node.offsetParent as HTMLElement | null;
        if (!parent) {
            break;
        }
        if (parent === container) {
            reachedContainer = true;
            break;
        }
        x += parent.clientLeft;
        y += parent.clientTop;
        node = parent;
    }

    const offsetWidth = target.offsetWidth;
    const offsetHeight = target.offsetHeight;
    if (reachedContainer && (offsetWidth > 0 || offsetHeight > 0)) {
        return { x, y, width: offsetWidth, height: offsetHeight };
    }

    const containerRect = container.getBoundingClientRect();
    const targetRect = target.getBoundingClientRect();
    if (targetRect.width > 0 || targetRect.height > 0) {
        return {
            x: targetRect.left - containerRect.left + container.scrollLeft - container.clientLeft,
            y: targetRect.top - containerRect.top + container.scrollTop - container.clientTop,
            width: targetRect.width,
            height: targetRect.height,
        };
    }

    return null;
}

function isSameRect(left: IndicatorRect | null, right: IndicatorRect | null): boolean {
    if (left === right) {
        return true;
    }
    if (!left || !right) {
        return false;
    }
    return (
        Math.abs(left.x - right.x) < 0.25 &&
        Math.abs(left.y - right.y) < 0.25 &&
        Math.abs(left.width - right.width) < 0.25 &&
        Math.abs(left.height - right.height) < 0.25
    );
}

export function useSlidingIndicator(
    containerRef: RefObject<HTMLElement | null>,
    activeKey: string,
    layoutSignature?: unknown,
): RefObject<HTMLSpanElement | null> {
    const indicatorRef = useRef<HTMLSpanElement | null>(null);
    const previousKeyRef = useRef<string | null>(null);
    const hasVisibleRectRef = useRef(false);
    const lastRectRef = useRef<IndicatorRect | null>(null);
    const lastAnimatedRef = useRef(false);
    const activeKeyRef = useRef(activeKey);
    activeKeyRef.current = activeKey;

    const syncIndicatorRef = useRef<(allowAnimation: boolean) => void>(() => {});
    syncIndicatorRef.current = (allowAnimation: boolean) => {
        const container = containerRef.current;
        const indicatorNode = indicatorRef.current;
        if (!container || !indicatorNode) {
            return;
        }
        const currentKey = activeKeyRef.current;
        const candidates = container.querySelectorAll<HTMLElement>('[data-indicator-key]');
        let target: HTMLElement | null = null;
        for (const element of candidates) {
            if (element.dataset.indicatorKey === currentKey) {
                target = element;
                break;
            }
        }
        const measured = target ? measureRelativeRect(container, target) : null;
        if (!measured) {
            hasVisibleRectRef.current = false;
            if (lastRectRef.current !== null || lastAnimatedRef.current) {
                lastRectRef.current = null;
                lastAnimatedRef.current = false;
                indicatorNode.style.width = '';
                indicatorNode.style.height = '';
                indicatorNode.style.transform = '';
                indicatorNode.removeAttribute('data-ready');
                indicatorNode.removeAttribute('data-animated');
            }
            return;
        }
        const shouldAnimate =
            allowAnimation &&
            hasVisibleRectRef.current &&
            previousKeyRef.current !== null &&
            previousKeyRef.current !== currentKey &&
            !prefersReducedMotion();
        hasVisibleRectRef.current = true;
        previousKeyRef.current = currentKey;
        if (isSameRect(lastRectRef.current, measured)) {
            if (!allowAnimation || lastAnimatedRef.current === shouldAnimate) {
                return;
            }
        }
        lastRectRef.current = measured;
        lastAnimatedRef.current = shouldAnimate;
        indicatorNode.style.width = `${measured.width}px`;
        indicatorNode.style.height = `${measured.height}px`;
        indicatorNode.style.transform = `translate3d(${measured.x}px, ${measured.y}px, 0)`;
        indicatorNode.setAttribute('data-ready', 'true');
        if (shouldAnimate) {
            indicatorNode.setAttribute('data-animated', 'true');
        } else {
            indicatorNode.removeAttribute('data-animated');
        }
    };

    useLayoutEffect(() => {
        syncIndicatorRef.current(true);
    }, [activeKey, containerRef, layoutSignature]);

    useLayoutEffect(() => {
        const container = containerRef.current;
        if (!container) {
            return;
        }

        const handleResize = () => syncIndicatorRef.current(false);
        const resizeObserver =
            typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(handleResize);
        resizeObserver?.observe(container);
        if (resizeObserver) {
            const candidates = container.querySelectorAll<HTMLElement>('[data-indicator-key]');
            for (const element of candidates) {
                resizeObserver.observe(element);
            }
        }

        window.addEventListener('resize', handleResize, { passive: true });

        let cancelled = false;
        const fontSet = typeof document !== 'undefined' ? document.fonts : undefined;
        if (fontSet && fontSet.status !== 'loaded' && typeof fontSet.ready?.then === 'function') {
            void fontSet.ready.then(() => {
                if (!cancelled) {
                    syncIndicatorRef.current(false);
                }
            });
        }

        return () => {
            cancelled = true;
            resizeObserver?.disconnect();
            window.removeEventListener('resize', handleResize);
        };
    }, [containerRef, layoutSignature]);

    return indicatorRef;
}
