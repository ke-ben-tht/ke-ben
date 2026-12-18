import { memo, useEffect, useRef, type KeyboardEvent, type MouseEvent } from 'react';
import { FooterWordmark } from './FooterWordmark';
import { ArrowUpIcon, GlobeIcon } from './Icons';
import { LoopMedia } from './LoopMedia';
import { ShieldPose } from './ShieldPose';
import { subscribeScroll } from '../hooks/useSmoothScroll';
import { DOWNLOAD_SECTION_COPY, type PlatformId } from '../i18n/downloads';
import { FOOTNOTES_COPY } from '../i18n/footnotes';
import type { LandingMessages, Locale } from '../i18n/messages';
import './LandingSections.css';

const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';

const CONTACT_INFO = {
    facebookUrl: 'https://www.facebook.com/keben.dl/',
    email: 'keben.dl.2026@gmail.com',
    phone: '0866044623',
} as const;

function PlatformMark({ id }: { id: PlatformId }) {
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

function blockDisabledClick(event: MouseEvent<HTMLButtonElement>) {
    event.preventDefault();
}

function blockDisabledKey(event: KeyboardEvent<HTMLButtonElement>) {
    if (event.key === 'Enter' || event.key === ' ') {
        event.preventDefault();
    }
}

interface LandingSectionsProps {
    locale: Locale;
    messages: LandingMessages;
    onBackToTop: () => void;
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
    messages,
    onBackToTop,
}: LandingSectionsProps) {
    const sectionsRef = useRef<HTMLDivElement | null>(null);
    const downloadCopy = DOWNLOAD_SECTION_COPY[locale];
    const footnotes = FOOTNOTES_COPY[locale];

    useEffect(() => {
        const container = sectionsRef.current;
        if (!container || typeof window === 'undefined') {
            return;
        }
        const mediaQuery =
            typeof window.matchMedia === 'function' ? window.matchMedia(REDUCED_MOTION_QUERY) : null;

        if (mediaQuery?.matches || typeof IntersectionObserver === 'undefined') {
            return;
        }

        const revealBlocks = Array.from(container.querySelectorAll<HTMLElement>('[data-scroll-reveal]'));
        let remaining = revealBlocks.length;

        const revealObserver = new IntersectionObserver(
            (entries) => {
                for (const entry of entries) {
                    if (!entry.isIntersecting) {
                        continue;
                    }
                    const target = entry.target as HTMLElement;
                    target.classList.add('is-revealed');
                    revealObserver.unobserve(target);
                    remaining -= 1;
                    if (remaining <= 0) {
                        revealObserver.disconnect();
                    }
                }
            },
            { rootMargin: '0px 0px -10% 0px', threshold: 0.06 },
        );

        container.classList.add('landing-flow--reveal-ready');
        for (const block of revealBlocks) {
            revealObserver.observe(block);
        }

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
        const wordmark = container.querySelector<HTMLElement>('[data-footer-wordmark]');
        let wordmarkVisible = false;
        let wordmarkBaseTop = 0;
        let wordmarkBaseHeight = 0;
        let wordmarkAppliedYPercent = 0;
        let wordmarkAppliedScale = 1;
        let wordmarkLastTransform = '';
        let wordmarkLastOpacity = '';
        let wordmarkHasRect = false;
        let viewportHeight = window.innerHeight || 1;
        let unsubscribeScroll: (() => void) | null = null;

        const clearWordmarkStyle = () => {
            if (!wordmark) {
                return;
            }
            if (wordmarkLastTransform !== '') {
                wordmark.style.transform = '';
                wordmarkLastTransform = '';
            }
            if (wordmarkLastOpacity !== '') {
                wordmark.style.opacity = '';
                wordmarkLastOpacity = '';
            }
            wordmarkAppliedYPercent = 0;
            wordmarkAppliedScale = 1;
        };

        const readScrollMotion = () => {
            for (const state of visibleFrames) {
                const rect = state.element.getBoundingClientRect();
                state.baseTop = rect.top - state.appliedOffset;
                state.height = rect.height;
                state.hasRect = true;
            }

            if (wordmark && wordmarkVisible) {
                const rect = wordmark.getBoundingClientRect();
                const baseHeight = wordmarkAppliedScale > 0 ? rect.height / wordmarkAppliedScale : rect.height;
                const centerY = rect.top + rect.height * 0.5;
                const baseCenterY = centerY - (wordmarkAppliedYPercent / 100) * baseHeight;
                wordmarkBaseTop = baseCenterY - baseHeight * 0.5;
                wordmarkBaseHeight = baseHeight;
                wordmarkHasRect = true;
            }
        };

        const writeScrollMotion = () => {
            const vh = viewportHeight;

            for (const state of visibleFrames) {
                if (!state.hasRect) {
                    continue;
                }
                const centerRatio = (state.baseTop + state.height * 0.5) / vh;
                const offset = Math.max(-1, Math.min(1, centerRatio - 0.5)) * 14;
                const roundedOffset = Math.round(offset * 10) / 10;
                const nextTransform = `translateY(${roundedOffset.toFixed(1)}px)`;
                if (nextTransform !== state.lastTransform) {
                    state.element.style.transform = nextTransform;
                    state.lastTransform = nextTransform;
                    state.appliedOffset = roundedOffset;
                }
            }

            if (wordmark && wordmarkVisible && wordmarkHasRect) {
                const total = Math.max(1, wordmarkBaseHeight * 1.15);
                const progress = Math.min(1, Math.max(0, (vh - wordmarkBaseTop) / total));
                if (progress >= 0.995) {
                    clearWordmarkStyle();
                } else {
                    const eased = 1 - (1 - progress) * (1 - progress);
                    const yPercent = (1 - eased) * 22;
                    const scale = 0.96 + eased * 0.04;
                    const opacity = 0.22 + eased * 0.78;
                    const nextTransform = `translateY(${yPercent.toFixed(2)}%) scale(${scale.toFixed(4)})`;
                    const nextOpacity = opacity.toFixed(3);
                    if (nextTransform !== wordmarkLastTransform) {
                        wordmark.style.transform = nextTransform;
                        wordmarkLastTransform = nextTransform;
                        wordmarkAppliedYPercent = yPercent;
                        wordmarkAppliedScale = scale;
                    }
                    if (nextOpacity !== wordmarkLastOpacity) {
                        wordmark.style.opacity = nextOpacity;
                        wordmarkLastOpacity = nextOpacity;
                    }
                }
            }
        };

        const scrollSubscriber = {
            read: readScrollMotion,
            write: writeScrollMotion,
        };

        const handleViewportResize = () => {
            viewportHeight = window.innerHeight || 1;
            if (visibleFrames.size > 0 || wordmarkVisible) {
                readScrollMotion();
                writeScrollMotion();
            }
        };

        window.addEventListener('resize', handleViewportResize, { passive: true });

        const syncScrollSubscription = () => {
            const needed = visibleFrames.size > 0 || wordmarkVisible;
            if (needed && !unsubscribeScroll) {
                unsubscribeScroll = subscribeScroll(scrollSubscriber);
                readScrollMotion();
                writeScrollMotion();
            } else if (!needed && unsubscribeScroll) {
                unsubscribeScroll();
                unsubscribeScroll = null;
            }
        };

        const frameObserver = new IntersectionObserver(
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

        let wordmarkObserver: IntersectionObserver | null = null;
        if (wordmark) {
            wordmarkObserver = new IntersectionObserver(
                (entries) => {
                    wordmarkVisible = entries.some((entry) => entry.isIntersecting);
                    if (!wordmarkVisible) {
                        clearWordmarkStyle();
                        wordmarkHasRect = false;
                    }
                    syncScrollSubscription();
                },
                { rootMargin: '80px 0px' },
            );
            wordmarkObserver.observe(wordmark);
        }

        return () => {
            window.removeEventListener('resize', handleViewportResize);
            revealObserver.disconnect();
            frameObserver.disconnect();
            wordmarkObserver?.disconnect();
            if (unsubscribeScroll) {
                unsubscribeScroll();
                unsubscribeScroll = null;
            }
            for (const state of frameStates.values()) {
                if (state.lastTransform !== '') {
                    state.element.style.transform = '';
                }
            }
            clearWordmarkStyle();
            container.classList.remove('landing-flow--reveal-ready');
        };
    }, []);

    return (
        <div ref={sectionsRef} className="landing-flow">
            <section id="showcase" className="story-section showcase-section" aria-labelledby="showcase-heading">
                <div className="section-shell">
                    <h2 id="showcase-heading" className="sr-only">
                        {messages.showcase.sectionLabel}
                    </h2>

                    <div className="showcase-beats">
                        {messages.showcase.items.map((item) => {
                            const isPortrait = item.orientation === 'portrait';
                            return (
                                <article
                                    key={item.id}
                                    className={
                                        isPortrait
                                            ? 'showcase-beat showcase-beat--portrait'
                                            : 'showcase-beat showcase-beat--landscape'
                                    }
                                    data-scroll-reveal
                                >
                                    {isPortrait ? (
                                        <>
                                            <div className="showcase-frame-reveal" data-scroll-parallax>
                                                <div className="showcase-frame showcase-frame--portrait">
                                                    <LoopMedia
                                                        src={item.src}
                                                        poster={item.poster}
                                                        alt={item.alt}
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
                                                    <LoopMedia
                                                        src={item.src}
                                                        poster={item.poster}
                                                        alt={item.alt}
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

            <section id="roles" className="story-section roles-section" aria-labelledby="roles-heading">
                <div className="section-shell">
                    <div className="section-intro" data-scroll-reveal>
                        <h2 id="roles-heading" className="section-heading">
                            {messages.roles.heading}
                        </h2>
                        <p className="section-lead">{messages.roles.lead}</p>
                    </div>

                    <div className="roles-grid" data-scroll-reveal>
                        {messages.roles.items.map((role) => (
                            <article key={role.id} className="role-card">
                                <h3 className="role-title">{role.title}</h3>
                                <p className="role-body">{role.body}</p>
                            </article>
                        ))}
                    </div>
                </div>
            </section>

            <section id="lanes" className="story-section lanes-section" aria-labelledby="lanes-heading">
                <div className="section-shell">
                    <h2 id="lanes-heading" className="lanes-heading" data-scroll-reveal>
                        {messages.lanes.heading}
                    </h2>

                    <div className="lanes-table-wrap" data-scroll-reveal>
                        <table className="lanes-table">
                            <thead>
                                <tr>
                                    <th scope="col" className="lanes-col-tier">
                                        {messages.lanes.columns.tier}
                                    </th>
                                    <th scope="col" className="lanes-col-response">
                                        {messages.lanes.columns.response}
                                    </th>
                                    <th scope="col" className="lanes-col-scope">
                                        {messages.lanes.columns.scope}
                                    </th>
                                </tr>
                            </thead>
                            <tbody>
                                {messages.lanes.items.map((lane) => (
                                    <tr key={lane.id} className="lane-table-row">
                                        <th scope="row" className="lane-cell-tier">
                                            <span className="lane-tier-inner">
                                                <span className={`lane-dot lane-dot--${lane.id}`} aria-hidden="true" />
                                                <span className="lane-name">{lane.label}</span>
                                            </span>
                                        </th>
                                        <td className="lane-cell-response font-tabular">{lane.sla}</td>
                                        <td className="lane-cell-scope">{lane.detail}</td>
                                    </tr>
                                ))}
                            </tbody>
                        </table>
                    </div>
                </div>
            </section>

            <section id="workflow" className="story-section workflow-section" aria-labelledby="workflow-heading">
                <div className="section-shell">
                    <h2 id="workflow-heading" className="section-heading" data-scroll-reveal>
                        {messages.workflow.heading}
                    </h2>

                    <ol className="workflow-grid" data-scroll-reveal>
                        {messages.workflow.items.map((item) => (
                            <li key={item.step} className="workflow-step">
                                <span className="workflow-step-number font-tabular" aria-hidden="true">
                                    {item.step}
                                </span>
                                <h3 className="workflow-step-title">{item.title}</h3>
                                <p className="workflow-step-body">{item.body}</p>
                            </li>
                        ))}
                    </ol>
                </div>
            </section>

            <section id="boundaries" className="story-section boundaries-section" aria-labelledby="boundaries-heading">
                <div className="section-shell">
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

            <section id="faq" className="story-section faq-section" aria-labelledby="faq-heading">
                <div className="section-shell">
                    <h2 id="faq-heading" className="section-heading" data-scroll-reveal>
                        {messages.faq.heading}
                    </h2>

                    <div className="faq-list" data-scroll-reveal>
                        {messages.faq.items.map((item) => (
                            <details key={item.id} className="faq-item">
                                <summary className="faq-question">
                                    <span>{item.question}</span>
                                    <span className="faq-chevron" aria-hidden="true" />
                                </summary>
                                <p className="faq-answer">{item.answer}</p>
                            </details>
                        ))}
                    </div>
                </div>
            </section>

            <section id="status" className="story-section closing-section" aria-labelledby="closing-heading">
                <div className="section-shell">
                    <div className="closing-band" data-scroll-reveal>
                        <ShieldPose pose="rest" size={80} />
                        <h2 id="closing-heading" className="closing-heading">
                            {downloadCopy.headline}
                        </h2>

                        <div className="download-group">
                            {downloadCopy.downloads.map((item) => {
                                const tooltipId = `download-tip-${item.id}`;
                                return (
                                    <div key={item.id} className="download-item">
                                        <button
                                            type="button"
                                            className="download-btn"
                                            aria-disabled="true"
                                            aria-describedby={tooltipId}
                                            onClick={blockDisabledClick}
                                            onKeyDown={blockDisabledKey}
                                        >
                                            <span className="download-icon">
                                                <PlatformMark id={item.id} />
                                            </span>
                                            <span className="download-copy">
                                                <span className="download-sublabel">{item.sublabel}</span>
                                                <span className="download-label">{item.label}</span>
                                            </span>
                                        </button>
                                        <span id={tooltipId} role="tooltip" className="download-tooltip">
                                            {downloadCopy.wipTooltip}
                                        </span>
                                    </div>
                                );
                            })}
                        </div>
                    </div>

                    <aside className="landing-footnotes" aria-label={footnotes.ariaLabel}>
                        <ul className="footnotes-symbols">
                            {footnotes.symbols.map((entry) => (
                                <li key={entry.marker} className="footnote-item">
                                    <span className="footnote-marker" aria-hidden="true">
                                        {entry.marker}
                                    </span>
                                    <span>{entry.text}</span>
                                </li>
                            ))}
                        </ul>

                        <ol className="footnotes-list">
                            {footnotes.numbered.map((entry, index) => (
                                <li key={index} className="footnote-item">
                                    {entry}
                                </li>
                            ))}
                        </ol>

                        {footnotes.closing.map((paragraph, index) => (
                            <p key={index} className="footnote-note">
                                {paragraph}
                            </p>
                        ))}

                        <p className="footnote-note">
                            {footnotes.attribution.prefix}
                            <a
                                href={footnotes.attribution.sourceUrl}
                                target="_blank"
                                rel="noopener noreferrer"
                                className="footnote-link"
                            >
                                {footnotes.attribution.sourceLabel}
                            </a>
                            {footnotes.attribution.middle}
                            <a
                                href={footnotes.attribution.licenseUrl}
                                target="_blank"
                                rel="noopener noreferrer"
                                className="footnote-link"
                            >
                                {footnotes.attribution.licenseLabel}
                            </a>
                            {footnotes.attribution.suffix}
                        </p>
                    </aside>

                    <footer className="landing-footer">
                        <div className="footer-bar">
                            <p className="footer-meta">{downloadCopy.footerMeta}</p>

                            <address className="footer-contact" aria-label={messages.footer.contactAria}>
                                <a
                                    href={CONTACT_INFO.facebookUrl}
                                    target="_blank"
                                    rel="noopener noreferrer"
                                    className="footer-contact-link"
                                >
                                    Facebook
                                </a>
                                <span className="footer-contact-sep" aria-hidden="true">
                                    ·
                                </span>
                                <a href={`mailto:${CONTACT_INFO.email}`} className="footer-contact-link">
                                    {CONTACT_INFO.email}
                                </a>
                                <span className="footer-contact-sep" aria-hidden="true">
                                    ·
                                </span>
                                <a href={`tel:${CONTACT_INFO.phone}`} className="footer-contact-link font-tabular">
                                    {CONTACT_INFO.phone}
                                </a>
                            </address>

                            <button type="button" className="footer-top-btn" onClick={onBackToTop}>
                                <ArrowUpIcon size={14} />
                                <span>{messages.footer.backToTop}</span>
                            </button>
                        </div>

                        <FooterWordmark
                            ariaLabel={downloadCopy.wordmarkAria}
                            peekMessage={downloadCopy.easterEggPeek}
                            binaryCaption={downloadCopy.easterEggBinary}
                        />
                    </footer>
                </div>
            </section>
        </div>
    );
});
