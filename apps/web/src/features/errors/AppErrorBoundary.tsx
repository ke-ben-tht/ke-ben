import { Component, Fragment, useEffect, useId, useRef, type ErrorInfo, type ReactNode } from 'react';
import { KeBenShield } from '../../shared/components/KeBenShield';
import './error-page.css';

interface AppErrorBoundaryProps {
    children: ReactNode;
}

interface AppErrorBoundaryState {
    hasError: boolean;
    error: Error | null;
    retryCount: number;
    copiedDetail: boolean;
    copyFailed: boolean;
}

function isChunkLoadError(error: Error | null): boolean {
    if (!error) {
        return false;
    }
    if (error.name === 'ChunkLoadError') {
        return true;
    }
    const message = error.message.toLowerCase();
    return (
        message.includes('dynamically imported module') ||
        message.includes('importing a module script failed') ||
        message.includes('loading chunk') ||
        message.includes('loading css chunk') ||
        message.includes('unable to preload css')
    );
}

export class AppErrorBoundary extends Component<AppErrorBoundaryProps, AppErrorBoundaryState> {
    override state: AppErrorBoundaryState = {
        hasError: false,
        error: null,
        retryCount: 0,
        copiedDetail: false,
        copyFailed: false,
    };
    private mounted = true;
    private retryResetTimer: number | null = null;
    private copyResetTimer: number | null = null;

    static getDerivedStateFromError(error: Error): Partial<AppErrorBoundaryState> {
        return { hasError: true, error, copiedDetail: false, copyFailed: false };
    }

    override componentDidMount() {
        this.mounted = true;
    }

    override componentDidCatch(error: Error, info: ErrorInfo) {
        console.error('AppErrorBoundary caught render error:', error, info.componentStack);
        if (this.retryResetTimer !== null) {
            window.clearTimeout(this.retryResetTimer);
            this.retryResetTimer = null;
        }
    }

    override componentWillUnmount() {
        this.mounted = false;
        if (this.retryResetTimer !== null) {
            window.clearTimeout(this.retryResetTimer);
            this.retryResetTimer = null;
        }
        if (this.copyResetTimer !== null) {
            window.clearTimeout(this.copyResetTimer);
            this.copyResetTimer = null;
        }
    }

    private scheduleRetryCountReset() {
        if (typeof window === 'undefined') {
            return;
        }
        if (this.retryResetTimer !== null) {
            window.clearTimeout(this.retryResetTimer);
        }
        this.retryResetTimer = window.setTimeout(() => {
            this.retryResetTimer = null;
            this.setState((prev) => (prev.hasError ? prev : { ...prev, retryCount: 0 }));
        }, 10_000);
    }

    private readonly handleCopyError = async () => {
        if (typeof navigator === 'undefined' || !navigator.clipboard?.writeText) {
            this.setState({ copiedDetail: false, copyFailed: true });
            return;
        }
        const message = this.state.error
            ? `${this.state.error.name}: ${this.state.error.message}`
            : 'Unknown client error';
        try {
            await navigator.clipboard.writeText(message);
            if (!this.mounted) {
                return;
            }
            this.setState({ copiedDetail: true, copyFailed: false });
            if (this.copyResetTimer !== null) {
                window.clearTimeout(this.copyResetTimer);
            }
            this.copyResetTimer = window.setTimeout(() => {
                this.copyResetTimer = null;
                if (this.mounted) {
                    this.setState({ copiedDetail: false });
                }
            }, 2000);
        } catch {
            if (!this.mounted) {
                return;
            }
            this.setState({ copiedDetail: false, copyFailed: true });
        }
    };

    private readonly handleGoHome = () => {
        if (isChunkLoadError(this.state.error) || this.state.retryCount >= 1) {
            if (typeof window !== 'undefined') {
                window.location.assign('/');
            }
            return;
        }
        if (typeof window !== 'undefined') {
            window.history.pushState(null, '', '/');
            window.dispatchEvent(new PopStateEvent('popstate'));
        }
        this.setState((prev) => ({
            hasError: false,
            error: null,
            retryCount: prev.retryCount + 1,
            copiedDetail: false,
            copyFailed: false,
        }));
        this.scheduleRetryCountReset();
    };

    private readonly handleRetry = () => {
        if (isChunkLoadError(this.state.error) || this.state.retryCount >= 1) {
            if (typeof window !== 'undefined') {
                window.location.reload();
            }
            return;
        }
        this.setState((prev) => ({
            hasError: false,
            error: null,
            retryCount: prev.retryCount + 1,
            copiedDetail: false,
            copyFailed: false,
        }));
        this.scheduleRetryCountReset();
    };

