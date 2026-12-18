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
            className={`arc-skeleton arc-skeleton--${variant}${className ? ` ${className}` : ''}`}
            role="status"
            aria-live="polite"
            aria-busy="true"
        >
            <span className="sr-only">{label}</span>

            {variant === 'list' ? (
                <div className="arc-skeleton-list" aria-hidden="true">
                    {Array.from({ length: rows }, (_, index) => (
                        <div key={index} className="arc-skeleton-row">
                            <div className="arc-skeleton-row-head">
                                <span
                                    className="arc-skeleton-bar arc-skeleton-bar--title"
                                    style={{ '--arc-skel-index': index } as CSSProperties}
                                />
                                <span
                                    className="arc-skeleton-bar arc-skeleton-bar--pill"
                                    style={{ '--arc-skel-index': index + 1 } as CSSProperties}
                                />
                            </div>
                            <span
                                className="arc-skeleton-bar arc-skeleton-bar--wide"
                                style={{ '--arc-skel-index': index + 2 } as CSSProperties}
                            />
                            <span
                                className="arc-skeleton-bar arc-skeleton-bar--short"
                                style={{ '--arc-skel-index': index + 3 } as CSSProperties}
                            />
                        </div>
                    ))}
                </div>
            ) : variant === 'detail' ? (
                <div className="arc-skeleton-detail" aria-hidden="true">
                    <div className="arc-skeleton-row-head">
                        <span className="arc-skeleton-bar arc-skeleton-bar--heading" style={{ '--arc-skel-index': 0 } as CSSProperties} />
                        <span className="arc-skeleton-bar arc-skeleton-bar--pill" style={{ '--arc-skel-index': 1 } as CSSProperties} />
                    </div>
                    <div className="arc-skeleton-meta-grid">
                        <span className="arc-skeleton-bar arc-skeleton-bar--wide" style={{ '--arc-skel-index': 2 } as CSSProperties} />
                        <span className="arc-skeleton-bar arc-skeleton-bar--wide" style={{ '--arc-skel-index': 3 } as CSSProperties} />
                        <span className="arc-skeleton-bar arc-skeleton-bar--short" style={{ '--arc-skel-index': 4 } as CSSProperties} />
                        <span className="arc-skeleton-bar arc-skeleton-bar--short" style={{ '--arc-skel-index': 5 } as CSSProperties} />
                    </div>
                    <span className="arc-skeleton-bar arc-skeleton-bar--block" style={{ '--arc-skel-index': 6 } as CSSProperties} />
                    <span className="arc-skeleton-bar arc-skeleton-bar--wide" style={{ '--arc-skel-index': 7 } as CSSProperties} />
                </div>
            ) : variant === 'chart' ? (
                <div className="arc-skeleton-chart" aria-hidden="true">
                    <div className="arc-skeleton-kpi-row">
                        <span className="arc-skeleton-bar arc-skeleton-bar--kpi" style={{ '--arc-skel-index': 0 } as CSSProperties} />
                        <span className="arc-skeleton-bar arc-skeleton-bar--kpi" style={{ '--arc-skel-index': 1 } as CSSProperties} />
                        <span className="arc-skeleton-bar arc-skeleton-bar--kpi" style={{ '--arc-skel-index': 2 } as CSSProperties} />
                    </div>
                    <span className="arc-skeleton-bar arc-skeleton-bar--canvas" style={{ '--arc-skel-index': 3 } as CSSProperties} />
                </div>
            ) : (
                <div className="arc-skeleton-lines" aria-hidden="true">
                    {Array.from({ length: rows }, (_, index) => (
                        <span
                            key={index}
                            className={`arc-skeleton-bar ${index === 0 ? 'arc-skeleton-bar--title' : index === rows - 1 ? 'arc-skeleton-bar--short' : 'arc-skeleton-bar--wide'}`}
                            style={{ '--arc-skel-index': index } as CSSProperties}
                        />
                    ))}
                </div>
            )}
        </div>
    );
}
