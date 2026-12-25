import { memo, useSyncExternalStore } from 'react';
import {
    formatSLARemainingFromMs,
    type CaseStatus,
    type SLAState,
} from '../../../shared/types/api';

export class SlaClockStore {
    private nowMs: number;
    private readonly listeners = new Set<() => void>();

    constructor(initialNowMs = Date.now()) {
        this.nowMs = initialNowMs;
    }

    getNow = (): number => this.nowMs;

    setNow = (nextNowMs: number): void => {
        if (nextNowMs === this.nowMs) {
            return;
        }
        this.nowMs = nextNowMs;
        for (const listener of this.listeners) {
            listener();
        }
    };

    subscribe = (listener: () => void): (() => void) => {
        this.listeners.add(listener);
        return () => {
            this.listeners.delete(listener);
        };
    };
}

export interface CaseSlaBadgeProps {
    slaClock: SlaClockStore;
    slaDueMs: number;
    slaDueAt?: string;
    status: CaseStatus;
    variant: 'inline' | 'pill';
}

const NOOP_SUBSCRIBE = () => () => {};

export const CaseSlaBadge = memo(function CaseSlaBadge({
    slaClock,
    slaDueMs,
    slaDueAt,
    status,
    variant,
}: CaseSlaBadgeProps) {
    const isStatic =
        status === 'closed' || !slaDueAt || slaDueAt.trim() === '' || Number.isNaN(slaDueMs);
    const snapshot = useSyncExternalStore(
        isStatic ? NOOP_SUBSCRIBE : slaClock.subscribe,
        () => {
            const info = formatSLARemainingFromMs(slaDueMs, slaDueAt, status, slaClock.getNow());
            return `${info.state}|${info.label}`;
        },
    );

    const separatorIndex = snapshot.indexOf('|');
    const state = snapshot.slice(0, separatorIndex) as SLAState;
    const label = snapshot.slice(separatorIndex + 1);
    const className =
        variant === 'pill'
            ? `sla-pill sla-pill--${state}`
            : `sla-inline sla-inline--${state} font-tabular`;

    return <span className={className}>{label}</span>;
});
