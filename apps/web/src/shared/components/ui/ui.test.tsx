import '@testing-library/jest-dom/vitest';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { InlineConfirmButton } from './InlineConfirmButton';
import { CopyButton } from './CopyButton';
import { Disclosure } from './Disclosure';
import { SegmentedControl } from './SegmentedControl';
import { Switch } from './Switch';

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

describe('Shared UI primitives', () => {
    it('supports keyboard navigation and both ARIA modes on SegmentedControl', () => {
        const onChange = vi.fn();
        const { rerender } = render(
            <SegmentedControl
                label="Chu kỳ"
                value="7"
                onValueChange={onChange}
                options={[
                    { value: '7', label: '7 ngày' },
                    { value: '30', label: '30 ngày' },
                    { value: '90', label: '90 ngày' },
                ]}
            />,
        );

        const first = screen.getByRole('button', { name: '7 ngày' });
        expect(first).toHaveAttribute('aria-pressed', 'true');

        fireEvent.keyDown(first, { key: 'ArrowRight' });
        expect(onChange).toHaveBeenLastCalledWith('30');

        fireEvent.keyDown(first, { key: 'End' });
        expect(onChange).toHaveBeenLastCalledWith('90');

        rerender(
            <SegmentedControl
                label="Chu kỳ"
                value="7"
                onValueChange={onChange}
                options={[
                    { value: '7', label: '7 ngày' },
                    { value: '30', label: '30 ngày', disabled: true },
                    { value: '90', label: '90 ngày' },
                ]}
            />,
        );

        fireEvent.keyDown(screen.getByRole('button', { name: '7 ngày' }), { key: 'ArrowRight' });
        expect(onChange).toHaveBeenLastCalledWith('90');

        rerender(
            <SegmentedControl
                label="Khu vực"
                mode="tabs"
                value="chat"
                onValueChange={onChange}
                options={[
                    { value: 'chat', label: 'Nhắn tin' },
                    { value: 'details', label: 'Chi tiết' },
                ]}
            />,
        );

        expect(screen.getByRole('tab', { name: 'Nhắn tin' })).toHaveAttribute('aria-selected', 'true');
        expect(screen.getByRole('tab', { name: 'Chi tiết' })).toHaveAttribute('aria-selected', 'false');
    });

    it('copies without phantom DOM text and surfaces unsupported clipboard reason in CopyButton', async () => {
        const originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
        const onCopied = vi.fn();
        const onCopyError = vi.fn();

        Object.defineProperty(navigator, 'clipboard', {
            configurable: true,
            value: undefined,
        });

        try {
            render(
                <CopyButton
                    value="KB-1234"
                    label="Sao chép mã"
                    copiedLabel="Đã sao chép"
                    onCopied={onCopied}
                    onCopyError={onCopyError}
                />,
            );

            expect(screen.queryByText('Đã sao chép')).not.toBeInTheDocument();
            fireEvent.click(screen.getByRole('button', { name: 'Sao chép mã' }));
            await waitFor(() => {
                expect(onCopyError).toHaveBeenCalledWith('unsupported');
            });
            expect(screen.queryByText('Đã sao chép')).not.toBeInTheDocument();

            const writeText = vi.fn(async () => {});
            Object.defineProperty(navigator, 'clipboard', {
                configurable: true,
                value: { writeText },
            });

            fireEvent.click(screen.getByRole('button', { name: 'Sao chép mã' }));
            await waitFor(() => {
                expect(writeText).toHaveBeenCalledWith('KB-1234');
                expect(onCopied).toHaveBeenCalledTimes(1);
                expect(screen.getByText('Đã sao chép')).toBeInTheDocument();
            });
            const liveRegion = document.querySelector('[aria-live="polite"]');
            expect(liveRegion).toHaveTextContent('Đã sao chép vào bộ nhớ tạm');
        } finally {
            if (originalClipboard) {
                Object.defineProperty(navigator, 'clipboard', originalClipboard);
            } else {
                Reflect.deleteProperty(navigator, 'clipboard');
            }
        }
    });

    it('guards CopyButton against post-unmount state updates during async clipboard write', async () => {
        const originalClipboard = Object.getOwnPropertyDescriptor(navigator, 'clipboard');
        let resolveWrite!: () => void;
        const writeText = vi.fn(
            () =>
                new Promise<void>((resolve) => {
                    resolveWrite = resolve;
                }),
        );
        const onCopied = vi.fn();
        Object.defineProperty(navigator, 'clipboard', {
            configurable: true,
            value: { writeText },
        });
        try {
            const view = render(
                <CopyButton value="KB-9999" label="Sao chép" onCopied={onCopied} />,
            );
            fireEvent.click(screen.getByRole('button', { name: 'Sao chép' }));
            view.unmount();
            resolveWrite();
            await Promise.resolve();
            expect(onCopied).not.toHaveBeenCalled();
        } finally {
            if (originalClipboard) {
                Object.defineProperty(navigator, 'clipboard', originalClipboard);
            } else {
                Reflect.deleteProperty(navigator, 'clipboard');
            }
        }
    });

    it('expands to confirm, avoids focus hijacking when busy toggles, and closes cleanly on resolve in InlineConfirmButton', async () => {
        let resolveConfirm!: () => void;
        const onConfirm = vi.fn(
            () =>
                new Promise<void>((resolve) => {
                    resolveConfirm = resolve;
                }),
        );
        const { rerender } = render(
            <InlineConfirmButton
                label="Đăng xuất"
                prompt="Bạn muốn đăng xuất khỏi thiết bị này?"
                confirmLabel="Xác nhận đăng xuất"
                cancelLabel="Hủy"
                onConfirm={onConfirm}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: 'Đăng xuất' }));
        const cancelButton = screen.getByRole('button', { name: 'Hủy' });
        const confirmButton = screen.getByRole('button', { name: 'Xác nhận đăng xuất' });
        expect(confirmButton).toBeInTheDocument();
        expect(document.activeElement).toBe(cancelButton);

        const escapeEvent = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true, bubbles: true });
        fireEvent(window, escapeEvent);
        expect(escapeEvent.defaultPrevented).toBe(true);
        expect(screen.queryByRole('button', { name: 'Xác nhận đăng xuất' })).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Đăng xuất' }));
        const nextConfirmButton = screen.getByRole('button', { name: 'Xác nhận đăng xuất' });
        nextConfirmButton.focus();
        fireEvent.click(nextConfirmButton);
        expect(onConfirm).toHaveBeenCalledTimes(1);
        expect(document.activeElement).not.toBe(screen.getByRole('button', { name: 'Hủy' }));

        resolveConfirm();
        await waitFor(() => {
            expect(screen.queryByRole('button', { name: 'Xác nhận đăng xuất' })).not.toBeInTheDocument();
        });

        const rejectingConfirm = vi.fn(() => Promise.reject(new Error('network')));
        rerender(
            <InlineConfirmButton
                label="Đăng xuất"
                prompt="Bạn muốn đăng xuất khỏi thiết bị này?"
                confirmLabel="Xác nhận đăng xuất"
                cancelLabel="Hủy"
                onConfirm={rejectingConfirm}
            />,
        );
        fireEvent.click(screen.getByRole('button', { name: 'Đăng xuất' }));
        fireEvent.click(screen.getByRole('button', { name: 'Xác nhận đăng xuất' }));
        await waitFor(() => {
            expect(rejectingConfirm).toHaveBeenCalledTimes(1);
            expect(screen.getByRole('button', { name: 'Xác nhận đăng xuất' })).not.toBeDisabled();
        });
    });

    it('toggles Switch state and unmounts Disclosure content when closed', () => {
        const onChange = vi.fn();
        const { rerender } = render(
            <div>
                <Switch
                    checked={false}
                    onCheckedChange={onChange}
                    ariaLabel="Tắt rung"
                />
                <Disclosure open={false}>
                    <span>Nội dung ẩn</span>
                </Disclosure>
            </div>,
        );

        expect(screen.queryByText('Nội dung ẩn')).not.toBeInTheDocument();
        const toggle = screen.getByRole('switch', { name: 'Tắt rung' });
        expect(toggle).toHaveAttribute('aria-checked', 'false');
        fireEvent.click(toggle);
        expect(onChange).toHaveBeenCalledWith(true);

        rerender(
            <div>
                <Switch
                    checked
                    onCheckedChange={onChange}
                    ariaLabel="Tắt rung"
                />
                <Disclosure open>
                    <span>Nội dung ẩn</span>
                </Disclosure>
            </div>,
        );
        expect(screen.getByRole('switch', { name: 'Tắt rung' })).toHaveAttribute('aria-checked', 'true');
        expect(screen.getByText('Nội dung ẩn')).toBeInTheDocument();
    });

    it('keeps Disclosure in opening state until animation frames tick instead of snapping synchronously to open', () => {
        const queuedFrames: FrameRequestCallback[] = [];
        const originalMatchMedia = Object.getOwnPropertyDescriptor(window, 'matchMedia');
        Object.defineProperty(window, 'matchMedia', {
            configurable: true,
            value: vi.fn((query: string) => ({
                matches: query === '(prefers-reduced-motion: no-preference)',
                media: query,
                onchange: null,
                addEventListener: vi.fn(),
                removeEventListener: vi.fn(),
                addListener: vi.fn(),
                removeListener: vi.fn(),
                dispatchEvent: vi.fn(),
            })),
        });
        vi.spyOn(window, 'requestAnimationFrame').mockImplementation((cb) => {
            queuedFrames.push(cb);
            return queuedFrames.length;
        });
        vi.spyOn(window, 'cancelAnimationFrame').mockImplementation(() => {});

        try {
            const { container, rerender } = render(
                <Disclosure open={false}>
                    <span>Chi tiết mở rộng</span>
                </Disclosure>,
            );
            expect(container.querySelector('.ui-disclosure')).toBeNull();

            rerender(
                <Disclosure open={true}>
                    <span>Chi tiết mở rộng</span>
                </Disclosure>,
            );

            const disclosure = container.querySelector('.ui-disclosure');
            expect(disclosure).toHaveAttribute('data-state', 'opening');
            expect(queuedFrames.length).toBeGreaterThan(0);

            act(() => {
                const first = queuedFrames.shift();
                first?.(16);
            });
            expect(disclosure).toHaveAttribute('data-state', 'opening');

            act(() => {
                const second = queuedFrames.shift();
                second?.(32);
            });
            expect(disclosure).toHaveAttribute('data-state', 'open');
        } finally {
            if (originalMatchMedia) {
                Object.defineProperty(window, 'matchMedia', originalMatchMedia);
            } else {
                Reflect.deleteProperty(window, 'matchMedia');
            }
        }
    });

    it('preserves data-animated="true" across spec-compliant ResizeObserver initial callbacks and loaded document.fonts.ready, without thrashing observers on inline SegmentedControl options', async () => {
        const originalResizeObserver = Object.getOwnPropertyDescriptor(globalThis, 'ResizeObserver');
        const originalFonts = Object.getOwnPropertyDescriptor(document, 'fonts');
        let createdObservers = 0;
        const activeCallbacks = new Set<() => void>();

        class SpecResizeObserver {
            private readonly callback: () => void;
            constructor(cb: ResizeObserverCallback) {
                createdObservers += 1;
                this.callback = () => cb([], this as unknown as ResizeObserver);
                activeCallbacks.add(this.callback);
            }
            observe() {
                this.callback();
            }
            unobserve() {}
            disconnect() {
                activeCallbacks.delete(this.callback);
            }
        }

        Object.defineProperty(globalThis, 'ResizeObserver', {
            configurable: true,
            value: SpecResizeObserver,
        });
        Object.defineProperty(document, 'fonts', {
            configurable: true,
            value: {
                status: 'loaded',
                ready: Promise.resolve(),
            },
        });

        const getRectSpy = vi
            .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
            .mockImplementation(function (this: HTMLElement) {
                const key = this.dataset?.indicatorKey;
                if (key === 'a') {
                    return { left: 4, top: 4, width: 60, height: 32, right: 64, bottom: 36, x: 4, y: 4, toJSON: () => ({}) };
                }
                if (key === 'b') {
                    return { left: 68, top: 4, width: 70, height: 32, right: 138, bottom: 36, x: 68, y: 4, toJSON: () => ({}) };
                }
                return { left: 0, top: 0, width: 150, height: 40, right: 150, bottom: 40, x: 0, y: 0, toJSON: () => ({}) };
            });

        try {
            function Wrapper({ value, tick }: { value: 'a' | 'b'; tick: number }) {
                return (
                    <div data-tick={tick}>
                        <SegmentedControl
                            value={value}
                            onValueChange={vi.fn()}
                            options={[
                                { value: 'a', label: 'Mục A' },
                                { value: 'b', label: 'Mục B' },
                            ]}
                        />
                    </div>
                );
            }

            const view = render(<Wrapper value="a" tick={0} />);
            const observersAfterMount = createdObservers;
            const indicator = view.container.querySelector<HTMLElement>('.sliding-indicator')!;
            expect(indicator).toHaveAttribute('data-ready', 'true');
            expect(indicator).not.toHaveAttribute('data-animated');

            view.rerender(<Wrapper value="a" tick={1} />);
            view.rerender(<Wrapper value="a" tick={2} />);
            expect(createdObservers).toBe(observersAfterMount);

            view.rerender(<Wrapper value="b" tick={3} />);
            await act(async () => {
                await Promise.resolve();
                for (const cb of activeCallbacks) {
                    cb();
                }
            });

            expect(createdObservers).toBe(observersAfterMount);
            expect(indicator).toHaveAttribute('data-ready', 'true');
            expect(indicator).toHaveAttribute('data-animated', 'true');
        } finally {
            getRectSpy.mockRestore();
            if (originalResizeObserver) {
                Object.defineProperty(globalThis, 'ResizeObserver', originalResizeObserver);
            } else {
                Reflect.deleteProperty(globalThis, 'ResizeObserver');
            }
            if (originalFonts) {
                Object.defineProperty(document, 'fonts', originalFonts);
            } else {
                Reflect.deleteProperty(document, 'fonts');
            }
        }
    });

    it('captures InlineConfirmButton live post-resize dimensions right before confirming', () => {
        let currentWidth = 100;
        const animateCalls: Keyframe[][] = [];
        vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
            if (this.classList.contains('inline-confirm-surface')) {
                return {
                    left: 0,
                    top: 0,
                    width: currentWidth,
                    height: 40,
                    right: currentWidth,
                    bottom: 40,
                    x: 0,
                    y: 0,
                    toJSON: () => ({}),
                };
            }
            return { left: 0, top: 0, width: 0, height: 0, right: 0, bottom: 0, x: 0, y: 0, toJSON: () => ({}) };
        });
        const animateMock = vi.fn((keyframes: Keyframe[]) => {
            animateCalls.push(keyframes);
            return { cancel: vi.fn() } as unknown as Animation;
        });
        Object.defineProperty(HTMLElement.prototype, 'animate', {
            configurable: true,
            value: animateMock,
        });

        try {
            render(
                <InlineConfirmButton
                    label="Xóa"
                    prompt="Chắc chắn?"
                    confirmLabel="Đồng ý"
                    onConfirm={vi.fn()}
                />,
            );
            currentWidth = 220;
            const trigger = screen.getByRole('button', { name: 'Xóa' });
            const origGetRect = HTMLElement.prototype.getBoundingClientRect;
            vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
                if (this.classList.contains('inline-confirm-surface')) {
                    const width = this.querySelector('.inline-confirm-bar') ? 320 : currentWidth;
                    return {
                        left: 0,
                        top: 0,
                        width,
                        height: 40,
                        right: width,
                        bottom: 40,
                        x: 0,
                        y: 0,
                        toJSON: () => ({}),
                    };
                }
                return origGetRect.call(this);
            });
            fireEvent.click(trigger);

            expect(animateCalls.length).toBe(1);
            expect(animateCalls[0][0]).toMatchObject({ width: '220px' });
            expect(animateCalls[0][1]).toMatchObject({ width: '320px' });
        } finally {
            Reflect.deleteProperty(HTMLElement.prototype, 'animate');
        }
    });
});
