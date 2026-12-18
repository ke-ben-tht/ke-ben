import '@testing-library/jest-dom/vitest';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ConfirmMorph } from './ConfirmMorph';
import { CopyButton } from './CopyButton';
import { Disclosure } from './Disclosure';
import { SegmentedControl } from './SegmentedControl';
import { Switch } from './Switch';

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

describe('Arc UI primitives', () => {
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
        } finally {
            if (originalClipboard) {
                Object.defineProperty(navigator, 'clipboard', originalClipboard);
            } else {
                Reflect.deleteProperty(navigator, 'clipboard');
            }
        }
    });

    it('morphs to confirm, dismisses on Escape, and confirms cleanly in ConfirmMorph', () => {
        const onConfirm = vi.fn();
        render(
            <ConfirmMorph
                label="Đăng xuất"
                prompt="Bạn muốn đăng xuất khỏi thiết bị này?"
                confirmLabel="Xác nhận đăng xuất"
                cancelLabel="Hủy"
                onConfirm={onConfirm}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: 'Đăng xuất' }));
        const confirmBtn = screen.getByRole('button', { name: 'Xác nhận đăng xuất' });
        expect(confirmBtn).toBeInTheDocument();

        const escapeEvent = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true, bubbles: true });
        fireEvent(window, escapeEvent);
        expect(escapeEvent.defaultPrevented).toBe(true);
        expect(screen.queryByRole('button', { name: 'Xác nhận đăng xuất' })).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Đăng xuất' }));
        fireEvent.click(screen.getByRole('button', { name: 'Xác nhận đăng xuất' }));
        expect(onConfirm).toHaveBeenCalledTimes(1);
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
});
