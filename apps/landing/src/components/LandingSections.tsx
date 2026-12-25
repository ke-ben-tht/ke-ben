import { memo, useCallback, useEffect, useRef, useState, type KeyboardEvent, type MouseEvent } from 'react';
import { ChunkLoadFallback } from './ChunkErrorBoundary';
import { GlobeIcon, LayersIcon, LockIcon, MessageSquareIcon } from './Icons';
import { RestingShieldIllustration } from './RestingShieldIllustration';
import { ShowcaseVideo } from './ShowcaseVideo';
import { WorkflowShowcase } from './WorkflowShowcase';
import { readPrefersReducedMotion, subscribeReducedMotion } from '../hooks/usePrefersReducedMotion';
import { subscribeScroll } from '../hooks/useSmoothScroll';
import { HERO_MESSAGES } from '../i18n/hero';
import {
    getCachedSectionMessages,
    loadSectionMessages,
    tryReloadAfterPreloadError,
} from '../i18n/loaders';
import type { FaqItem, Locale, PlatformId, SectionMessages } from '../i18n/types';
import './LandingSections.css';

function PlatformIcon({ id }: { id: PlatformId }) {
    if (id === 'ios') {
        return (
            <svg viewBox="0 0 24 24" width={19} height={19} fill="currentColor" aria-hidden="true">
                <path d="M16.52 12.66c-.03-2.55 2.08-3.78 2.18-3.84-1.19-1.74-3.04-1.97-3.7-2-1.56-.16-3.07.93-3.87.93-.8 0-2.03-.91-3.34-.88-1.72.03-3.31 1-4.19 2.54-1.8 3.12-.46 7.73 1.28 10.26.86 1.24 1.88 2.63 3.22 2.58 1.29-.05 1.78-.83 3.35-.83 1.56 0 2.01.83 3.37.8 1.4-.02 2.28-1.26 3.13-2.51.99-1.44 1.4-2.84 1.42-2.91-.03-.01-2.72-1.05-2.75-4.14zM14.01 5.23c.71-.86 1.19-2.06 1.06-3.23-1.02.04-2.26.68-2.99 1.54-.65.75-1.22 1.97-1.07 3.13 1.14.09 2.3-.58 3-1.44z" />
            </svg>
        );
    }
    if (id === 'android') {
        return (
            <svg viewBox="0 0 24 24" width={19} height={19} fill="currentColor" aria-hidden="true">
                <path d="M17.523 15.341a.75.75 0 1 1 0-1.5.75.75 0 0 1 0 1.5zm-11.046 0a.75.75 0 1 1 0-1.5.75.75 0 0 1 0 1.5zm11.405-6.02 1.894-3.28a.42.42 0 1 0-.728-.42l-1.919 3.324a11.79 11.79 0 0 0-5.129-1.156 11.79 11.79 0 0 0-5.129 1.156L4.952 5.621a.42.42 0 1 0-.728.42l1.894 3.28C2.968 11.053.888 14.234.5 18h23c-.388-3.766-2.468-6.947-5.618-8.679z" />
            </svg>
        );
    }
    return <GlobeIcon size={19} />;
}

function RoleIcon({ id }: { id: 'student' | 'counselor' | 'school' }) {
    if (id === 'student') {
        return <LockIcon size={16} />;
    }
    if (id === 'counselor') {
        return <MessageSquareIcon size={16} />;
    }
    return <LayersIcon size={16} />;
}

interface LandingSectionsProps {
    locale: Locale;
    onSectionsMounted?: () => void;
}

interface ParallaxFrameState {
    element: HTMLElement;
    baseTop: number;
    height: number;
    appliedOffset: number;
    lastTransform: string;
    hasRect: boolean;
}

