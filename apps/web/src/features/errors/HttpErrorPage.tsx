import { lazy, Suspense, type ReactNode } from 'react';
import { ShieldPose } from '../../shared/components/ShieldPose';
import { KeBenShield } from '../../shared/components/KeBenShield';
import { usePrefersReducedMotion } from '../../shared/motion';
import { SilentFallbackBoundary } from './AppErrorBoundary';
import { getHttpErrorMeta } from './httpErrorCatalog';
import './error-page.css';

const AsciiBackdrop = lazy(() =>
    import('../../shared/components/AsciiBackdrop').then((module) => ({
        default: module.AsciiBackdrop,
    })),
);

const LIGHT_ERROR_GRADIENT_COLORS = ['#1e3fd8', '#f6f8ff', '#a5d8ff', '#38bdf8'] as const;
const DARK_ERROR_GRADIENT_COLORS = ['#0b1b54', '#163aa8', '#1d5cd6', '#38bdf8'] as const;

export interface HttpErrorPageProps {
    status: number;
    isDark: boolean;
    themeToggle?: ReactNode;
    isNetworkError?: boolean;
    overrideTitle?: string;
    overrideDescription?: string;
    secondaryAction?: {
        label: string;
        onClick: () => void;
    };
    onGoHome: () => void;
    onRetry?: () => void;
}

export function HttpErrorPage({
    status,
    isDark,
    themeToggle,
    isNetworkError,
    overrideTitle,
    overrideDescription,
    secondaryAction,
    onGoHome,
    onRetry,
}: HttpErrorPageProps) {
    const meta = getHttpErrorMeta(status);
    const reducedMotion = usePrefersReducedMotion();
    const titleText = overrideTitle ?? meta.title;
    const descriptionText = overrideDescription ?? meta.description;

    const handlePrimaryAction = () => {
        if (meta.primaryAction === 'retry') {
            if (onRetry) {
                onRetry();
                return;
            }
            window.location.reload();
            return;
        }
        onGoHome();
    };

    return (
        <>
            <div className="intro-backdrop" aria-hidden="true">
                {!reducedMotion ? (
                    <SilentFallbackBoundary>
                        <Suspense fallback={null}>
                            <AsciiBackdrop
                                colors={isDark ? DARK_ERROR_GRADIENT_COLORS : LIGHT_ERROR_GRADIENT_COLORS}
                                shape="horizon"
                                characters="01"
                                cellSize={20}
                                density={0.68}
                                gradientOpacity={isDark ? 0.78 : 0.34}
                                glyphOpacity={isDark ? 0.54 : 0.46}
                                depthOfField={0.55}
                                glow={0.35}
                                flicker={0}
                                speed={0.45}
                                grain={0}
                                mouseInteraction={false}
                                clickEffect="none"
                                idleTimeoutMs={1200}
                                lightMode={!isDark}
                            />
                        </Suspense>
                    </SilentFallbackBoundary>
                ) : null}
            </div>
            <div className="error-page" data-error-group={meta.group} data-error-status={meta.status}>
                {themeToggle ? <div className="error-tools">{themeToggle}</div> : null}
                <main className="error-shell" aria-labelledby="http-error-title">
                    {isNetworkError ? (
                        <ShieldPose pose="umbrella" size={112} />
                    ) : (
                        <KeBenShield size={112} mood="sad" className="error-shield-artwork" />
                    )}

                    <div role="alert" className="error-copy">
                        <p className="error-code" aria-label={`Mã lỗi ${meta.status}`}>
                            {meta.status}
                        </p>

                        <h1 id="http-error-title" className="error-title">
                            {titleText}
                        </h1>

                        <p className="error-description">{descriptionText}</p>
                    </div>

                    <div className="error-actions">
                        <button type="button" className="auth-cta" onClick={handlePrimaryAction}>
                            {meta.primaryLabel}
                        </button>

                        {meta.primaryAction === 'retry' ? (
                            <button
                                type="button"
                                className="error-home-link"
                                onClick={onGoHome}
                            >
                                Về trang chính
                            </button>
                        ) : null}

                        {secondaryAction ? (
                            <button
                                type="button"
                                className="error-home-link"
                                onClick={secondaryAction.onClick}
                            >
                                {secondaryAction.label}
                            </button>
                        ) : null}
                    </div>
                </main>
            </div>
        </>
    );
}
