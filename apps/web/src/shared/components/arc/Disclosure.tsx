import { useEffect, useState, type ReactNode } from 'react';
import { motion, useReducedMotion } from 'motion/react';
import { motionTokens } from './motionTokens';

export interface DisclosureProps {
    open: boolean;
    children: ReactNode;
    className?: string;
}

export function Disclosure({ open, children, className = '' }: DisclosureProps) {
    const reduceMotion = Boolean(useReducedMotion());
    const [overflowVisible, setOverflowVisible] = useState(reduceMotion);

    useEffect(() => {
        if (!open) {
            setOverflowVisible(reduceMotion);
        }
    }, [open, reduceMotion]);

    if (!open) {
        return null;
    }

    return (
        <motion.div
            className={className || undefined}
            initial={reduceMotion ? false : { opacity: 0, height: 0 }}
            animate={{ opacity: 1, height: 'auto' }}
            transition={reduceMotion ? { duration: 0 } : motionTokens.spring.smooth}
            onAnimationComplete={() => setOverflowVisible(true)}
            style={{ overflow: overflowVisible ? 'visible' : 'hidden' }}
        >
            {children}
        </motion.div>
    );
}
