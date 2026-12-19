import { Component, type ErrorInfo, type ReactNode } from 'react';

interface ChunkErrorBoundaryProps {
    children: ReactNode;
    fallback: ReactNode | ((retry: () => void) => ReactNode);
    onRetry?: () => void;
    resetKey?: string | number;
}

interface ChunkErrorBoundaryState {
    hasError: boolean;
}

export class ChunkErrorBoundary extends Component<ChunkErrorBoundaryProps, ChunkErrorBoundaryState> {
    state: ChunkErrorBoundaryState = { hasError: false };

    static getDerivedStateFromError(): ChunkErrorBoundaryState {
        return { hasError: true };
    }

    componentDidCatch(_error: Error, _errorInfo: ErrorInfo): void {}

    componentDidUpdate(previousProps: ChunkErrorBoundaryProps): void {
        if (this.state.hasError && previousProps.resetKey !== this.props.resetKey) {
            this.setState({ hasError: false });
        }
    }

    handleRetry = (): void => {
        this.props.onRetry?.();
        this.setState({ hasError: false });
    };

    render(): ReactNode {
        if (this.state.hasError) {
            const { fallback } = this.props;
            return typeof fallback === 'function' ? fallback(this.handleRetry) : fallback;
        }
        return this.props.children;
    }
}

interface ChunkLoadFallbackProps {
    message: string;
    retryLabel: string;
    hotlineLabel: string;
    onRetry: () => void;
}

export function ChunkLoadFallback({
    message,
    retryLabel,
    hotlineLabel,
    onRetry,
}: ChunkLoadFallbackProps) {
    return (
        <div className="chunk-error-fallback" role="alert">
            <p className="chunk-error-message">{message}</p>
            <div className="chunk-error-actions">
                <button type="button" className="chunk-error-retry" onClick={onRetry}>
                    {retryLabel}
                </button>
                <a href="tel:111" className="chunk-error-hotline">
                    {hotlineLabel}
                </a>
            </div>
        </div>
    );
}
