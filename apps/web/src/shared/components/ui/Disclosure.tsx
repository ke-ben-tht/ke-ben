import { useEffect, useRef, useState, type ReactNode, type TransitionEvent } from 'react';
import { isMotionAllowed } from '../../motion';
import './Disclosure.css';

export interface DisclosureProps {
    open: boolean;
    children: ReactNode;
    className?: string;
}

type DisclosureVisualState = 'opening' | 'open' | 'closing';

const OPEN_SETTLE_FALLBACK_MS = 280;
const CLOSE_UNMOUNT_FALLBACK_MS = 260;

export function Disclosure({ open, children, className = '' }: DisclosureProps) {
    const [mounted, setMounted] = useState(open);
    const [visualState, setVisualState] = useState<DisclosureVisualState>(open ? 'open' : 'closing');
    const [settled, setSettled] = useState(() => open && !isMotionAllowed());
    const mountedRef = useRef(mounted);
    mountedRef.current = mounted;
    const frameRef = useRef<number | null>(null);
    const secondFrameRef = useRef<number | null>(null);
    const timerRef = useRef<number | null>(null);

    const clearScheduled = () => {
        if (frameRef.current !== null) {
            window.cancelAnimationFrame(frameRef.current);
            frameRef.current = null;
        }
        if (secondFrameRef.current !== null) {
            window.cancelAnimationFrame(secondFrameRef.current);
            secondFrameRef.current = null;
        }
        if (timerRef.current !== null) {
            window.clearTimeout(timerRef.current);
            timerRef.current = null;
        }
    };

    useEffect(() => {
        clearScheduled();
        const motionAllowed = isMotionAllowed();

        if (open) {
            const wasMounted = mountedRef.current;
            mountedRef.current = true;
            setMounted(true);
            if (!motionAllowed) {
                setVisualState('open');
                setSettled(true);
                return;
            }
            setSettled(false);
            if (!wasMounted) {
                setVisualState('opening');
                frameRef.current = window.requestAnimationFrame(() => {
                    frameRef.current = null;
                    secondFrameRef.current = window.requestAnimationFrame(() => {
                        secondFrameRef.current = null;
                        setVisualState('open');
                    });
                });
            } else {
                setVisualState('open');
            }
            timerRef.current = window.setTimeout(() => {
                timerRef.current = null;
                setSettled(true);
            }, OPEN_SETTLE_FALLBACK_MS);
            return () => clearScheduled();
        }

        if (!mountedRef.current) {
            setSettled(false);
            return;
        }

        setSettled(false);
        if (!motionAllowed) {
            setVisualState('closing');
            mountedRef.current = false;
            setMounted(false);
            return;
        }

        setVisualState('closing');
        timerRef.current = window.setTimeout(() => {
            timerRef.current = null;
            mountedRef.current = false;
            setMounted(false);
        }, CLOSE_UNMOUNT_FALLBACK_MS);

        return () => clearScheduled();
    }, [open]);

    useEffect(() => {
        if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
            return;
        }
        const media = window.matchMedia('(prefers-reduced-motion: reduce)');
        if (!media) {
            return;
        }
        const handleReducedMotionChange = () => {
            if (!media.matches) {
                return;
            }
            clearScheduled();
            if (open) {
                setVisualState('open');
                setSettled(true);
            } else {
                setSettled(false);
                mountedRef.current = false;
                setMounted(false);
            }
        };
        media.addEventListener?.('change', handleReducedMotionChange);
        return () => media.removeEventListener?.('change', handleReducedMotionChange);
    }, [open]);

    useEffect(() => {
        return () => clearScheduled();
    }, []);

    if (!mounted) {
        return null;
    }

    const handleTransitionEnd = (event: TransitionEvent<HTMLDivElement>) => {
        if (event.target !== event.currentTarget || event.propertyName !== 'grid-template-rows') {
            return;
        }
        clearScheduled();
        if (open) {
            setSettled(true);
        } else {
            mountedRef.current = false;
            setMounted(false);
        }
    };

    const isClosing = !open && visualState === 'closing';

    return (
        <div
            className={`ui-disclosure${className ? ` ${className}` : ''}`}
            data-state={visualState}
            data-settled={settled ? 'true' : undefined}
            aria-hidden={isClosing ? true : undefined}
            inert={isClosing || undefined}
            onTransitionEnd={handleTransitionEnd}
        >
            <div className="ui-disclosure-inner">{children}</div>
        </div>
    );
}