    override render() {
        if (this.state.hasError) {
            const isChunk = isChunkLoadError(this.state.error);
            const detailText = this.state.error
                ? `${this.state.error.name}: ${this.state.error.message}`
                : null;
            return (
                <div
                    className="error-page"
                    data-error-group="5xx"
                    data-error-status={500}
                >
                    <main className="error-shell" aria-labelledby="boundary-error-title">
                        <KeBenShield size={112} mood="sad" className="error-shield-artwork" />

                        <div role="alert" className="error-copy">
                            <h1 id="boundary-error-title" className="error-title">
                                {isChunk ? 'Ứng dụng vừa được cập nhật' : 'Ứng dụng gặp sự cố hiển thị'}
                            </h1>

                            <p className="error-description">
                                {isChunk
                                    ? 'Phiên bản mới vừa được phát hành. Tải lại trang để tiếp tục.'
                                    : 'Trang gặp lỗi bất ngờ trên trình duyệt. Hãy thử lại hoặc quay về trang chính.'}
                            </p>
                        </div>

                        <div className="error-actions">
                            <button
                                type="button"
                                className="auth-cta"
                                onClick={this.handleRetry}
                            >
                                {isChunk ? 'Tải lại trang' : 'Thử lại'}
                            </button>

                            <button
                                type="button"
                                className="error-home-link"
                                onClick={this.handleGoHome}
                            >
                                Về trang chính
                            </button>
                        </div>

                        {detailText ? (
                            <details className="error-technical-details">
                                <summary>Chi tiết kỹ thuật</summary>
                                <code className="error-technical-code font-tabular">{detailText}</code>
                                <button
                                    type="button"
                                    className="error-home-link error-copy-btn"
                                    onClick={() => void this.handleCopyError()}
                                >
                                    {this.state.copiedDetail ? 'Đã sao chép chi tiết lỗi' : 'Sao chép chi tiết lỗi'}
                                </button>
                                {this.state.copyFailed ? (
                                    <p className="field-validation-error" role="status">
                                        Không thể sao chép tự động. Hãy chọn đoạn mã phía trên để sao chép thủ công.
                                    </p>
                                ) : null}
                            </details>
                        ) : null}
                    </main>
                </div>
            );
        }

        return this.props.children;
    }
}

interface SilentFallbackBoundaryProps {
    children: ReactNode;
    fallback?: ReactNode;
}

interface SilentFallbackBoundaryState {
    hasError: boolean;
}

export class SilentFallbackBoundary extends Component<
    SilentFallbackBoundaryProps,
    SilentFallbackBoundaryState
> {
    override state: SilentFallbackBoundaryState = {
        hasError: false,
    };

    static getDerivedStateFromError(): SilentFallbackBoundaryState {
        return { hasError: true };
    }

    override componentDidCatch(error: Error, info: ErrorInfo) {
        console.error('SilentFallbackBoundary caught render error:', error, info.componentStack);
    }

    override render() {
        if (this.state.hasError) {
            return this.props.fallback ?? null;
        }
        return this.props.children;
    }
}

interface ModalSectionErrorDialogProps {
    heading: string;
    description: string;
    showReload: boolean;
    onRetry: () => void;
    onReload: () => void;
    onDismiss?: () => void;
}

function ModalSectionErrorDialog({
    heading,
    description,
    showReload,
    onRetry,
    onReload,
    onDismiss,
}: ModalSectionErrorDialogProps) {
    const titleId = useId();
    const descId = useId();
    const dialogRef = useRef<HTMLDialogElement>(null);
    const titleRef = useRef<HTMLParagraphElement>(null);
    const backdropPointerDownRef = useRef(false);
    const unmountingRef = useRef(false);
    const onDismissRef = useRef(onDismiss);
    onDismissRef.current = onDismiss;

    useEffect(() => {
        const dialog = dialogRef.current;
        if (!dialog) return;
        unmountingRef.current = false;
        const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
        if (typeof dialog.showModal === 'function') {
            if (!dialog.open) dialog.showModal();
        } else {
            dialog.setAttribute('open', '');
        }
        titleRef.current?.focus();
        return () => {
            unmountingRef.current = true;
            if (typeof dialog.close === 'function' && dialog.open) {
                dialog.close();
            } else {
                dialog.removeAttribute('open');
            }
            if (previousFocus && previousFocus.isConnected) {
                previousFocus.focus();
            }
        };
    }, []);

    return (
        <dialog
            ref={dialogRef}
            className="section-error-modal"
            aria-labelledby={titleId}
            aria-describedby={descId}
            onCancel={(event) => {
                if (event.target !== event.currentTarget) return;
                event.preventDefault();
                event.stopPropagation();
                onDismissRef.current?.();
            }}
            onClose={(event) => {
                if (event.target !== event.currentTarget || unmountingRef.current || dialogRef.current?.open) return;
                onDismissRef.current?.();
            }}
            onPointerDown={(event) => {
                backdropPointerDownRef.current = event.target === event.currentTarget;
            }}
            onClick={(event) => {
                const startedOnBackdrop = backdropPointerDownRef.current;
                backdropPointerDownRef.current = false;
                if (startedOnBackdrop && event.target === event.currentTarget) {
                    onDismissRef.current?.();
                }
            }}
        >
            <div className="section-error-card section-error-card--modal" role="alert">
                <div className="section-error-body">
                    <p id={titleId} ref={titleRef} tabIndex={-1} className="section-error-title">
                        {heading}
                    </p>
                    <p id={descId} className="section-error-description">
                        {description}
                    </p>
                </div>
                <div className="section-error-actions">
                    <button
                        type="button"
                        className="section-error-retry"
                        onClick={onRetry}
                    >
                        Thử lại
                    </button>
                    {showReload ? (
                        <button
                            type="button"
                            className="section-error-secondary"
                            onClick={onReload}
                        >
                            Tải lại trang
                        </button>
                    ) : null}
                    {onDismiss ? (
                        <button
                            type="button"
                            className="section-error-secondary"
                            onClick={onDismiss}
                        >
                            Đóng
                        </button>
                    ) : null}
                </div>
            </div>
        </dialog>
    );
}

