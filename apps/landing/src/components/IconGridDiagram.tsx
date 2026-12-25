import { memo, useId, useState } from 'react';
import type { IconGridCopy, IconGridStageId } from '../i18n/types';
import './IconGridDiagram.css';

const SQUIRCLE_PATH =
    'M294 0 H730 C906 0 1024 118 1024 294 V730 C1024 906 906 1024 730 1024 H294 C118 1024 0 906 0 730 V294 C0 118 118 0 294 0 Z';
const ICON_SHIELD_PATH =
    'M512 184 Q581 290 650 284 Q730 290 800 230 C800 338 794 416 776 496 C742 652 615 770 512 850 C409 770 282 652 248 496 C230 416 224 338 224 230 Q294 290 374 284 Q443 290 512 184 Z';
const ICON_EYE_ONE_PATH = 'M565 426 L606 394 L606 528';
const ICON_SMILE_PATH = 'M394 604 Q512 718 630 604';

const MAJOR_GRID_LINES = [64, 128, 192, 256, 320, 384, 448, 512, 576, 640, 704, 768, 832, 896, 960] as const;

const SHIELD_ANCHORS: ReadonlyArray<readonly [number, number]> = [
    [512, 184],
    [650, 284],
    [800, 230],
    [776, 496],
    [512, 850],
    [248, 496],
    [224, 230],
    [374, 284],
];

const SHIELD_HANDLES: ReadonlyArray<readonly [number, number, number, number]> = [
    [512, 184, 581, 290],
    [650, 284, 581, 290],
    [650, 284, 730, 290],
    [800, 230, 730, 290],
    [800, 230, 800, 338],
    [776, 496, 794, 416],
    [776, 496, 742, 652],
    [512, 850, 615, 770],
    [512, 850, 409, 770],
    [248, 496, 282, 652],
    [248, 496, 230, 416],
    [224, 230, 224, 338],
    [224, 230, 294, 290],
    [374, 284, 294, 290],
    [374, 284, 443, 290],
    [512, 184, 443, 290],
];

const HANDLE_POINTS: ReadonlyArray<readonly [number, number]> = [
    [581, 290],
    [730, 290],
    [800, 338],
    [794, 416],
    [742, 652],
    [615, 770],
    [409, 770],
    [282, 652],
    [230, 416],
    [224, 338],
    [294, 290],
    [443, 290],
];

interface IconGridDiagramProps {
    copy: IconGridCopy;
}