export const LandingSections = memo(function LandingSections({
    locale,
    onSectionsMounted,
}: LandingSectionsProps) {
    const sectionsRef = useRef<HTMLDivElement | null>(null);
    const downloadGroupRef = useRef<HTMLDivElement | null>(null);
    const [activeTooltipId, setActiveTooltipId] = useState<PlatformId | null>(null);
    const [dismissedTooltipId, setDismissedTooltipId] = useState<PlatformId | null>(null);
    const [openFaqIds, setOpenFaqIds] = useState<ReadonlySet<FaqItem['id']>>(() => new Set());
    const [messages, setMessages] = useState<SectionMessages | null>(() => getCachedSectionMessages(locale));
    const [hasLoadError, setHasLoadError] = useState(false);
    const [retryAttempt, setRetryAttempt] = useState(0);

    useEffect(() => {
        const cached = getCachedSectionMessages(locale);
        if (cached) {
            setMessages(cached);
            setHasLoadError(false);
            return;
        }
        let cancelled = false;
        setHasLoadError(false);
        loadSectionMessages(locale).then(
            (loaded) => {
                if (!cancelled) {
                    setMessages(loaded);
                    setHasLoadError(false);
                }
            },
            () => {
                if (!cancelled) {
                    setHasLoadError(true);
                }
            },
        );
        return () => {
            cancelled = true;
        };
    }, [locale, retryAttempt]);

    const handleRetryLocaleLoad = useCallback(() => {
        if (tryReloadAfterPreloadError()) {
            return;
        }
        setHasLoadError(false);
        setRetryAttempt((previous) => previous + 1);
    }, []);

    const isContentReady = messages !== null && !hasLoadError;

    useEffect(() => {
        if (isContentReady) {
            onSectionsMounted?.();
        }
    }, [isContentReady, onSectionsMounted]);

    useEffect(() => {
        if (!activeTooltipId) {
            return;
        }
        const handleOutsidePointerDown = (event: PointerEvent) => {
            const target = event.target as Node | null;
            if (target && downloadGroupRef.current?.contains(target)) {
                return;
            }
            setActiveTooltipId(null);
        };
        const handleWindowKeyDown = (event: globalThis.KeyboardEvent) => {
            if (event.key === 'Escape') {
                setActiveTooltipId(null);
            }
        };
        document.addEventListener('pointerdown', handleOutsidePointerDown);
        window.addEventListener('keydown', handleWindowKeyDown);
        return () => {
            document.removeEventListener('pointerdown', handleOutsidePointerDown);
            window.removeEventListener('keydown', handleWindowKeyDown);
        };
    }, [activeTooltipId]);

    useEffect(() => {
        if (!isContentReady) {
            return;
        }
        const container = sectionsRef.current;
        if (!container || typeof window === 'undefined') {
            return;
        }
        let reducedMotion = readPrefersReducedMotion();

        const revealBlocks = Array.from(container.querySelectorAll<HTMLElement>('[data-scroll-reveal]'));
        const parallaxFrames = Array.from(container.querySelectorAll<HTMLElement>('[data-scroll-parallax]'));
        const frameStates = new Map<HTMLElement, ParallaxFrameState>();
        for (const frame of parallaxFrames) {
            frameStates.set(frame, {
                element: frame,
                baseTop: 0,
                height: 0,
                appliedOffset: 0,
                lastTransform: '',
                hasRect: false,
            });
        }

        const visibleFrames = new Set<ParallaxFrameState>();
        let viewportHeight = window.innerHeight || 1;
        let revealObserver: IntersectionObserver | null = null;
        let frameObserver: IntersectionObserver | null = null;
        let unsubscribeScroll: (() => void) | null = null;
        let resizeBound = false;

        const readScrollMotion = () => {
            for (const state of visibleFrames) {
                const rect = state.element.getBoundingClientRect();
                state.baseTop = rect.top - state.appliedOffset;
                state.height = rect.height;
                state.hasRect = true;
            }
        };

        const writeScrollMotion = () => {
            for (const state of visibleFrames) {
                if (!state.hasRect) {
                    continue;
                }
                const centerRatio = (state.baseTop + state.height * 0.5) / viewportHeight;
                const offset = Math.max(-1, Math.min(1, centerRatio - 0.5)) * 14;
                const roundedOffset = Math.round(offset * 10) / 10;
                if (roundedOffset !== state.appliedOffset || state.lastTransform === '') {
                    const nextTransform = `translateY(${roundedOffset.toFixed(1)}px)`;
                    state.element.style.transform = nextTransform;
                    state.lastTransform = nextTransform;
                    state.appliedOffset = roundedOffset;
                }
            }
        };

        const scrollSubscriber = {
            read: readScrollMotion,
            write: writeScrollMotion,
        };

        const handleViewportResize = () => {
            viewportHeight = window.innerHeight || 1;
            if (visibleFrames.size > 0) {
                readScrollMotion();
                writeScrollMotion();
            }
        };

        const syncScrollSubscription = () => {
            const shouldSubscribe = visibleFrames.size > 0;
            if (shouldSubscribe && !unsubscribeScroll) {
                unsubscribeScroll = subscribeScroll(scrollSubscriber);
                readScrollMotion();
                writeScrollMotion();
            } else if (!shouldSubscribe && unsubscribeScroll) {
                unsubscribeScroll();
                unsubscribeScroll = null;
            }
        };

        const disableMotion = () => {
            revealObserver?.disconnect();
            revealObserver = null;
            frameObserver?.disconnect();
            frameObserver = null;
            visibleFrames.clear();
            if (unsubscribeScroll) {
                unsubscribeScroll();
                unsubscribeScroll = null;
            }
            if (resizeBound) {
                window.removeEventListener('resize', handleViewportResize);
                resizeBound = false;
            }
            for (const state of frameStates.values()) {
                if (state.lastTransform !== '') {
                    state.element.style.transform = '';
                    state.lastTransform = '';
                }
                state.appliedOffset = 0;
                state.hasRect = false;
            }
            container.classList.remove('landing-sections--reveal-ready');
        };

        const enableMotion = () => {
            if (reducedMotion || typeof IntersectionObserver === 'undefined' || frameObserver) {
                return;
            }
            const unrevealedBlocks = revealBlocks.filter((block) => !block.classList.contains('is-revealed'));
            let remaining = unrevealedBlocks.length;

            if (remaining > 0) {
                revealObserver = new IntersectionObserver(
                    (entries) => {
                        for (const entry of entries) {
                            if (!entry.isIntersecting) {
                                continue;
                            }
                            const target = entry.target as HTMLElement;
                            target.classList.add('is-revealed');
                            revealObserver?.unobserve(target);
                            remaining -= 1;
                            if (remaining <= 0) {
                                revealObserver?.disconnect();
                                revealObserver = null;
                            }
                        }
                    },
                    { rootMargin: '0px 0px -10% 0px', threshold: 0.06 },
                );

                container.classList.add('landing-sections--reveal-ready');
                for (const block of unrevealedBlocks) {
                    revealObserver.observe(block);
                }
            }

            if (!resizeBound) {
                window.addEventListener('resize', handleViewportResize, { passive: true });
                resizeBound = true;
            }

            frameObserver = new IntersectionObserver(
                (entries) => {
                    for (const entry of entries) {
                        const state = frameStates.get(entry.target as HTMLElement);
                        if (!state) {
                            continue;
                        }
                        if (entry.isIntersecting) {
                            visibleFrames.add(state);
                        } else {
                            visibleFrames.delete(state);
                            if (state.lastTransform !== '') {
                                state.element.style.transform = '';
                                state.lastTransform = '';
                            }
                            state.appliedOffset = 0;
                            state.hasRect = false;
                        }
                    }
                    syncScrollSubscription();
                },
                { rootMargin: '80px 0px' },
            );

            for (const frame of parallaxFrames) {
                frameObserver.observe(frame);
            }
        };

        const handleMotionChange = (nextReduced: boolean) => {
            reducedMotion = nextReduced;
            if (reducedMotion) {
                disableMotion();
            } else {
                enableMotion();
            }
        };

        enableMotion();
        const unsubscribeReducedMotion = subscribeReducedMotion(handleMotionChange);

        return () => {
            unsubscribeReducedMotion();
            disableMotion();
        };
    }, [isContentReady]);

    const handleToggleFaq = useCallback((id: FaqItem['id']) => {
        setOpenFaqIds((previous) => {
            const next = new Set(previous);
            if (next.has(id)) {
                next.delete(id);
            } else {
                next.add(id);
            }
            return next;
        });
    }, []);

    const handleDisabledDownloadClick = (id: PlatformId) => (event: MouseEvent<HTMLButtonElement>) => {
        event.preventDefault();
        setDismissedTooltipId(null);
        setActiveTooltipId((previous) => (previous === id ? null : id));
    };

    const handleDisabledDownloadKeyDown = (id: PlatformId) => (event: KeyboardEvent<HTMLButtonElement>) => {
        if (event.key === 'Escape') {
            setActiveTooltipId(null);
            setDismissedTooltipId(id);
            return;
        }
        if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault();
            setDismissedTooltipId(null);
            setActiveTooltipId((previous) => (previous === id ? null : id));
        }
    };

    if (hasLoadError) {
        const recovery = HERO_MESSAGES[locale].recovery;
        return (
            <ChunkLoadFallback
                message={recovery.sectionsMessage}
                retryLabel={recovery.retryLabel}
                hotlineLabel={recovery.hotlineLabel}
                onRetry={handleRetryLocaleLoad}
            />
        );
    }

    if (!messages) {
        return <div className="landing-sections-fallback" aria-hidden="true" />;
    }

    const downloadCopy = messages.download;

    return (
        <div ref={sectionsRef} className="landing-sections">
            <section
                id="showcase"
                tabIndex={-1}
                className="landing-section showcase-section"
                aria-labelledby="showcase-heading"
            >
                <div className="section-container">
                    <h2 id="showcase-heading" className="sr-only">
                        {messages.showcase.sectionLabel}
                    </h2>

                    <div className="showcase-list">
                        {messages.showcase.items.map((item) => {
                            const isPortrait = item.orientation === 'portrait';
                            return (
                                <article
                                    key={item.id}
                                    className={
                                        isPortrait
                                            ? 'showcase-item showcase-item--portrait'
                                            : 'showcase-item showcase-item--landscape'
                                    }
                                    data-scroll-reveal
                                >
                                    {isPortrait ? (
                                        <>
                                            <div className="showcase-frame-reveal" data-scroll-parallax>
                                                <div className="showcase-frame showcase-frame--portrait">
                                                    <ShowcaseVideo
                                                        src={item.src}
                                                        poster={item.poster}
                                                        alt={item.alt}
                                                        playLabel={`${messages.showcase.playVideo}: ${item.title}`}
                                                        pauseLabel={`${messages.showcase.pauseVideo}: ${item.title}`}
                                                        replayLabel={`${messages.showcase.replayVideo}: ${item.title}`}
                                                        className="showcase-media showcase-media--portrait"
                                                    />
                                                </div>
                                            </div>
                                            <div className="showcase-caption showcase-caption--portrait">
                                                <h3 className="showcase-title">{item.title}</h3>
                                                <p className="showcase-body">{item.body}</p>
                                            </div>
                                        </>
                                    ) : (
                                        <>
                                            <div className="showcase-caption showcase-caption--landscape">
                                                <h3 className="showcase-title">{item.title}</h3>
                                                <p className="showcase-body">{item.body}</p>
                                            </div>
                                            <div className="showcase-frame-reveal" data-scroll-parallax>
                                                <div className="showcase-frame showcase-frame--landscape">
                                                    <ShowcaseVideo
                                                        src={item.src}
                                                        poster={item.poster}
                                                        alt={item.alt}
                                                        playLabel={`${messages.showcase.playVideo}: ${item.title}`}
                                                        pauseLabel={`${messages.showcase.pauseVideo}: ${item.title}`}
                                                        replayLabel={`${messages.showcase.replayVideo}: ${item.title}`}
                                                        className="showcase-media showcase-media--landscape"
                                                    />
                                                </div>
                                            </div>
                                        </>
                                    )}
                                </article>
                            );
                        })}
                    </div>
                </div>
            </section>

            <section id="roles" className="landing-section roles-section" aria-labelledby="roles-heading">
                <div className="section-container">
                    <div className="section-intro" data-scroll-reveal>
                        <h2 id="roles-heading" className="section-heading">
                            {messages.roles.heading}
                        </h2>
                        <p className="section-lead">{messages.roles.description}</p>
                    </div>

                    <div className="roles-grid" data-scroll-reveal>
                        {messages.roles.items.map((role) => (
                            <article key={role.id} className="role-card">
                                <span className="role-icon" aria-hidden="true">
                                    <RoleIcon id={role.id} />
                                </span>
                                <h3 className="role-title">{role.title}</h3>
                                <p className="role-body">{role.body}</p>
                            </article>
                        ))}
                    </div>
                </div>
            </section>

            <section id="lanes" className="landing-section lanes-section" aria-labelledby="lanes-heading">
                <div className="section-container">
                    <h2 id="lanes-heading" className="section-heading" data-scroll-reveal>
                        {messages.lanes.heading}
                    </h2>

                    <div className="lanes-table-wrap" data-scroll-reveal>
                        <table className="lanes-table" role="table">
                            <thead role="rowgroup">
                                <tr role="row">
                                    <th scope="col" role="columnheader" className="lanes-col-tier">
                                        {messages.lanes.columns.tier}
                                    </th>
                                    <th scope="col" role="columnheader" className="lanes-col-response">
                                        {messages.lanes.columns.response}
                                    </th>
                                    <th scope="col" role="columnheader" className="lanes-col-scope">
                                        {messages.lanes.columns.scope}
                                    </th>
                                </tr>
                            </thead>
                            <tbody role="rowgroup">
                                {messages.lanes.items.map((lane) => (
                                    <tr key={lane.id} role="row" className="lane-table-row">
                                        <th scope="row" role="rowheader" className="lane-cell-tier">
                                            <span className="lane-tier-inner">
                                                <span className={`lane-dot lane-dot--${lane.id}`} aria-hidden="true" />
                                                <span className="lane-name">{lane.label}</span>
                                            </span>
                                        </th>
                                        <td role="cell" className="lane-cell-response font-tabular">
                                            {lane.responseTime}
                                        </td>
                                        <td role="cell" className="lane-cell-scope">
                                            {lane.detail}
                                        </td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                </div>
            </section>

            <section id="workflow" className="landing-section workflow-section" aria-labelledby="workflow-heading">
                <div className="section-container">
                    <h2 id="workflow-heading" className="section-heading" data-scroll-reveal>
                        {messages.workflow.heading}
                    </h2>

                    <WorkflowShowcase
                        workflow={messages.workflow}
                        playLabel={messages.showcase.playVideo}
                        pauseLabel={messages.showcase.pauseVideo}
                        replayLabel={messages.showcase.replayVideo}
                    />
                </div>
            </section>

            <section id="boundaries" className="landing-section boundaries-section" aria-labelledby="boundaries-heading">
                <div className="section-container">
                    <h2 id="boundaries-heading" className="section-heading" data-scroll-reveal>
                        {messages.boundaries.heading}
                    </h2>

                    <div className="boundaries-grid" data-scroll-reveal>
                        {messages.boundaries.items.map((item) => (
                            <article key={item.id} className="boundary-card">
                                <h3 className="boundary-title">{item.title}</h3>
                                <p className="boundary-body">{item.body}</p>
                            </article>
                        ))}
                    </div>
                </div>
            </section>

            <section id="faq" className="landing-section faq-section" aria-labelledby="faq-heading">
                <div className="section-container">
                    <h2 id="faq-heading" className="section-heading" data-scroll-reveal>
                        {messages.faq.heading}
                    </h2>

                    <div className="faq-list" data-scroll-reveal>
                        {messages.faq.items.map((item) => {
                            const isOpen = openFaqIds.has(item.id);
                            const questionId = `faq-question-${item.id}`;
                            const panelId = `faq-answer-${item.id}`;
                            return (
                                <div key={item.id} className={isOpen ? 'faq-item faq-item--open' : 'faq-item'}>
                                    <h3 className="faq-item-heading">
                                        <button
                                            type="button"
                                            id={questionId}
                                            className="faq-question"
                                            aria-expanded={isOpen}
                                            aria-controls={panelId}
                                            onClick={() => handleToggleFaq(item.id)}
                                        >
                                            <span>{item.question}</span>
                                            <span className="faq-toggle-icon" aria-hidden="true" />
                                        </button>
                                    </h3>
                                    <div
                                        id={panelId}
                                        role="region"
                                        aria-labelledby={questionId}
                                        className="faq-answer-panel"
                                        aria-hidden={!isOpen}
                                        inert={!isOpen || undefined}
                                    >
                                        <div className="faq-answer-inner">
                                            <p className="faq-answer">{item.answer}</p>
                                        </div>
                                    </div>
                                </div>
                            );
                        })}
                    </div>
                </div>
            </section>

            <section id="download" className="landing-section download-section" aria-labelledby="download-heading">
                <div className="section-container">
                    <div className="download-cta" data-scroll-reveal>
                        <div className="download-shield-stage">
                            <span className="download-shield-ring download-shield-ring--outer" aria-hidden="true" />
                            <span className="download-shield-ring download-shield-ring--inner" aria-hidden="true" />
                            <RestingShieldIllustration size={80} />
                        </div>
                        <h2 id="download-heading" className="download-heading">
                            {downloadCopy.headline}
                        </h2>

                        <div ref={downloadGroupRef} className="download-group">
                            {downloadCopy.downloads.map((item) => {
                                const tooltipId = `download-tooltip-${item.id}`;
                                const isTooltipOpen = activeTooltipId === item.id;
                                const isTooltipDismissed = dismissedTooltipId === item.id;
                                const itemClassName = [
                                    'download-item',
                                    isTooltipOpen ? 'download-item--tooltip-open' : '',
                                    isTooltipDismissed ? 'download-item--tooltip-dismissed' : '',
                                ]
                                    .filter(Boolean)
                                    .join(' ');
                                return (
                                    <div
                                        key={item.id}
                                        className={itemClassName}
                                        onPointerLeave={() => {
                                            if (dismissedTooltipId === item.id) {
                                                setDismissedTooltipId(null);
                                            }
                                        }}
                                    >
                                        <button
                                            type="button"
                                            className="download-button"
                                            aria-disabled="true"
                                            aria-describedby={tooltipId}
                                            onClick={handleDisabledDownloadClick(item.id)}
                                            onKeyDown={handleDisabledDownloadKeyDown(item.id)}
                                            onBlur={() => {
                                                if (dismissedTooltipId === item.id) {
                                                    setDismissedTooltipId(null);
                                                }
                                                if (activeTooltipId === item.id) {
                                                    setActiveTooltipId(null);
                                                }
                                            }}
                                        >
                                            <span className="download-icon">
                                                <PlatformIcon id={item.id} />
                                            </span>
                                            <span className="download-copy">
                                                <span className="download-sublabel">{item.sublabel}</span>
                                                <span className="download-label">{item.label}</span>
                                            </span>
                                        </button>
                                        <span id={tooltipId} role="tooltip" className="download-tooltip">
                                            {downloadCopy.inDevelopmentTooltip}
                                        </span>
                                    </div>
                                );
                            })}
                        </div>

                        <p className="download-status">{downloadCopy.inDevelopmentStatus}</p>
                    </div>
                </div>
            </section>
        </div>
    );
});

export default LandingSections;
