import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError } from '../../shared/api/client';

export function getRetryAfterSeconds(error: unknown): number {
    if (
        error instanceof ApiError &&
        error.status === 429 &&
        typeof error.retryAfterSeconds === 'number' &&
        Number.isFinite(error.retryAfterSeconds) &&
        error.retryAfterSeconds > 0
    ) {
        return Math.ceil(error.retryAfterSeconds);
    }
    return 0;
}

export function formatCooldownErrorMessage(baseMessage: string, remainingSeconds: number): string {
    if (remainingSeconds <= 0) {
        return baseMessage;
    }
    if (/Chờ \d+ giây/.test(baseMessage)) {
        return baseMessage.replace(/Chờ \d+ giây/, `Chờ ${remainingSeconds} giây`);
    }
    if (/Thử lại sau \d+ giây/.test(baseMessage)) {
        return baseMessage.replace(/Thử lại sau \d+ giây/, `Thử lại sau ${remainingSeconds} giây`);
    }
    return `${baseMessage} Thử lại sau ${remainingSeconds} giây.`;
}

export interface RetryCooldownState {
    remainingSeconds: number;
    isCoolingDown: boolean;
    startCooldownFromError: (error: unknown) => number;
    clearCooldown: () => void;
}

export function useRetryCooldown(): RetryCooldownState {
    const [remainingSeconds, setRemainingSeconds] = useState(0);
    const deadlineRef = useRef(0);
    const timerRef = useRef<number | null>(null);

    const stopTimer = useCallback(() => {
        if (timerRef.current !== null) {
            window.clearInterval(timerRef.current);
            timerRef.current = null;
        }
    }, []);

    const clearCooldown = useCallback(() => {
        stopTimer();
        deadlineRef.current = 0;
        setRemainingSeconds(0);
    }, [stopTimer]);

    const startCooldownFromError = useCallback(
        (error: unknown): number => {
            const seconds = getRetryAfterSeconds(error);
            if (seconds <= 0) {
                return 0;
            }
            stopTimer();
            deadlineRef.current = Date.now() + seconds * 1000;
            setRemainingSeconds(seconds);
            timerRef.current = window.setInterval(() => {
                const nextRemaining = Math.max(
                    0,
                    Math.ceil((deadlineRef.current - Date.now()) / 1000),
                );
                setRemainingSeconds(nextRemaining);
                if (nextRemaining <= 0) {
                    stopTimer();
                    deadlineRef.current = 0;
                }
            }, 1000);
            return seconds;
        },
        [stopTimer],
    );

    useEffect(() => {
        return () => {
            stopTimer();
        };
    }, [stopTimer]);

    return {
        remainingSeconds,
        isCoolingDown: remainingSeconds > 0,
        startCooldownFromError,
        clearCooldown,
    };
}
