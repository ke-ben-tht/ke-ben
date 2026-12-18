const DEFAULT_POLL_JITTER_RATIO = 0.15;

export function applyPollJitter(
    baseDelayMs: number,
    jitterRatio: number = DEFAULT_POLL_JITTER_RATIO,
): number {
    if (baseDelayMs <= 0 || jitterRatio <= 0 || import.meta.env.MODE === 'test') {
        return Math.max(0, Math.round(baseDelayMs));
    }
    const offset = (Math.random() * 2 - 1) * jitterRatio;
    return Math.max(0, Math.round(baseDelayMs * (1 + offset)));
}
