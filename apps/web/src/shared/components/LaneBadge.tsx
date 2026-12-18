import { BookmarkCheck, Clock3, Flame, ShieldAlert } from 'lucide-react';
import {
    CASE_LANE_LABELS,
    CASE_LANE_SLA_HINTS,
    type CaseLane,
} from '../types/api';

interface LaneBadgeProps {
    lane: CaseLane;
    compact?: boolean;
    showSLAHint?: boolean;
    slaHintOverride?: string;
}

const LANE_ICONS: Record<CaseLane, typeof ShieldAlert> = {
    red: ShieldAlert,
    orange: Flame,
    yellow: Clock3,
    green: BookmarkCheck,
};

export function LaneBadge({
    lane,
    compact = false,
    showSLAHint = false,
    slaHintOverride,
}: LaneBadgeProps) {
    const Icon = LANE_ICONS[lane] ?? BookmarkCheck;
    const label = CASE_LANE_LABELS[lane] ?? lane;
    const slaHint = slaHintOverride ?? CASE_LANE_SLA_HINTS[lane];

    return (
        <span
            className={`lane-badge lane-badge--${lane}${compact ? ' lane-badge--compact' : ''}`}
            data-lane={lane}
        >
            <Icon
                size={compact ? 13 : 14}
                strokeWidth={2.2}
                className="lane-badge-icon"
                aria-hidden="true"
            />
            <span>{label}</span>
            {showSLAHint && slaHint ? (
                <>
                    <span className="sr-only">, </span>
                    <span className="lane-badge-sla">{slaHint}</span>
                </>
            ) : null}
        </span>
    );
}
