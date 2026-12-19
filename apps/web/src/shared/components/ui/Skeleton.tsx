import type { CSSProperties } from 'react';
import './Skeleton.css';

export type SkeletonVariant = 'list' | 'detail' | 'chart' | 'lines';

export interface SkeletonProps {
    label: string;
    variant?: SkeletonVariant;
    rows?: number;
    className?: string;
}

export function Skeleton({ label, variant = 'list', rows = 3, className = '' }: SkeletonProps) {
    return (
        <div
            className={`skeleton skeleton--${variant}${className ? ` ${className}` : ''}`}
            role="status"
            aria-live="polite"
            aria-busy="true"
        >
            <span className="sr-only">{label}</span>

            {variant === 'list' ? (
                <div className="skeleton-list" aria-hidden="true">
                    {Array.from({ length: rows }, (_, index) => (
                        <div key={index} className="skeleton-row">
                            <div className="skeleton-row-head">
                                <span
                                    className="skeleton-bar skeleton-bar--title"
                                    style={{ '--skeleton-index': index } as CSSProperties}
                                />
                                <span
                                    className="skeleton-bar skeleton-bar--pill"
                                    style={{ '--skeleton-index': index + 1 } as CSSProperties}
                                />
                            </div>
                            <span
                                className="skeleton-bar skeleton-bar--wide"
                                style={{ '--skeleton-index': index + 2 } as CSSProperties}
                            />
                            <span
                                className="skeleton-bar skeleton-bar--short"
                                style={{ '--skeleton-index': index + 3 } as CSSProperties}
                            />
                        </div>
                    ))}
                </div>
            ) : variant === 'detail' ? (
                <div className="skeleton-detail" aria-hidden="true">
                    <div className="skeleton-row-head">
                        <span className="skeleton-bar skeleton-bar--heading" style={{ '--skeleton-index': 0 } as CSSProperties} />
                        <span className="skeleton-bar skeleton-bar--pill" style={{ '--skeleton-index': 1 } as CSSProperties} />
                    </div>
                    <div className="skeleton-meta-grid">
                        <span className="skeleton-bar skeleton-bar--wide" style={{ '--skeleton-index': 2 } as CSSProperties} />
                        <span className="skeleton-bar skeleton-bar--wide" style={{ '--skeleton-index': 3 } as CSSProperties} />
                        <span className="skeleton-bar skeleton-bar--short" style={{ '--skeleton-index': 4 } as CSSProperties} />
                        <span className="skeleton-bar skeleton-bar--short" style={{ '--skeleton-index': 5 } as CSSProperties} />
                    </div>
                    <span className="skeleton-bar skeleton-bar--block" style={{ '--skeleton-index': 6 } as CSSProperties} />
                    <span className="skeleton-bar skeleton-bar--wide" style={{ '--skeleton-index': 7 } as CSSProperties} />
                </div>
            ) : variant === 'chart' ? (
                <div className="skeleton-chart" aria-hidden="true">
                    <div className="skeleton-kpi-row">
                        <span className="skeleton-bar skeleton-bar--kpi" style={{ '--skeleton-index': 0 } as CSSProperties} />
                        <span className="skeleton-bar skeleton-bar--kpi" style={{ '--skeleton-index': 1 } as CSSProperties} />
                        <span className="skeleton-bar skeleton-bar--kpi" style={{ '--skeleton-index': 2 } as CSSProperties} />
                    </div>
                    <span className="skeleton-bar skeleton-bar--canvas" style={{ '--skeleton-index': 3 } as CSSProperties} />
                </div>
            ) : (
                <div className="skeleton-lines" aria-hidden="true">
                    {Array.from({ length: rows }, (_, index) => (
                        <span
                            key={index}
                            className={`skeleton-bar ${index === 0 ? 'skeleton-bar--title' : index === rows - 1 ? 'skeleton-bar--short' : 'skeleton-bar--wide'}`}
                            style={{ '--skeleton-index': index } as CSSProperties}
                        />
                    ))}
                </div>
            )}
        </div>
    );
}