export const IconGridDiagram = memo(function IconGridDiagram({ copy }: IconGridDiagramProps) {
    const rawId = useId();
    const idPrefix = rawId.replace(/:/g, '');
    const [activeStage, setActiveStage] = useState<IconGridStageId>('final');
    const [showGrid, setShowGrid] = useState(true);

    const activeStageInfo = copy.stages.find((stage) => stage.id === activeStage) ?? copy.stages[0];
    const showShieldWireframe = activeStage === 'shield' || activeStage === 'cutout';
    const showCutoutGuides = activeStage === 'cutout';
    const showFinalRender = activeStage === 'final';
    const gridVisible = activeStage !== 'final' || showGrid;

    return (
        <figure className="icon-blueprint">
            <div className="icon-blueprint-controls">
                <div className="icon-stage-tabs" role="tablist" aria-label={copy.stagesNavLabel}>
                    {copy.stages.map((stage) => {
                        const isSelected = stage.id === activeStage;
                        return (
                            <button
                                key={stage.id}
                                type="button"
                                role="tab"
                                aria-selected={isSelected}
                                className={
                                    isSelected
                                        ? 'icon-stage-tab icon-stage-tab--active'
                                        : 'icon-stage-tab'
                                }
                                onClick={() => setActiveStage(stage.id)}
                            >
                                <span className="icon-stage-num font-tabular">{stage.stepNumber}</span>
                                <span>{stage.label}</span>
                            </button>
                        );
                    })}
                </div>

                {activeStage === 'final' ? (
                    <button
                        type="button"
                        className={showGrid ? 'icon-grid-toggle icon-grid-toggle--on' : 'icon-grid-toggle'}
                        aria-pressed={showGrid}
                        onClick={() => setShowGrid((previous) => !previous)}
                    >
                        <span className="icon-grid-toggle-dot" aria-hidden="true" />
                        <span>{copy.gridToggleLabel}</span>
                    </button>
                ) : null}
            </div>

            <div className="icon-canvas-stage">
                <svg
                    viewBox="-176 -176 1376 1376"
                    className="icon-canvas-svg"
                    role="img"
                    aria-label={copy.ariaLabel}
                    focusable="false"
                >
                    <defs>
                        <clipPath id={`${idPrefix}-artboard-clip`}>
                            <path d={SQUIRCLE_PATH} />
                        </clipPath>
                        <linearGradient id={`${idPrefix}-final-bg`} x1="12%" y1="6%" x2="88%" y2="96%">
                            <stop offset="0%" stopColor="#0B338C" />
                            <stop offset="52%" stopColor="#0C45B8" />
                            <stop offset="100%" stopColor="#0D6EFD" />
                        </linearGradient>
                        <linearGradient id={`${idPrefix}-final-shield`} x1="50%" y1="18%" x2="50%" y2="86%">
                            <stop offset="0%" stopColor="#FFFFFF" />
                            <stop offset="100%" stopColor="#E7F2FF" />
                        </linearGradient>
                        <mask id={`${idPrefix}-final-mask`}>
                            <rect width="1024" height="1024" fill="#FFFFFF" />
                            <rect
                                x="369"
                                y="394"
                                width="84"
                                height="134"
                                rx="42"
                                fill="none"
                                stroke="#000000"
                                strokeWidth="34"
                                strokeLinecap="round"
                                strokeLinejoin="round"
                            />
                            <path
                                d={ICON_EYE_ONE_PATH}
                                fill="none"
                                stroke="#000000"
                                strokeWidth="34"
                                strokeLinecap="round"
                                strokeLinejoin="round"
                            />
                            <path
                                d={ICON_SMILE_PATH}
                                fill="none"
                                stroke="#000000"
                                strokeWidth="36"
                                strokeLinecap="round"
                            />
                        </mask>
                    </defs>

                    <rect x="-160" y="-160" width="1344" height="1344" rx="28" className="icon-artboard-bg" />

                    <g
                        className={
                            showFinalRender
                                ? 'icon-layer icon-layer--visible'
                                : 'icon-layer icon-layer--hidden'
                        }
                        clipPath={`url(#${idPrefix}-artboard-clip)`}
                    >
                        <rect width="1024" height="1024" fill={`url(#${idPrefix}-final-bg)`} />
                        <path
                            d={ICON_SHIELD_PATH}
                            fill={`url(#${idPrefix}-final-shield)`}
                            mask={`url(#${idPrefix}-final-mask)`}
                        />
                    </g>

                    <g
                        className={
                            gridVisible
                                ? showFinalRender
                                    ? 'icon-layer icon-layer--visible icon-grid-overlay-on-final'
                                    : 'icon-layer icon-layer--visible'
                                : 'icon-layer icon-layer--hidden'
                        }
                    >
                        {MAJOR_GRID_LINES.map((position) => (
                            <g key={position}>
                                <line
                                    x1={position}
                                    y1="0"
                                    x2={position}
                                    y2="1024"
                                    className={position === 512 ? 'icon-grid-axis' : 'icon-grid-line'}
                                />
                                <line
                                    x1="0"
                                    y1={position}
                                    x2="1024"
                                    y2={position}
                                    className={position === 512 ? 'icon-grid-axis' : 'icon-grid-line'}
                                />
                            </g>
                        ))}

                        <line x1="0" y1="0" x2="1024" y2="1024" className="icon-grid-diagonal" />
                        <line x1="1024" y1="0" x2="0" y2="1024" className="icon-grid-diagonal" />

                        <circle cx="512" cy="512" r="416" className="icon-keyline-circle" />
                        <circle cx="512" cy="512" r="336" className="icon-keyline-circle" />
                        <circle
                            cx="512"
                            cy="512"
                            r="160"
                            className="icon-keyline-circle icon-keyline-circle--inner"
                        />

                        <rect x="0" y="0" width="1024" height="1024" className="icon-bounds-frame" />
                        <rect x="224" y="184" width="576" height="666" className="icon-safe-box" />
                        <path d={SQUIRCLE_PATH} className="icon-squircle-outline" />

                        <line x1="224" y1="-48" x2="800" y2="-48" className="icon-dimension-line" />
                        <line x1="224" y1="-60" x2="224" y2="-36" className="icon-dimension-line" />
                        <line x1="800" y1="-60" x2="800" y2="-36" className="icon-dimension-line" />
                        <text x="512" y="-68" textAnchor="middle" className="icon-dimension-label font-tabular">
                            576
                        </text>

                        <line x1="1072" y1="184" x2="1072" y2="850" className="icon-dimension-line" />
                        <line x1="1060" y1="184" x2="1084" y2="184" className="icon-dimension-line" />
                        <line x1="1060" y1="850" x2="1084" y2="850" className="icon-dimension-line" />
                        <text x="1096" y="526" textAnchor="start" className="icon-dimension-label font-tabular">
                            666
                        </text>

                        <text x="0" y="1096" textAnchor="start" className="icon-axis-tick font-tabular">
                            0
                        </text>
                        <text x="224" y="1096" textAnchor="middle" className="icon-axis-tick font-tabular">
                            224
                        </text>
                        <text x="512" y="1096" textAnchor="middle" className="icon-axis-tick font-tabular">
                            512
                        </text>
                        <text x="800" y="1096" textAnchor="middle" className="icon-axis-tick font-tabular">
                            800
                        </text>
                        <text x="1024" y="1096" textAnchor="end" className="icon-axis-tick font-tabular">
                            1024
                        </text>
                    </g>

                    <g
                        className={
                            showShieldWireframe
                                ? 'icon-layer icon-layer--visible'
                                : 'icon-layer icon-layer--hidden'
                        }
                    >
                        <path d={ICON_SHIELD_PATH} className="icon-wireframe-shield" />
                        {activeStage === 'shield'
                            ? SHIELD_HANDLES.map(([ax, ay, hx, hy], index) => (
                                <line
                                    key={index}
                                    x1={ax}
                                    y1={ay}
                                    x2={hx}
                                    y2={hy}
                                    className="icon-bezier-tangent"
                                />
                            ))
                            : null}
                        {activeStage === 'shield'
                            ? HANDLE_POINTS.map(([hx, hy], index) => (
                                <circle
                                    key={index}
                                    cx={hx}
                                    cy={hy}
                                    r="6"
                                    className="icon-bezier-handle"
                                />
                            ))
                            : null}
                        {activeStage === 'shield'
                            ? SHIELD_ANCHORS.map(([ax, ay], index) => (
                                <circle
                                    key={index}
                                    cx={ax}
                                    cy={ay}
                                    r="7.5"
                                    className="icon-bezier-anchor"
                                />
                            ))
                            : null}
                    </g>

                    <g
                        className={
                            showCutoutGuides
                                ? 'icon-layer icon-layer--visible'
                                : 'icon-layer icon-layer--hidden'
                        }
                    >
                        <line x1="224" y1="394" x2="800" y2="394" className="icon-cutout-guide" />
                        <line x1="224" y1="528" x2="800" y2="528" className="icon-cutout-guide" />
                        <line x1="224" y1="604" x2="800" y2="604" className="icon-cutout-guide" />
                        <line x1="369" y1="340" x2="369" y2="570" className="icon-cutout-guide" />
                        <line x1="453" y1="340" x2="453" y2="570" className="icon-cutout-guide" />
                        <line x1="606" y1="340" x2="606" y2="570" className="icon-cutout-guide" />

                        <rect
                            x="369"
                            y="394"
                            width="84"
                            height="134"
                            rx="42"
                            className="icon-cutout-primitive"
                        />
                        <path d={ICON_EYE_ONE_PATH} className="icon-cutout-primitive" />
                        <path d={ICON_SMILE_PATH} className="icon-cutout-primitive icon-cutout-primitive--smile" />

                        <text x="816" y="400" className="icon-cutout-label font-tabular">
                            y 394
                        </text>
                        <text x="816" y="534" className="icon-cutout-label font-tabular">
                            y 528
                        </text>
                        <text x="816" y="610" className="icon-cutout-label font-tabular">
                            y 604
                        </text>
                    </g>
                </svg>
            </div>

            <figcaption className="icon-canvas-caption">
                <p className="icon-caption-text">{activeStageInfo.caption}</p>
                <p className="icon-caption-specs font-tabular">{copy.specSummary}</p>
            </figcaption>
        </figure>
    );
});