interface SectionErrorBoundaryProps {
    children: ReactNode;
    resetKey?: string | number | null;
    label?: string;
    presentation?: 'inline' | 'modal';
    onRetry?: () => void;
    onDismiss?: () => void;
}

interface SectionErrorBoundaryState {
    hasError: boolean;
    error: Error | null;
    attemptKey: number;
}

export class SectionErrorBoundary extends Component<
    SectionErrorBoundaryProps,
    SectionErrorBoundaryState
> {
    override state: SectionErrorBoundaryState = {
        hasError: false,
        error: null,
        attemptKey: 0,
    };

    static getDerivedStateFromError(error: Error): Partial<SectionErrorBoundaryState> {
        return { hasError: true, error };
    }

    override componentDidCatch(error: Error, info: ErrorInfo) {
        console.error('SectionErrorBoundary caught render error:', error, info.componentStack);
    }

    override componentDidUpdate(prevProps: SectionErrorBoundaryProps) {
        if (this.state.hasError && prevProps.resetKey !== this.props.resetKey) {
            this.setState((prev) => ({
                hasError: false,
                error: null,
                attemptKey: prev.attemptKey + 1,
            }));
        }
    }

    private readonly handleRetry = () => {
        if (this.props.onRetry) {
            this.props.onRetry();
        }
        this.setState((prev) => ({
            hasError: false,
            error: null,
            attemptKey: prev.attemptKey + 1,
        }));
    };

    private readonly handleReloadPage = () => {
        if (typeof window !== 'undefined') {
            window.location.reload();
        }
    };

    override render() {
        if (this.state.hasError) {
            const isChunk = isChunkLoadError(this.state.error);
            const heading = isChunk
                ? 'Không tải được giao diện'
                : this.props.label
                  ? `Không thể hiển thị ${this.props.label}`
                  : 'Phần này gặp sự cố hiển thị';
            const description = isChunk
                ? 'Kết nối mạng bị gián đoạn hoặc ứng dụng vừa cập nhật. Thử lại hoặc tải lại trang.'
                : 'Đã có lỗi khi tải nội dung này. Các phần khác vẫn hoạt động bình thường.';
            const showReload = isChunk || this.state.attemptKey >= 1;
            if (this.props.presentation === 'modal') {
                return (
                    <ModalSectionErrorDialog
                        heading={heading}
                        description={description}
                        showReload={showReload}
                        onRetry={this.handleRetry}
                        onReload={this.handleReloadPage}
                        onDismiss={this.props.onDismiss}
                    />
                );
            }
            return (
                <div className="section-error-card" role="alert">
                    <div className="section-error-body">
                        <p className="section-error-title">{heading}</p>
                        <p className="section-error-description">{description}</p>
                    </div>
                    <div className="section-error-actions">
                        <button
                            type="button"
                            className="section-error-retry"
                            onClick={this.handleRetry}
                        >
                            Thử lại
                        </button>
                        {showReload ? (
                            <button
                                type="button"
                                className="section-error-secondary"
                                onClick={this.handleReloadPage}
                            >
                                Tải lại trang
                            </button>
                        ) : null}
                        {this.props.onDismiss ? (
                            <button
                                type="button"
                                className="section-error-secondary"
                                onClick={this.props.onDismiss}
                            >
                                Đóng
                            </button>
                        ) : null}
                    </div>
                </div>
            );
        }

        return <Fragment key={this.state.attemptKey}>{this.props.children}</Fragment>;
    }
}
