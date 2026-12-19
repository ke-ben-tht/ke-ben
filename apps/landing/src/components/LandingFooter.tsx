import { memo, useCallback, useEffect, useState } from 'react';
import { ChunkLoadFallback } from './ChunkErrorBoundary';
import { FooterWordmark } from './FooterWordmark';
import { ArrowUpIcon } from './Icons';
import { HERO_MESSAGES } from '../i18n/hero';
import {
    getCachedFooterCopy,
    loadFooterCopy,
    tryReloadAfterPreloadError,
} from '../i18n/loaders';
import type { FooterBundleCopy, Locale } from '../i18n/types';
import './LandingFooter.css';

const CONTACT_INFO = {
    facebookUrl: 'https://www.facebook.com/keben.dl/',
    email: 'keben.dl.2026@gmail.com',
    phoneDisplay: '0866 044 623',
    phoneHref: 'tel:+84866044623',
} as const;

interface LandingFooterProps {
    locale: Locale;
    onBackToTop: () => void;
}

export const LandingFooter = memo(function LandingFooter({
    locale,
    onBackToTop,
}: LandingFooterProps) {
    const [copy, setCopy] = useState<FooterBundleCopy | null>(() => getCachedFooterCopy(locale));
    const [hasLoadError, setHasLoadError] = useState(false);
    const [retryAttempt, setRetryAttempt] = useState(0);

    useEffect(() => {
        const cached = getCachedFooterCopy(locale);
        if (cached) {
            setCopy(cached);
            setHasLoadError(false);
            return;
        }
        let cancelled = false;
        setHasLoadError(false);
        loadFooterCopy(locale).then(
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

    const handleRetryLocaleLoad = useCallback(() => {
        if (tryReloadAfterPreloadError()) {
            return;
        }
        setHasLoadError(false);
        setRetryAttempt((previous) => previous + 1);
    }, []);

    if (hasLoadError) {
        const recovery = HERO_MESSAGES[locale].recovery;
        return (
            <ChunkLoadFallback
                message={recovery.footerMessage}
                retryLabel={recovery.retryLabel}
                hotlineLabel={recovery.hotlineLabel}
                onRetry={handleRetryLocaleLoad}
            />
        );
    }

    if (!copy) {
        return null;
    }

    const { footer, footnotes } = copy;

    return (
        <>
            <aside className="landing-footnotes" aria-label={footnotes.ariaLabel}>
                <ul className="footnotes-symbols">
                    {footnotes.symbols.map((entry) => (
                        <li key={entry.id} className="footnote-item">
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
                    <p className="footer-meta">{footer.copyright}</p>

                    <address className="footer-contact" aria-label={footer.contactAriaLabel}>
                        <a
                            href={CONTACT_INFO.facebookUrl}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="footer-contact-link"
                        >
                            Facebook
                        </a>
                        <span className="footer-contact-separator" aria-hidden="true">
                            ·
                        </span>
                        <a href={`mailto:${CONTACT_INFO.email}`} className="footer-contact-link">
                            {CONTACT_INFO.email}
                        </a>
                        <span className="footer-contact-separator" aria-hidden="true">
                            ·
                        </span>
                        <a href={CONTACT_INFO.phoneHref} className="footer-contact-link font-tabular">
                            {CONTACT_INFO.phoneDisplay}
                        </a>
                    </address>

                    <button type="button" className="footer-top-button" onClick={onBackToTop}>
                        <ArrowUpIcon size={14} />
                        <span>{footer.backToTop}</span>
                    </button>
                </div>

                <FooterWordmark
                    ariaLabel={footer.wordmarkAriaLabel}
                    binaryCaption={footer.wordmarkBinaryCaption}
                />
            </footer>
        </>
    );
});

export default LandingFooter;
