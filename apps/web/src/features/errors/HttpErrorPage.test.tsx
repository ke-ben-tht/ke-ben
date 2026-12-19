import '@testing-library/jest-dom/vitest';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
    AppErrorBoundary,
    SectionErrorBoundary,
    SilentFallbackBoundary,
} from './AppErrorBoundary';
import { HttpErrorPage } from './HttpErrorPage';
import { resolveErrorStatusFromPath } from './httpErrorCatalog';

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

describe('resolveErrorStatusFromPath', () => {
    it('maps root to null, explicit error routes to status codes, and unknown paths to 404', () => {
        expect(resolveErrorStatusFromPath('/')).toBeNull();
        expect(resolveErrorStatusFromPath('/index.html')).toBeNull();
        expect(resolveErrorStatusFromPath('/403')).toBe(403);
        expect(resolveErrorStatusFromPath('/errors/429')).toBe(429);
        expect(resolveErrorStatusFromPath('/500')).toBe(500);
        expect(resolveErrorStatusFromPath('/503/')).toBe(503);
        expect(resolveErrorStatusFromPath('/duong-dan-la')).toBe(404);
    });
});

describe('HttpErrorPage', () => {
    it('renders 4xx view with sad shield and home action', () => {
        const onGoHome = vi.fn();
        const { container } = render(
            <HttpErrorPage status={404} isDark={false} onGoHome={onGoHome} />,
        );

        expect(screen.getByText('404')).toBeInTheDocument();
        expect(screen.getByText('Không tìm thấy trang')).toBeInTheDocument();
        expect(container.querySelector('[data-shield-smile-scale] path')?.getAttribute('d')).toBe(
            'M394 679 Q512 561 630 679',
        );

        fireEvent.click(screen.getByRole('button', { name: 'Về trang chính' }));
        expect(onGoHome).toHaveBeenCalledTimes(1);
    });

    it('renders 5xx view with retry and home actions', () => {
        const onGoHome = vi.fn();
        const onRetry = vi.fn();
        render(
            <HttpErrorPage status={503} isDark onGoHome={onGoHome} onRetry={onRetry} />,
        );

        expect(screen.getByText('503')).toBeInTheDocument();
        expect(screen.getByText('Dịch vụ tạm gián đoạn')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
        expect(onRetry).toHaveBeenCalledTimes(1);

        fireEvent.click(screen.getByRole('button', { name: 'Về trang chính' }));
        expect(onGoHome).toHaveBeenCalledTimes(1);
    });
});

describe('AppErrorBoundary', () => {
    it('catches render errors and displays the 500 fallback page', () => {
        const consoleErrorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});

        function CrashComponent(): never {
            throw new Error('boom');
        }

        render(
            <AppErrorBoundary>
                <CrashComponent />
            </AppErrorBoundary>,
        );

        expect(screen.getByRole('alert')).toBeInTheDocument();
        expect(screen.getByText('Ứng dụng gặp sự cố hiển thị')).toBeInTheDocument();
        expect(screen.getByText('Error: boom')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Thử lại' })).toBeInTheDocument();
        expect(consoleErrorSpy).toHaveBeenCalledWith(
            'AppErrorBoundary caught render error:',
            expect.any(Error),
            expect.any(String),
        );
    });

    it('reloads or navigates home on chunk load failures and repeated render crashes', () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        const reloadSpy = vi.fn();
        const assignSpy = vi.fn();
        const originalLocation = window.location;
        Object.defineProperty(window, 'location', {
            configurable: true,
            value: {
                ...originalLocation,
                reload: reloadSpy,
                assign: assignSpy,
            },
        });

        try {
            function ChunkCrash(): never {
                throw new TypeError('Failed to fetch dynamically imported module: /assets/view.js');
            }

            const chunkView = render(
                <AppErrorBoundary>
                    <ChunkCrash />
                </AppErrorBoundary>,
            );
            fireEvent.click(screen.getByRole('button', { name: 'Tải lại trang' }));
            expect(reloadSpy).toHaveBeenCalledTimes(1);
            fireEvent.click(screen.getByRole('button', { name: 'Về trang chính' }));
            expect(assignSpy).toHaveBeenCalledWith('/');
            chunkView.unmount();

            function AlwaysCrash(): never {
                throw new Error('persistent crash');
            }

            render(
                <AppErrorBoundary>
                    <AlwaysCrash />
                </AppErrorBoundary>,
            );
            fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
            expect(reloadSpy).toHaveBeenCalledTimes(1);
            fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
            expect(reloadSpy).toHaveBeenCalledTimes(2);
        } finally {
            Object.defineProperty(window, 'location', {
                configurable: true,
                value: originalLocation,
            });
        }
    });

    it('degrades silently with SilentFallbackBoundary and retries inline with SectionErrorBoundary', () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});

        function WebGLCrash(): never {
            throw new Error('webgl shader failed');
        }

        const { container } = render(
            <div>
                <SilentFallbackBoundary>
                    <WebGLCrash />
                </SilentFallbackBoundary>
                <span>backdrop-ok</span>
            </div>,
        );
        expect(screen.getByText('backdrop-ok')).toBeInTheDocument();
        expect(container.textContent).toBe('backdrop-ok');

        let shouldFail = true;
        function FlakySection() {
            if (shouldFail) {
                throw new TypeError('Failed to fetch dynamically imported module: /assets/chunk.js');
            }
            return <div>section-recovered</div>;
        }

        const onRetry = vi.fn(() => {
            shouldFail = false;
        });
        render(
            <SectionErrorBoundary label="tab" onRetry={onRetry}>
                <FlakySection />
            </SectionErrorBoundary>,
        );
        expect(screen.getByRole('alert')).toBeInTheDocument();
        expect(screen.getByText('Không tải được giao diện')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Thử lại' }));
        expect(onRetry).toHaveBeenCalledTimes(1);
        expect(screen.getByText('section-recovered')).toBeInTheDocument();
    });

    it('skips setState and reset timer if AppErrorBoundary unmounts while copying error detail', async () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        const setTimeoutSpy = vi.spyOn(window, 'setTimeout');
        let resolveWrite!: () => void;
        const originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
        Object.defineProperty(navigator, 'clipboard', {
            configurable: true,
            value: {
                writeText: vi.fn(
                    () =>
                        new Promise<void>((resolve) => {
                            resolveWrite = resolve;
                        }),
                ),
            },
        });

        function CrashComponent(): never {
            throw new Error('copy-unmount-race');
        }

        try {
            const view = render(
                <AppErrorBoundary>
                    <CrashComponent />
                </AppErrorBoundary>,
            );
            const timersBeforeCopy = setTimeoutSpy.mock.calls.length;
            fireEvent.click(screen.getByRole('button', { name: 'Sao chép chi tiết lỗi' }));
            view.unmount();

            resolveWrite();
            await Promise.resolve();
            await Promise.resolve();

            expect(setTimeoutSpy.mock.calls.length).toBe(timersBeforeCopy);
        } finally {
            if (originalClipboard) {
                Object.defineProperty(navigator, 'clipboard', originalClipboard);
            } else {
                Reflect.deleteProperty(navigator, 'clipboard');
            }
        }
    });

    it('renders modal SectionErrorBoundary inside an accessible dialog and dismisses on Escape', () => {
        vi.spyOn(console, 'error').mockImplementation(() => {});
        const onDismiss = vi.fn();

        function ModalCrash(): never {
            throw new Error('sheet-crash');
        }

        render(
            <SectionErrorBoundary presentation="modal" label="cài đặt" onDismiss={onDismiss}>
                <ModalCrash />
            </SectionErrorBoundary>,
        );

        const dialog = screen.getByRole('dialog');
        expect(dialog).toBeInTheDocument();
        const title = within(dialog).getByText('Không thể hiển thị cài đặt');
        expect(title).toBeInTheDocument();
        expect(document.activeElement).toBe(title);

        const cancelEvent = new Event('cancel', { bubbles: false, cancelable: true });
        fireEvent(dialog, cancelEvent);
        expect(cancelEvent.defaultPrevented).toBe(true);
        expect(onDismiss).toHaveBeenCalledTimes(1);
    });
});
