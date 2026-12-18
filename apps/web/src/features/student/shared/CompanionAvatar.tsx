import { memo } from 'react';
import { KeBenBrandIcon } from '../../../shared/components/KeBenBrandIcon';
import './CompanionAvatar.css';

export const CompanionAvatar = memo(function CompanionAvatar({
    size,
    showsOnlineDot = false,
    className,
}: {
    size: number;
    showsOnlineDot?: boolean;
    className?: string;
}) {
    const markSize = size * 0.78;
    const strokePx = Math.max(0.9, markSize * 0.025);
    const strokeWidth = Number(((strokePx / markSize) * 1024).toFixed(2));
    const dotSize = Math.max(9, size * 0.28);
    const dotBorder = Math.max(1.5, dotSize * 0.2);
    const dotOuterSize = dotSize + dotBorder;
    const dotOffset = -dotBorder / 2;

    return (
        <span
            className={className ? `st-ai-avatar ${className}` : 'st-ai-avatar'}
            style={{ width: size, height: size }}
            aria-hidden="true"
        >
            <KeBenBrandIcon
                className="st-ai-avatar-mark"
                viewBox="0 0 1024 1024"
                size={markSize}
                strokeWidth={strokeWidth}
            />
            {showsOnlineDot ? (
                <span
                    className="st-ai-avatar-dot"
                    style={{
                        width: dotOuterSize,
                        height: dotOuterSize,
                        borderWidth: dotBorder,
                        right: dotOffset,
                        bottom: dotOffset,
                    }}
                />
            ) : null}
        </span>
    );
});
