import { useCallback, useEffect, useState } from 'react';
import { BinaryHeroScene } from './components/BinaryHeroScene';
import { LandingSections } from './components/LandingSections';
import { TopBar } from './components/TopBar';
import { subscribeScroll, useSmoothScroll } from './hooks/useSmoothScroll';
import { useTheme } from './hooks/useTheme';
import { useLocale } from './i18n/useLocale';

const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';
const INTRO_REVEAL_SETTLE_MS = 720;

export type IntroPhase = 'playing' | 'revealing' | 'done';

function readInitialIntroPhase(): IntroPhase {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        return 'done';
    }
    return window.matchMedia(REDUCED_MOTION_QUERY)?.matches ? 'done' : 'playing';
}

export function App() {
    const { locale, messages, setLocale } = useLocale();
    const { isDark, toggleTheme } = useTheme();
    const { scrollToTarget } = useSmoothScroll();
    const [scrolled, setScrolled] = useState(false);
    const [introPhase, setIntroPhase] = useState<IntroPhase>(readInitialIntroPhase);

    useEffect(() => {
        if (introPhase !== 'revealing') {
            return;
        }
        const timerId = window.setTimeout(() => {
            setIntroPhase('done');
        }, INTRO_REVEAL_SETTLE_MS);
        return () => window.clearTimeout(timerId);
    }, [introPhase]);

    const handleIntroReveal = useCallback((immediate = false) => {
        setIntroPhase((prev) => {
            if (prev === 'done') {
                return prev;
            }
            return immediate ? 'done' : 'revealing';
        });
    }, []);

    useEffect(() => {
        const updateScrolled = (scrollY: number) => {
            const next = scrollY > 48;
            setScrolled((prev) => (prev === next ? prev : next));
        };
        updateScrolled(window.scrollY);
        return subscribeScroll(updateScrolled);
    }, []);

    const handleExplore = useCallback(() => {
        scrollToTarget('#showcase');
    }, [scrollToTarget]);

    const handleBackToTop = useCallback(() => {
        scrollToTarget(0);
    }, [scrollToTarget]);

    return (
        <div className="app-shell" data-intro-phase={introPhase}>
            <a
                href="#showcase"
                className="skip-link"
                onClick={(event) => {
                    event.preventDefault();
                    scrollToTarget('#showcase');
                }}
            >
                {messages.nav.skipToMain}
            </a>

            <TopBar
                locale={locale}
                messages={messages.nav}
                isDark={isDark}
                scrolled={scrolled}
                onLocaleChange={setLocale}
                onToggleTheme={toggleTheme}
                onBackToTop={handleBackToTop}
            />

            <main>
                <BinaryHeroScene
                    messages={messages.hero}
                    isDark={isDark}
                    scrolled={scrolled}
                    introPlaying={introPhase === 'playing'}
                    onIntroReveal={handleIntroReveal}
                    onExplore={handleExplore}
                />

                <LandingSections
                    locale={locale}
                    messages={messages}
                    onBackToTop={handleBackToTop}
                />
            </main>
        </div>
    );
}

export default App;
