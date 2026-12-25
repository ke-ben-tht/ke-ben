import { memo, useCallback, useEffect, useRef, useState, type MouseEvent } from 'react';
import { ChunkLoadFallback } from './ChunkErrorBoundary';
import { ArrowUpIcon } from './Icons';
import { IconGridDiagram } from './IconGridDiagram';
import { buildRouteHref } from '../hooks/useRoute';
import { readPrefersReducedMotion, subscribeReducedMotion } from '../hooks/usePrefersReducedMotion';
import { HERO_MESSAGES } from '../i18n/hero';
import {
    getCachedDevlogsCopy,
    loadDevlogsCopy,
    tryReloadAfterPreloadError,
} from '../i18n/loaders';
import type { DevlogsBundleCopy, Locale } from '../i18n/types';
import './DevlogsPage.css';

interface DevlogsPageProps {
    locale: Locale;
    onNavigateHome: () => void;
    onScrollToTarget: (target: string | number) => void;
    onPageMounted?: () => void;
}

function isPlainLeftClick(event: MouseEvent<HTMLAnchorElement>): boolean {
    return (
        event.button === 0 &&
        !event.metaKey &&
        !event.ctrlKey &&
        !event.shiftKey &&
        !event.altKey
    );
}

export const DevlogsPage = memo(function DevlogsPage({
    locale,
    onNavigateHome,
    onScrollToTarget,
    onPageMounted,
}: DevlogsPageProps) {
    const pageRef = useRef<HTMLDivElement | null>(null);
    const [copy, setCopy] = useState<DevlogsBundleCopy | null>(() => getCachedDevlogsCopy(locale));
    const [hasLoadError, setHasLoadError] = useState(false);
    const [retryAttempt, setRetryAttempt] = useState(0);

    useEffect(() => {
        const cached = getCachedDevlogsCopy(locale);
        if (cached) {
            setCopy(cached);
            setHasLoadError(false);
            return;
        }
        let cancelled = false;
        setHasLoadError(false);
        loadDevlogsCopy(locale).then(
            (loaded) => {
                if (!cancelled) {
                    setCopy(loaded);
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

    const handleRetryLoad = useCallback(() => {
        if (tryReloadAfterPreloadError()) {
            return;
        }
        setHasLoadError(false);
        setRetryAttempt((previous) => previous + 1);
    }, []);

    const isReady = copy !== null && !hasLoadError;

    useEffect(() => {
        if (isReady) {
            onPageMounted?.();
        }
    }, [isReady, onPageMounted]);

    useEffect(() => {
        if (!isReady) {
            return;
        }
        const container = pageRef.current;
        if (!container || typeof window === 'undefined' || typeof IntersectionObserver === 'undefined') {
            return;
        }
        let reducedMotion = readPrefersReducedMotion();
        const blocks = Array.from(container.querySelectorAll<HTMLElement>('[data-devlog-reveal]'));
        let observer: IntersectionObserver | null = null;

        const disableReveal = () => {
            observer?.disconnect();
            observer = null;
            container.classList.remove('devlogs-page--reveal-ready');
        };

        const enableReveal = () => {
            if (reducedMotion || observer) {
                return;
            }
            const pending = blocks.filter((block) => !block.classList.contains('is-revealed'));
            let remaining = pending.length;
            if (remaining === 0) {
                return;
            }
            observer = new IntersectionObserver(
                (entries) => {
                    for (const entry of entries) {
                        if (!entry.isIntersecting) {
                            continue;
                        }
                        const target = entry.target as HTMLElement;
                        target.classList.add('is-revealed');
                        observer?.unobserve(target);
                        remaining -= 1;
                        if (remaining <= 0) {
                            observer?.disconnect();
                            observer = null;
                        }
                    }
                },
                { rootMargin: '0px 0px -6% 0px', threshold: 0.04 },
            );
            container.classList.add('devlogs-page--reveal-ready');
            for (const block of pending) {
                observer.observe(block);
            }
        };

        enableReveal();
        const unsubscribeMotion = subscribeReducedMotion((nextReduced) => {
            reducedMotion = nextReduced;
            if (reducedMotion) {
                disableReveal();
            } else {
                enableReveal();
            }
        });

        return () => {
            unsubscribeMotion();
            disableReveal();
        };
    }, [isReady]);

    if (hasLoadError) {
        const recovery = HERO_MESSAGES[locale].recovery;
        return (
            <div className="devlogs-fallback-wrap">
                <ChunkLoadFallback
                    message={recovery.devlogsMessage}
                    retryLabel={recovery.retryLabel}
                    hotlineLabel={recovery.hotlineLabel}
                    onRetry={handleRetryLoad}
                />
            </div>
        );
    }

    if (!copy) {
        return <div className="devlogs-loading-spacer" aria-hidden="true" />;
    }

    const homeHref = buildRouteHref('home', locale);
    const { entryOne, entryTwo } = copy;

    const handleHomeLinkClick = (event: MouseEvent<HTMLAnchorElement>) => {
        if (!isPlainLeftClick(event)) {
            return;
        }
        event.preventDefault();
        onNavigateHome();
    };

    return (
        <div ref={pageRef} id="devlogs-main" tabIndex={-1} className="devlogs-page">
            <div className="devlogs-container">
                <header className="devlogs-hero">
                    <h1 className="devlogs-title">{copy.title}</h1>
                </header>

                <article
                    id={entryOne.id}
                    className="devlog-article"
                    aria-labelledby={`${entryOne.id}-heading`}
                    data-devlog-reveal
                >
                    <p className="devlog-number font-tabular">{entryOne.number}</p>
                    <h2 id={`${entryOne.id}-heading`} className="devlog-heading">
                        {entryOne.title}
                    </h2>
                    <div className="devlog-prose">
                        {entryOne.paragraphs.map((paragraph, index) => (
                            <p key={index} className="devlog-paragraph">
                                {paragraph}
                            </p>
                        ))}
                    </div>
                </article>

                <article
                    id={entryTwo.id}
                    className="devlog-article"
                    aria-labelledby={`${entryTwo.id}-heading`}
                    data-devlog-reveal
                >
                    <p className="devlog-number font-tabular">{entryTwo.number}</p>
                    <h2 id={`${entryTwo.id}-heading`} className="devlog-heading">
                        {entryTwo.title}
                    </h2>
                    <div className="devlog-prose">
                        {entryTwo.paragraphs.map((paragraph, index) => (
                            <p key={index} className="devlog-paragraph">
                                {paragraph}
                            </p>
                        ))}
                    </div>

                    <div className="devlog-visual-block">
                        <IconGridDiagram copy={entryTwo.iconGrid} />
                    </div>
                </article>

                <footer className="devlogs-footer">
                    <a href={homeHref} className="devlogs-footer-action" onClick={handleHomeLinkClick}>
                        <span aria-hidden="true">←</span>
                        <span>{copy.backToHome}</span>
                    </a>

                    <button
                        type="button"
                        className="devlogs-footer-action"
                        onClick={() => onScrollToTarget(0)}
                    >
                        <ArrowUpIcon size={14} />
                        <span>{copy.backToTop}</span>
                    </button>
                </footer>
            </div>
        </div>
    );
});

export default DevlogsPage;
