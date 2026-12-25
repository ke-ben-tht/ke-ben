import '@testing-library/jest-dom/vitest';
import { StrictMode } from 'react';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError, apiClient } from '../../../shared/api/client';
import { detectDeviceCapabilities } from '../../../shared/device';
import type {
    AITurnResponse,
    FriendEntry,
    FriendMessage,
    FriendMessageReactionResult,
    FriendSSEEvent,
    UserProfile,
} from '../../../shared/types/api';
import { PasscodeSheet } from '../shared/PasscodeSheet';
import { ProfileSheet } from '../profile/ProfileSheet';
import { StudentApp } from '../StudentApp';
import { FriendLookupSheet } from './FriendLookupSheet';
import { FriendsView } from './FriendsView';
import { computeWorkerScanDelay, QRScannerSheet, terminateSharedQRWorker } from './QRScannerSheet';
import {
    buildFriendQRSvgData,
    buildQRCodeMatrix,
    buildQRCodeSvgPath,
    clearQRCodeCache,
    encodeFriendQRPayload,
    parseFriendCodeInput,
    parseFriendQRPayload,
    QR_QUIET_ZONE,
} from './qrUtils';

beforeEach(() => {
    vi.spyOn(window, 'scrollTo').mockImplementation(() => {});
    vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined);
});

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

function getFriendThreadButton(threadList: HTMLElement, displayName: string): HTMLButtonElement {
    const threadButton = within(threadList)
        .getByText(displayName, { selector: '.st-friends-thread-name' })
        .closest('button');
    if (!threadButton) {
        throw new Error(`Expected thread button for ${displayName}`);
    }
    return threadButton;
}

const studentUser: UserProfile = {
    id: 'stu_1',
    username: 'meo_xanh',
    name: 'Minh An',
    role: 'student',
    school_id: 'sch_1',
    school_name: 'THPT Nguyễn Du',
    anon_code: 'HS-SECRET-09',
    friend_code: 'FR-AN2026',
    has_passcode: true,
    prefs: { quick_report_label: 'Cần hỗ trợ' },
    status: 'active',
};

const acceptedFriend: FriendEntry = {
    friendship_id: 'fr_1',
    friend_code: 'FR-LAN88',
    display_name: 'Lan Chi',
    status: 'accepted',
    last_message_body: 'Chào cậu nhé',
    last_message_at: '2026-12-07T06:00:00Z',
    created_at: '2026-12-06T06:00:00Z',
    updated_at: '2026-12-07T06:00:00Z',
};

const initialMessages: FriendMessage[] = [
    {
        id: 'fmsg_1',
        friendship_id: 'fr_1',
        is_mine: false,
        sender_name: 'Lan Chi',
        body: 'Chào cậu nhé',
        created_at: '2026-12-07T06:00:00Z',
    },
];

describe('qrUtils', () => {
    it('encodes and parses keben://friend payloads, raw friend codes, and strict QR scan payloads', () => {
        expect(encodeFriendQRPayload(' fr-an2026 ')).toBe('keben://friend/FR-AN2026');
        expect(parseFriendCodeInput('keben://friend/FR-AB12')).toBe('FR-AB12');
        expect(parseFriendCodeInput('  KEBEN://FRIEND/fr-ab12/  ')).toBe('FR-AB12');
        expect(parseFriendCodeInput('  keben://friend/ fr-ab12 /  ')).toBe('FR-AB12');
        expect(parseFriendCodeInput('  fr-xy99  ')).toBe('FR-XY99');
        expect(parseFriendCodeInput('   ')).toBeNull();
        expect(parseFriendCodeInput('keben://friend/')).toBeNull();
        expect(parseFriendCodeInput('https://example.com/abc')).toBeNull();

        expect(parseFriendQRPayload('keben://friend/CUSTOM_01/')).toBe('CUSTOM_01');
        expect(parseFriendQRPayload('  fr-xy99  ')).toBe('FR-XY99');
        expect(parseFriendQRPayload('2026-12-08')).toBeNull();
        expect(parseFriendQRPayload('SKU_12345')).toBeNull();
        expect(parseFriendQRPayload('FR-12')).toBeNull();

        const firstSvg = buildFriendQRSvgData('fr-an2026');
        const secondSvg = buildFriendQRSvgData(' FR-AN2026 ');
        expect(secondSvg).toBe(firstSvg);
        expect(firstSvg.viewBoxSize).toBeGreaterThan(QR_QUIET_ZONE * 2);
        expect(firstSvg.pathData).toMatch(/^M\d+,\d+h\d+v1h-\d+z/);
        clearQRCodeCache();
        const thirdSvg = buildFriendQRSvgData('fr-an2026');
        expect(thirdSvg).not.toBe(firstSvg);
        expect(thirdSvg).toEqual(firstSvg);

        const matrix = buildQRCodeMatrix('keben://friend/FR-AN2026');
        const pathData = buildQRCodeSvgPath(matrix);
        const reconstructed = Array<boolean>(matrix.size * matrix.size).fill(false);
        const commandMatches = Array.from(pathData.matchAll(/M(\d+),(\d+)h(\d+)v1h-(\d+)z/g));
        let coveredModules = 0;
        for (const match of commandMatches) {
            const colStart = Number(match[1]) - QR_QUIET_ZONE;
            const row = Number(match[2]) - QR_QUIET_ZONE;
            const runLength = Number(match[3]);
            expect(Number(match[4])).toBe(runLength);
            coveredModules += runLength;
            for (let offset = 0; offset < runLength; offset += 1) {
                reconstructed[row * matrix.size + colStart + offset] = true;
            }
        }
        const totalDark = matrix.modules.filter(Boolean).length;
        expect(coveredModules).toBe(totalDark);
        expect(commandMatches.length).toBeLessThan(totalDark);
        expect(reconstructed).toEqual(matrix.modules);
    });
});

describe('Student profile, friend search, QR scanner, and passcode-gated friends chat', () => {
    it('hides IDs under sidebar name, gates ProfileSheet behind passcode, and shows friend_code and QR toggle after unlock', async () => {
        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([]);
        const verifySpy = vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        const writeText = vi.fn().mockResolvedValue(undefined);
        Object.defineProperty(navigator, 'clipboard', {
            configurable: true,
            value: { writeText },
        });

        render(
            <StudentApp
                user={studentUser}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        const sidebar = screen.getByRole('complementary', { name: 'Điều hướng chính' });
        const accountButton = within(sidebar).getByRole('button', { name: 'Minh An' });
        expect(accountButton).toHaveTextContent('Minh An');
        expect(accountButton).not.toHaveTextContent('HS-SECRET-09');
        expect(accountButton).not.toHaveTextContent('FR-AN2026');

        fireEvent.click(accountButton);

        expect(screen.queryByRole('dialog', { name: 'Hồ sơ của bạn' })).not.toBeInTheDocument();
        const passcodeDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(passcodeDialog).getByRole('button', { name: digit }));
        }

        const profileDialog = await screen.findByRole('dialog', { name: 'Hồ sơ của bạn' });
        expect(verifySpy).toHaveBeenCalledWith('1234');
        expect(within(profileDialog).getByTestId('profile-friend-code')).toHaveTextContent('FR-AN2026');
        expect(within(profileDialog).queryByText('HS-SECRET-09')).not.toBeInTheDocument();

        fireEvent.click(within(profileDialog).getByRole('button', { name: 'Sao chép' }));
        await waitFor(() => {
            expect(writeText).toHaveBeenCalledWith('FR-AN2026');
        });
        expect(within(profileDialog).getByRole('button', { name: 'Đã sao chép' })).toBeInTheDocument();

        expect(
            within(profileDialog).queryByRole('img', { name: 'Mã QR kết bạn FR-AN2026' }),
        ).not.toBeInTheDocument();
        fireEvent.click(within(profileDialog).getByRole('button', { name: /Hiện mã QR kết bạn/ }));
        const qrSvg = await within(profileDialog).findByRole('img', {
            name: 'Mã QR kết bạn FR-AN2026',
        });
        expect(qrSvg.tagName.toLowerCase()).toBe('svg');
        expect(qrSvg.querySelector('path')?.getAttribute('d')).toBeTruthy();

        fireEvent.click(within(profileDialog).getByRole('button', { name: /Ẩn mã QR kết bạn/ }));
        expect(
            within(profileDialog).queryByRole('img', { name: 'Mã QR kết bạn FR-AN2026' }),
        ).not.toBeInTheDocument();

        fireEvent.click(within(profileDialog).getByRole('button', { name: /Hiện mã QR kết bạn/ }));
        expect(
            within(profileDialog).getByRole('img', { name: 'Mã QR kết bạn FR-AN2026' }),
        ).toBeInTheDocument();

        fireEvent.click(within(profileDialog).getByRole('button', { name: /Ẩn mã QR kết bạn/ }));
        expect(
            within(profileDialog).queryByRole('img', { name: 'Mã QR kết bạn FR-AN2026' }),
        ).not.toBeInTheDocument();
    });

    it('gates Friend ID lookup behind passcode unlock, displays lookup result, and sends a friend request', async () => {
        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);
        const verifySpy = vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        const lookupSpy = vi.spyOn(apiClient, 'lookupFriend').mockResolvedValue({
            friend_code: 'FR-MINH99',
            display_name: 'Minh Khôi',
            relation: 'none',
        });
        const requestSpy = vi.spyOn(apiClient, 'sendFriendRequest').mockResolvedValue({
            friendship_id: 'fr_new',
            friend_code: 'FR-MINH99',
            display_name: 'Minh Khôi',
            status: 'pending',
            direction: 'outgoing',
            created_at: '2026-12-07T06:10:00Z',
            updated_at: '2026-12-07T06:10:00Z',
        });

        render(
            <StudentApp
                user={studentUser}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        const sidebar = screen.getByRole('complementary', { name: 'Điều hướng chính' });
        const searchInput = within(sidebar).getByLabelText('Tìm ID người dùng');
        fireEvent.change(searchInput, { target: { value: 'keben://friend/fr-minh99' } });
        fireEvent.submit(searchInput.closest('form')!);

        expect(lookupSpy).not.toHaveBeenCalled();
        const passcodeDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(passcodeDialog).getByRole('button', { name: digit }));
        }

        const lookupDialog = await screen.findByRole('dialog', { name: 'Tìm bạn bè' });
        await waitFor(() => {
            expect(verifySpy).toHaveBeenCalledWith('1234');
            expect(lookupSpy).toHaveBeenCalledWith('FR-MINH99', expect.any(AbortSignal));
        });
        expect(within(lookupDialog).getByText('Minh Khôi')).toBeInTheDocument();

        fireEvent.click(within(lookupDialog).getByRole('button', { name: 'Kết bạn' }));
        await waitFor(() => {
            expect(requestSpy).toHaveBeenCalledWith('FR-MINH99');
        });
        expect(within(lookupDialog).getByRole('button', { name: 'Hủy lời mời' })).toBeInTheDocument();
    });

    it('gates Bạn bè behind 4-digit passcode once per session, shares unlock with Cảm xúc history across tab switches, and re-locks on manual lock', async () => {
        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);
        const verifySpy = vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        const listFriendsSpy = vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        const listMessagesSpy = vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });
        const listCheckinsSpy = vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([
            {
                id: 'chk_shared',
                user_id: 'stu_1',
                mood_level: 4,
                note: 'Lịch sử đã mở khóa chung phiên',
                created_at: '2026-12-07T06:00:00Z',
            },
        ]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([]);
        const sendMessageSpy = vi.spyOn(apiClient, 'sendFriendMessage').mockResolvedValue({
            id: 'fmsg_2',
            friendship_id: 'fr_1',
            is_mine: true,
            sender_name: 'Minh An',
            body: 'Mình khỏe, cảm ơn cậu!',
            created_at: '2026-12-07T06:12:00Z',
        });

        render(
            <StudentApp
                user={studentUser}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        expect(listFriendsSpy).not.toHaveBeenCalled();

        const sidebar = screen.getByRole('complementary', { name: 'Điều hướng chính' });
        fireEvent.click(within(sidebar).getByRole('button', { name: 'Bạn bè' }));

        expect(listFriendsSpy).not.toHaveBeenCalled();
        const passcodeDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });

        fireEvent.click(within(passcodeDialog).getByRole('button', { name: '1' }));
        fireEvent.click(within(passcodeDialog).getByRole('button', { name: '2' }));
        fireEvent.click(within(passcodeDialog).getByRole('button', { name: '3' }));
        fireEvent.click(within(passcodeDialog).getByRole('button', { name: '4' }));

        await waitFor(() => {
            expect(verifySpy).toHaveBeenCalledWith('1234');
            expect(listFriendsSpy).toHaveBeenCalledTimes(1);
        });

        expect(await screen.findByRole('heading', { name: 'Lan Chi' })).toBeInTheDocument();
        await waitFor(() => {
            expect(listMessagesSpy).toHaveBeenCalledWith('fr_1', 100, expect.any(AbortSignal));
        });
        expect(screen.getAllByText('Chào cậu nhé').length).toBeGreaterThan(0);

        const composer = screen.getByLabelText('Nhắn tin cho bạn bè');
        fireEvent.change(composer, { target: { value: 'Mình khỏe, cảm ơn cậu!' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));

        await waitFor(() => {
            expect(sendMessageSpy).toHaveBeenCalledWith('fr_1', 'Mình khỏe, cảm ơn cậu!');
        });
        expect(screen.getAllByText('Mình khỏe, cảm ơn cậu!').length).toBeGreaterThan(0);

        fireEvent.click(within(sidebar).getByRole('button', { name: 'Cảm xúc' }));
        await waitFor(() => {
            expect(listCheckinsSpy).toHaveBeenCalledTimes(1);
        });
        expect(await screen.findByText('Lịch sử đã mở khóa chung phiên')).toBeInTheDocument();
        expect(screen.queryByRole('dialog', { name: 'Mã khóa riêng tư' })).not.toBeInTheDocument();

        fireEvent.click(within(sidebar).getByRole('button', { name: 'Báo cáo' }));
        expect(await screen.findByRole('heading', { name: 'Báo cáo' })).toBeInTheDocument();

        fireEvent.click(within(sidebar).getByRole('button', { name: 'Bạn bè' }));
        expect(await screen.findByLabelText('Nhắn tin cho bạn bè')).toBeInTheDocument();
        expect(screen.queryByRole('dialog', { name: 'Mã khóa riêng tư' })).not.toBeInTheDocument();
        expect(verifySpy).toHaveBeenCalledTimes(1);

        fireEvent.click(screen.getByRole('button', { name: 'Khóa' }));
        expect(screen.getByRole('heading', { name: 'Bạn bè đang khóa' })).toBeInTheDocument();
        expect(screen.getByRole('main')).toHaveClass('st-main--centered');
        expect(screen.getByRole('main')).not.toHaveClass('st-main--fullbleed');
        expect(screen.queryByLabelText('Nhắn tin cho bạn bè')).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Mở khóa bằng mã 4 chữ số' }));
        const relockDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        fireEvent.click(within(relockDialog).getByRole('button', { name: '1' }));
        fireEvent.click(within(relockDialog).getByRole('button', { name: '2' }));
        fireEvent.click(within(relockDialog).getByRole('button', { name: '3' }));
        fireEvent.click(within(relockDialog).getByRole('button', { name: '4' }));

        expect(await screen.findByLabelText('Nhắn tin cho bạn bè')).toBeInTheDocument();
        expect(screen.getByRole('main')).toHaveClass('st-main--fullbleed');
        expect(screen.getByRole('main')).not.toHaveClass('st-main--centered');
        expect(verifySpy).toHaveBeenCalledTimes(2);
    });

    it('detects mobile/tablet vs laptop/PC devices for QR scanning support', () => {
        expect(
            detectDeviceCapabilities({
                userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15',
                platform: 'MacIntel',
                maxTouchPoints: 0,
            }),
        ).toEqual({ category: 'desktop', isDesktop: true, supportsQRScanning: false });

        expect(
            detectDeviceCapabilities({
                userAgent: 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36',
                platform: 'Win32',
                maxTouchPoints: 10,
                userAgentDataMobile: false,
                userAgentDataPlatform: 'Windows',
            }),
        ).toEqual({ category: 'desktop', isDesktop: true, supportsQRScanning: false });

        expect(
            detectDeviceCapabilities({
                userAgent: 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36',
                platform: 'Linux x86_64',
                maxTouchPoints: 0,
            }),
        ).toEqual({ category: 'desktop', isDesktop: true, supportsQRScanning: false });

        expect(
            detectDeviceCapabilities({
                userAgent: 'Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15',
                platform: 'iPhone',
                maxTouchPoints: 5,
            }),
        ).toEqual({ category: 'mobile', isDesktop: false, supportsQRScanning: true });

        expect(
            detectDeviceCapabilities({
                userAgent: 'Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 Mobile Safari/537.36',
                userAgentDataMobile: true,
                userAgentDataPlatform: 'Android',
            }),
        ).toEqual({ category: 'mobile', isDesktop: false, supportsQRScanning: true });

        expect(
            detectDeviceCapabilities({
                userAgent: 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15',
                platform: 'MacIntel',
                maxTouchPoints: 5,
            }),
        ).toEqual({ category: 'tablet', isDesktop: false, supportsQRScanning: true });

        expect(
            detectDeviceCapabilities({
                userAgent: 'Mozilla/5.0 (Linux; Android 14; SM-X910) AppleWebKit/537.36 Safari/537.36',
                userAgentDataMobile: false,
                userAgentDataPlatform: 'Android',
            }),
        ).toEqual({ category: 'tablet', isDesktop: false, supportsQRScanning: true });
    });

    it('disables QR scanning on laptop/PC and switches QR shortcuts to showing own QR code', async () => {
        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);
        const getUserMedia = vi.fn();
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: { getUserMedia },
        });

        const onShowMyQR = vi.fn();
        const { unmount } = render(
            <QRScannerSheet
                canScanQR={false}
                onClose={vi.fn()}
                onDetectedCode={vi.fn()}
                onShowMyQR={onShowMyQR}
            />,
        );

        expect(screen.getByText('Không hỗ trợ quét QR trên máy tính')).toBeInTheDocument();
        expect(getUserMedia).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole('button', { name: 'Hiện mã QR của tôi' }));
        expect(onShowMyQR).toHaveBeenCalledTimes(1);
        unmount();

        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([]);
        const verifySpy = vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        render(
            <StudentApp
                user={studentUser}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        const sidebar = screen.getByRole('complementary', { name: 'Điều hướng chính' });
        expect(within(sidebar).queryByRole('button', { name: 'Quét mã QR' })).not.toBeInTheDocument();
        fireEvent.click(within(sidebar).getByRole('button', { name: 'Hiện mã QR của tôi' }));

        expect(screen.queryByRole('dialog', { name: 'Hồ sơ của bạn' })).not.toBeInTheDocument();
        const passcodeDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(passcodeDialog).getByRole('button', { name: digit }));
        }

        const profileDialog = await screen.findByRole('dialog', { name: 'Hồ sơ của bạn' });
        expect(verifySpy).toHaveBeenCalledWith('1234');
        expect(
            await within(profileDialog).findByRole('img', { name: 'Mã QR kết bạn FR-AN2026' }),
        ).toBeInTheDocument();
        expect(
            within(profileDialog).queryByRole('button', { name: 'Quét mã QR bạn bè' }),
        ).not.toBeInTheDocument();
    });

    it('stops all camera tracks when QRScannerSheet closes', async () => {
        const stopTrack = vi.fn();
        const fakeStream = {
            getTracks: () => [{ stop: stopTrack }],
        } as unknown as MediaStream;
        const getUserMedia = vi.fn().mockResolvedValue(fakeStream);
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: { getUserMedia },
        });

        const onClose = vi.fn();
        const { unmount } = render(
            <QRScannerSheet canScanQR onClose={onClose} onDetectedCode={vi.fn()} />,
        );

        await waitFor(() => {
            expect(getUserMedia).toHaveBeenCalledTimes(1);
        });

        unmount();
        expect(stopTrack).toHaveBeenCalledTimes(1);
    });

    it('submits passcode once under StrictMode and ignores late resolve after close', async () => {
        let resolveVerify!: (value: { valid: boolean }) => void;
        const verifySpy = vi.spyOn(apiClient, 'verifyPasscode').mockImplementation(
            () =>
                new Promise<{ valid: boolean }>((resolve) => {
                    resolveVerify = resolve;
                }),
        );
        const onUnlocked = vi.fn();
        const onClose = vi.fn();

        render(
            <StrictMode>
                <PasscodeSheet mode="unlock" onClose={onClose} onUnlocked={onUnlocked} />
            </StrictMode>,
        );

        const dialog = screen.getByRole('dialog');
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(dialog).getByRole('button', { name: digit }));
        }

        await waitFor(() => {
            expect(verifySpy).toHaveBeenCalledTimes(1);
        });

        fireEvent.click(within(dialog).getByRole('button', { name: 'Hủy' }));
        expect(onClose).toHaveBeenCalledTimes(1);

        resolveVerify({ valid: true });
        await new Promise((resolve) => setTimeout(resolve, 20));
        expect(onUnlocked).not.toHaveBeenCalled();
    });

    it('separates a same-sender run after 30 minutes and keeps only two message action buttons', async () => {
        vi.spyOn(apiClient, 'getToken').mockReturnValue(null);
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        const messages: FriendMessage[] = [
            initialMessages[0],
            { ...initialMessages[0], id: 'fmsg_2', body: 'Cùng nhóm tin', created_at: '2026-12-07T06:29:00Z' },
            { ...initialMessages[0], id: 'fmsg_3', body: 'Nhóm tin mới', created_at: '2026-12-07T06:59:00Z' },
        ];
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({ friendship: acceptedFriend, messages });

        render(<FriendsView
            user={studentUser}
            initialFriendId="fr_1"
            refreshNonce={0}
            onLock={vi.fn()}
            onOpenProfile={vi.fn()}
            onOpenScanner={vi.fn()}
            onSearchCode={vi.fn()}
        />);

        const log = await screen.findByRole('log');
        const newSegment = (await within(log).findByText('Nhóm tin mới')).closest('.st-friends-message');
        expect(within(log).getByText('Cùng nhóm tin').closest('.st-friends-message')).toHaveClass('is-grouped');
        expect(newSegment).not.toHaveClass('is-grouped');
        expect(Array.from(log.querySelectorAll('time.st-friends-chat-time'), (marker) => marker.getAttribute('datetime')))
            .toEqual([messages[0].created_at, messages[2].created_at]);
        expect(within(log).getAllByRole('button')).toHaveLength(6);
        expect(within(log).getAllByRole('button', { name: 'Thả biểu cảm' })).toHaveLength(3);
        expect(within(log).getAllByRole('button', { name: 'Tùy chọn tin nhắn' })).toHaveLength(3);
    });

    it('quotes a selected friend message and hides the quote when the original is recalled', async () => {
        vi.spyOn(apiClient, 'getToken').mockReturnValue('test-token');
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });
        vi.spyOn(apiClient, 'sendFriendTyping').mockResolvedValue(undefined);
        const original = initialMessages[0];
        const reply: FriendMessage = {
            id: 'fmsg_reply',
            friendship_id: original.friendship_id,
            is_mine: true,
            sender_name: 'Minh An',
            body: 'Hẹn gặp cậu nhé',
            created_at: '2026-12-07T06:20:00Z',
            reply_to: { message_id: original.id, sender_name: original.sender_name, body: original.body },
        };
        const sendSpy = vi.spyOn(apiClient, 'sendFriendMessage').mockResolvedValue(reply);
        let streamController: ReadableStreamDefaultController<Uint8Array> | undefined;
        vi.spyOn(globalThis, 'fetch').mockResolvedValue(new Response(new ReadableStream({
            start(controller) {
                streamController = controller;
            },
        }), { headers: { 'Content-Type': 'text/event-stream' } }));

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );
        const log = await screen.findByRole('log', { name: 'Trò chuyện với Lan Chi' });
        const composer = screen.getByRole('textbox', { name: 'Nhắn tin cho bạn bè' });
        const messageOptions = within(log).getByRole('button', { name: 'Tùy chọn tin nhắn' });
        expect(within(log).queryByRole('button', { name: 'Trả lời tin nhắn' })).not.toBeInTheDocument();
        fireEvent.click(messageOptions);
        const replyButton = within(log).getByRole('button', { name: 'Trả lời tin nhắn' });
        expect(replyButton).toHaveFocus();
        fireEvent.keyDown(replyButton, { key: 'Escape' });
        expect(messageOptions).toHaveFocus();
        expect(within(log).queryByRole('button', { name: 'Trả lời tin nhắn' })).not.toBeInTheDocument();
        fireEvent.click(messageOptions);
        fireEvent.click(within(log).getByRole('button', { name: 'Trả lời tin nhắn' }));
        expect(composer).toHaveFocus();
        expect(screen.getByText('Đang trả lời Lan Chi')).toBeInTheDocument();
        fireEvent.change(composer, { target: { value: reply.body } });
        fireEvent.click(screen.getByRole('button', { name: 'Bỏ trả lời' }));
        expect(composer).toHaveValue(reply.body);

        fireEvent.click(messageOptions);
        fireEvent.click(within(log).getByRole('button', { name: 'Trả lời tin nhắn' }));
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));
        await waitFor(() => {
            expect(sendSpy).toHaveBeenCalledWith(original.friendship_id, reply.body, original.id);
            expect(within(log).getByText(original.body, { selector: '.st-friends-reply-quote > span' })).toBeInTheDocument();
        });
        expect(screen.queryByRole('button', { name: 'Bỏ trả lời' })).not.toBeInTheDocument();

        const publish = async (event: string, payload: object) => {
            await act(async () => {
                streamController?.enqueue(new TextEncoder().encode(`event: ${event}\ndata: ${JSON.stringify(payload)}\n\n`));
            });
        };
        await publish('friend_message', {
            friendship_id: original.friendship_id,
            message: { ...reply, id: 'fmsg_peer_reply', is_mine: false, sender_name: 'Lan Chi', body: 'Mình cũng đến' },
        });
        expect(await within(log).findByText('Mình cũng đến')).toBeInTheDocument();
        expect(within(log).getAllByText(original.body, { selector: '.st-friends-reply-quote > span' })).toHaveLength(2);

        await publish('friend_message_recalled', {
            friendship_id: original.friendship_id,
            message_id: original.id,
            recalled_at: '2026-12-07T06:21:00Z',
        });
        await waitFor(() => {
            expect(within(log).getAllByText('Tin nhắn đã được thu hồi', { selector: '.st-friends-reply-quote > span' })).toHaveLength(2);
        });
        expect(within(log).queryByText(original.body)).not.toBeInTheDocument();
    });

    it('counts down a send cooldown and resumes queued messages in order without reloading', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });
        let rejectSend!: (error: ApiError) => void;
        let sentCount = 0;
        const onLock = vi.fn();
        const sendSpy = vi
            .spyOn(apiClient, 'sendFriendMessage')
            .mockImplementationOnce(() => new Promise((_, reject) => {
                rejectSend = reject;
            }))
            .mockImplementation(async (friendshipId, body) => ({
                id: `fmsg_cooldown_${++sentCount}`,
                friendship_id: friendshipId,
                is_mine: true,
                sender_name: 'Minh An',
                body,
                created_at: new Date().toISOString(),
            }));
        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={onLock}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );
        await screen.findByRole('log', { name: 'Trò chuyện với Lan Chi' });
        const composer = screen.getByRole('textbox', { name: 'Nhắn tin cho bạn bè' });
        const sendButton = screen.getByRole('button', { name: 'Gửi tin nhắn' });

        vi.useFakeTimers();
        try {
            fireEvent.change(composer, { target: { value: 'Tin đầu tiên' } });
            fireEvent.click(sendButton);
            fireEvent.change(composer, { target: { value: 'Tin thứ hai' } });
            fireEvent.click(sendButton);

            await act(async () => {
                rejectSend(new ApiError(429, 'rate_limited', 'Chờ 2 giây.', 'sending too fast', 2));
            });
            fireEvent.change(composer, { target: { value: 'Bản nháp' } });
            expect(screen.getByText('Tin nhắn sẽ tự gửi sau 2 giây.')).toBeInTheDocument();
            expect(sendButton).toBeDisabled();

            await act(async () => {
                await vi.advanceTimersByTimeAsync(1000);
            });
            expect(screen.getByText('Tin nhắn sẽ tự gửi sau 1 giây.')).toBeInTheDocument();
            expect(sendSpy).toHaveBeenCalledTimes(1);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(1000);
            });
            expect(sendSpy.mock.calls.map(([, body]) => body)).toEqual([
                'Tin đầu tiên',
                'Tin đầu tiên',
                'Tin thứ hai',
            ]);
            expect(screen.queryByText(/Tin nhắn sẽ tự gửi sau/)).not.toBeInTheDocument();
            expect(composer).toHaveValue('Bản nháp');
            expect(sendButton).toBeEnabled();

            sendSpy.mockRejectedValueOnce(new ApiError(429, 'rate_limited', 'Chờ 1 giây.', 'sending too fast', 1));
            await act(async () => {
                fireEvent.click(sendButton);
            });
            expect(screen.getByText('Tin nhắn sẽ tự gửi sau 1 giây.')).toBeInTheDocument();
            fireEvent.click(screen.getByRole('button', { name: 'Khóa nhanh' }));

            await act(async () => {
                await vi.advanceTimersByTimeAsync(1000);
            });
            expect(onLock).toHaveBeenCalledOnce();
            expect(sendSpy).toHaveBeenCalledTimes(4);
        } finally {
            vi.useRealTimers();
        }
    });

    it('renders greeting starters on empty chat, recovers failed sends via retry, and opens friend profile sheet to unfriend', async () => {
        const emptyFriend: FriendEntry = {
            ...acceptedFriend,
            last_message_body: undefined,
            last_message_at: undefined,
        };
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([emptyFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: emptyFriend,
            messages: [],
        });
        const sendSpy = vi
            .spyOn(apiClient, 'sendFriendMessage')
            .mockRejectedValueOnce(new ApiError(503, 'server', 'Không gửi được lúc này.'))
            .mockResolvedValueOnce({
                id: 'fmsg_retry',
                friendship_id: 'fr_1',
                is_mine: true,
                sender_name: 'Minh An',
                body: 'Chào cậu!',
                created_at: '2026-12-07T06:20:00Z',
            });
        const deleteSpy = vi.spyOn(apiClient, 'deleteFriendship').mockResolvedValue({ status: 'removed' });

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        const starterButton = await screen.findByRole('button', { name: 'Chào cậu!' });
        fireEvent.click(starterButton);

        expect(await screen.findByText('Không gửi được lúc này.')).toBeInTheDocument();
        expect(screen.getByText('Chào cậu!')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Gửi lại' }));
        await waitFor(() => {
            expect(sendSpy).toHaveBeenCalledTimes(2);
        });
        expect(screen.queryByText('Không gửi được lúc này.')).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Thông tin bạn bè' }));
        const infoDialog = await screen.findByRole('dialog', { name: 'Thông tin bạn bè' });
        expect(within(infoDialog).getByText('FR-LAN88')).toBeInTheDocument();

        fireEvent.click(within(infoDialog).getByRole('button', { name: /Hủy kết bạn/ }));
        const confirmGroup = within(infoDialog).getByRole('group', { name: 'Xác nhận hủy kết bạn' });
        fireEvent.click(within(confirmGroup).getByRole('button', { name: 'Hủy kết bạn' }));

        await waitFor(() => {
            expect(deleteSpy).toHaveBeenCalledWith('fr_1');
        });
        expect(screen.queryByRole('dialog', { name: 'Thông tin bạn bè' })).not.toBeInTheDocument();
        expect(await screen.findByLabelText('Soạn tin nhắn')).toBeInTheDocument();
    });

    it('embeds AI Companion inside Bạn bè, opens AI chat directly on select and from Cảm xúc, and stops polling on 404', async () => {
        const companionUser: UserProfile = {
            ...studentUser,
            prefs: { quick_report_label: 'Cần hỗ trợ', ai_nickname: 'Mây' },
        };
        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        vi.spyOn(apiClient, 'listMoodCheckins').mockResolvedValue([]);
        vi.spyOn(apiClient, 'listWHO5').mockResolvedValue([]);
        vi.spyOn(apiClient, 'createMoodCheckin').mockResolvedValue({
            checkin: {
                id: 'chk_1',
                user_id: 'stu_1',
                mood_level: 2,
                created_at: '2026-12-07T06:00:00Z',
            },
            suggest_support: true,
        });
        const listFriendsSpy = vi
            .spyOn(apiClient, 'listFriends')
            .mockResolvedValue([acceptedFriend]);
        const listMessagesSpy = vi
            .spyOn(apiClient, 'listFriendMessages')
            .mockRejectedValueOnce(new ApiError(404, 'not_found', 'Not found'));
        const aiTurnResponse: AITurnResponse = {
            session_id: 'sess_ai_1',
            reply: 'Mình luôn ở đây lắng nghe bạn.',
            level: 'green',
            flow: 'auto',
            turn: 1,
            max_turns: 12,
            turn_limit_reached: false,
            suggest_counselor: false,
            create_red_case: false,
        };
        const aiTurnSpy = vi.spyOn(apiClient, 'aiTurn').mockResolvedValue(aiTurnResponse);

        render(
            <StudentApp
                user={companionUser}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        const sidebar = screen.getByRole('complementary', { name: 'Điều hướng chính' });
        expect(within(sidebar).queryByRole('button', { name: 'Trợ lý AI' })).not.toBeInTheDocument();

        fireEvent.click(within(sidebar).getByRole('button', { name: 'Cảm xúc' }));
        fireEvent.click(await screen.findByRole('button', { name: 'Không vui, mức 2 trên 5' }));
        fireEvent.click(screen.getByRole('button', { name: 'Lưu cảm xúc' }));
        fireEvent.click(await screen.findByRole('button', { name: 'Mở trợ lý AI' }));

        const passcodeDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(passcodeDialog).getByRole('button', { name: digit }));
        }

        const aiComposer = await screen.findByRole('textbox', { name: 'Soạn tin nhắn' });
        expect(screen.getByRole('heading', { name: 'Mây' })).toBeInTheDocument();
        expect(listMessagesSpy).not.toHaveBeenCalled();

        fireEvent.change(aiComposer, { target: { value: 'Xin chào Mây' } });
        fireEvent.keyDown(aiComposer, { key: 'Enter' });

        await waitFor(() => {
            expect(aiTurnSpy).toHaveBeenCalledTimes(1);
        });
        expect(await screen.findByText('Mình luôn ở đây lắng nghe bạn.')).toBeInTheDocument();

        const friendRow = await screen.findByRole('button', { name: /Lan Chi/ });
        const listFriendsCallsBefore404 = listFriendsSpy.mock.calls.length;
        fireEvent.click(friendRow);

        expect(await screen.findByText('Kết nối bạn bè này không còn tồn tại.')).toBeInTheDocument();
        await waitFor(() => {
            expect(listFriendsSpy.mock.calls.length).toBeGreaterThan(listFriendsCallsBefore404);
        });

        fireEvent.click(screen.getByRole('button', { name: /Mây/ }));
        expect(await screen.findByRole('textbox', { name: 'Soạn tin nhắn' })).toBeInTheDocument();
    });

    it('backs off unchanged FriendsView polls from 4s to 8s to 15s to 30s and resets on focus', async () => {
        vi.useFakeTimers();
        const listFriendsSpy = vi
            .spyOn(apiClient, 'listFriends')
            .mockImplementation(async () => [{ ...acceptedFriend }]);
        const listMessagesSpy = vi
            .spyOn(apiClient, 'listFriendMessages')
            .mockImplementation(async () => ({
                friendship: { ...acceptedFriend },
                messages: [...initialMessages],
            }));

        try {
            render(
                <FriendsView
                    user={studentUser}
                    initialFriendId="fr_1"
                    refreshNonce={0}
                    onLock={vi.fn()}
                    onOpenProfile={vi.fn()}
                    onOpenScanner={vi.fn()}
                    onSearchCode={vi.fn()}
                />,
            );

            await act(async () => {
                await Promise.resolve();
                await Promise.resolve();
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(1);
            expect(listMessagesSpy).toHaveBeenCalledTimes(1);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(4_000);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(2);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(4_000);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(2);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(4_000);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(3);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(14_999);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(3);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(1);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(4);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(29_999);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(4);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(1);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(5);

            act(() => {
                window.dispatchEvent(new Event('focus'));
            });
            await act(async () => {
                await vi.advanceTimersByTimeAsync(4_000);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(6);
        } finally {
            vi.useRealTimers();
        }
    });

    it('pauses QRScannerSheet scanning while document is hidden and resumes when visible', async () => {
        vi.useFakeTimers();
        const stopTrack = vi.fn();
        const fakeStream = {
            getTracks: () => [{ stop: stopTrack }],
        } as unknown as MediaStream;
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: { getUserMedia: vi.fn().mockResolvedValue(fakeStream) },
        });
        const detectSpy = vi.fn().mockResolvedValue([]);
        class FakeBarcodeDetector {
            detect = detectSpy;
        }
        const originalBarcodeDetector = (window as unknown as { BarcodeDetector?: unknown })
            .BarcodeDetector;
        Object.defineProperty(window, 'BarcodeDetector', {
            configurable: true,
            writable: true,
            value: FakeBarcodeDetector,
        });
        const originalHidden = Object.getOwnPropertyDescriptor(document, 'hidden');
        let isHidden = false;
        Object.defineProperty(document, 'hidden', {
            configurable: true,
            get: () => isHidden,
        });

        try {
            render(<QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={vi.fn()} />);
            const video = document.querySelector('video')!;
            Object.defineProperty(video, 'readyState', { configurable: true, value: 4 });
            Object.defineProperty(video, 'videoWidth', { configurable: true, value: 640 });
            Object.defineProperty(video, 'videoHeight', { configurable: true, value: 480 });

            await act(async () => {
                await Promise.resolve();
                await Promise.resolve();
                await vi.advanceTimersByTimeAsync(200);
            });
            const scansBeforeHide = detectSpy.mock.calls.length;
            expect(scansBeforeHide).toBeGreaterThanOrEqual(1);

            isHidden = true;
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
            });
            await act(async () => {
                await vi.advanceTimersByTimeAsync(1_000);
            });
            expect(detectSpy.mock.calls.length).toBe(scansBeforeHide);

            isHidden = false;
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
            });
            await act(async () => {
                await vi.advanceTimersByTimeAsync(250);
            });
            expect(detectSpy.mock.calls.length).toBeGreaterThan(scansBeforeHide);
        } finally {
            vi.useRealTimers();
            if (originalHidden) {
                Object.defineProperty(document, 'hidden', originalHidden);
            } else {
                Reflect.deleteProperty(document, 'hidden');
            }
            if (originalBarcodeDetector === undefined) {
                Reflect.deleteProperty(window, 'BarcodeDetector');
            } else {
                Object.defineProperty(window, 'BarcodeDetector', {
                    configurable: true,
                    writable: true,
                    value: originalBarcodeDetector,
                });
            }
        }
    });

    it('scans first frame immediately on play, prioritizes valid friend QR among multiple barcodes, and falls back camera constraints with continuous focus', async () => {
        const stopTrack = vi.fn();
        const applyConstraints = vi.fn().mockResolvedValue(undefined);
        const fakeTrack = {
            stop: stopTrack,
            getCapabilities: () => ({ focusMode: ['manual', 'continuous'] }),
            applyConstraints,
        };
        const fakeStream = {
            getTracks: () => [fakeTrack],
            getVideoTracks: () => [fakeTrack],
        } as unknown as MediaStream;
        const overconstrained = new Error('Overconstrained');
        overconstrained.name = 'OverconstrainedError';
        const getUserMedia = vi
            .fn()
            .mockRejectedValueOnce(overconstrained)
            .mockResolvedValueOnce(fakeStream);
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: { getUserMedia },
        });

        const detectSpy = vi.fn().mockResolvedValue([
            { rawValue: 'https://example.com/not-keben' },
            { rawValue: 'keben://friend/FR-FAST99' },
        ]);
        class FakeBarcodeDetector {
            detect = detectSpy;
        }
        const originalBarcodeDetector = (window as unknown as { BarcodeDetector?: unknown })
            .BarcodeDetector;
        Object.defineProperty(window, 'BarcodeDetector', {
            configurable: true,
            writable: true,
            value: FakeBarcodeDetector,
        });

        const onDetectedCode = vi.fn();
        try {
            render(<QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={onDetectedCode} />);
            const video = document.querySelector('video')!;
            Object.defineProperty(video, 'readyState', { configurable: true, value: 4 });
            Object.defineProperty(video, 'videoWidth', { configurable: true, value: 1280 });
            Object.defineProperty(video, 'videoHeight', { configurable: true, value: 720 });

            await waitFor(() => {
                expect(onDetectedCode).toHaveBeenCalledWith('FR-FAST99');
            });

            expect(getUserMedia).toHaveBeenCalledTimes(2);
            expect(getUserMedia).toHaveBeenNthCalledWith(1, {
                video: {
                    facingMode: { ideal: 'environment' },
                    width: { ideal: 960 },
                    height: { ideal: 540 },
                    frameRate: { ideal: 24 },
                },
                audio: false,
            });
            expect(getUserMedia).toHaveBeenNthCalledWith(2, {
                video: { facingMode: 'environment' },
                audio: false,
            });
            expect(applyConstraints).toHaveBeenCalledWith({
                advanced: [{ focusMode: 'continuous' }],
            });
            expect(detectSpy).toHaveBeenCalledTimes(1);
        } finally {
            if (originalBarcodeDetector === undefined) {
                Reflect.deleteProperty(window, 'BarcodeDetector');
            } else {
                Object.defineProperty(window, 'BarcodeDetector', {
                    configurable: true,
                    writable: true,
                    value: originalBarcodeDetector,
                });
            }
        }
    });

    it('pre-warms reusable QR worker at 55ms cadence with 640px 1/4 full-frame and 1/8 onlyInvert, plus idle termination', async () => {
        vi.useFakeTimers();
        const stopTrack = vi.fn();
        const fakeStream = {
            getTracks: () => [{ stop: stopTrack }],
        } as unknown as MediaStream;
        let resolveStream!: (stream: MediaStream) => void;
        const getUserMedia = vi.fn(
            () =>
                new Promise<MediaStream>((resolve) => {
                    resolveStream = resolve;
                }),
        );
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: { getUserMedia },
        });

        const workerMessages: Array<Record<string, unknown>> = [];
        const terminateSpy = vi.fn();
        let workerConstructCount = 0;
        let messageListener: ((event: MessageEvent) => void) | null = null;
        class FakeWorker {
            constructor() {
                workerConstructCount += 1;
            }
            addEventListener(type: string, listener: (event: MessageEvent) => void) {
                if (type === 'message') {
                    messageListener = listener;
                }
            }
            postMessage(data: Record<string, unknown>) {
                workerMessages.push(data);
                if (data.type === 'decode') {
                    queueMicrotask(() => {
                        messageListener?.({
                            data: { type: 'result', id: data.id, data: null },
                        } as MessageEvent);
                    });
                }
            }
            terminate = terminateSpy;
        }

        const originalWorker = (globalThis as unknown as { Worker?: unknown }).Worker;
        const originalBarcodeDetector = (window as unknown as { BarcodeDetector?: unknown })
            .BarcodeDetector;
        Object.defineProperty(globalThis, 'Worker', {
            configurable: true,
            writable: true,
            value: FakeWorker,
        });
        Reflect.deleteProperty(window, 'BarcodeDetector');

        const drawImageSpy = vi.fn();
        const getContextSpy = vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(
            function (this: HTMLCanvasElement) {
                return {
                    drawImage: drawImageSpy,
                    getImageData: (_x: number, _y: number, width: number, height: number) => ({
                        data: new Uint8ClampedArray(width * height * 4),
                        width,
                        height,
                    }),
                } as unknown as CanvasRenderingContext2D;
            },
        );

        try {
            const firstMount = render(
                <QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={vi.fn()} />,
            );
            expect(workerMessages).toEqual([{ type: 'warmup' }]);
            expect(workerConstructCount).toBe(1);

            const video = document.querySelector('video')!;
            Object.defineProperty(video, 'readyState', { configurable: true, value: 4 });
            Object.defineProperty(video, 'videoWidth', { configurable: true, value: 1280 });
            Object.defineProperty(video, 'videoHeight', { configurable: true, value: 720 });

            await act(async () => {
                resolveStream(fakeStream);
                await Promise.resolve();
                await Promise.resolve();
                await Promise.resolve();
            });

            for (let step = 0; step < 7; step += 1) {
                await act(async () => {
                    await vi.advanceTimersByTimeAsync(55);
                });
            }

            const decodeMessages = workerMessages.filter((entry) => entry.type === 'decode');
            expect(decodeMessages.length).toBeGreaterThanOrEqual(8);
            expect(decodeMessages[0]).toMatchObject({
                width: 320,
                height: 320,
                inversionAttempts: 'dontInvert',
            });
            expect(decodeMessages[1]).toMatchObject({
                width: 320,
                height: 320,
                inversionAttempts: 'dontInvert',
            });
            expect(decodeMessages[2]).toMatchObject({
                width: 320,
                height: 320,
                inversionAttempts: 'dontInvert',
            });
            expect(decodeMessages[3]).toMatchObject({
                width: 640,
                height: 360,
                inversionAttempts: 'dontInvert',
            });
            expect(decodeMessages[7]).toMatchObject({
                width: 640,
                height: 360,
                inversionAttempts: 'onlyInvert',
            });

            firstMount.unmount();
            expect(terminateSpy).not.toHaveBeenCalled();

            const secondMount = render(
                <QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={vi.fn()} />,
            );
            expect(workerConstructCount).toBe(1);
            secondMount.unmount();

            await act(async () => {
                await vi.advanceTimersByTimeAsync(60_000);
            });
            expect(terminateSpy).toHaveBeenCalledTimes(1);
        } finally {
            vi.useRealTimers();
            getContextSpy.mockRestore();
            if (originalWorker === undefined) {
                Reflect.deleteProperty(globalThis, 'Worker');
            } else {
                Object.defineProperty(globalThis, 'Worker', {
                    configurable: true,
                    writable: true,
                    value: originalWorker,
                });
            }
            if (originalBarcodeDetector !== undefined) {
                Object.defineProperty(window, 'BarcodeDetector', {
                    configurable: true,
                    writable: true,
                    value: originalBarcodeDetector,
                });
            }
        }
    });

    it('decodes uploaded QR image via createImageBitmap and native BarcodeDetector first and closes the bitmap', async () => {
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: undefined,
        });
        const closeBitmap = vi.fn();
        const fakeBitmap = { width: 1000, height: 1000, close: closeBitmap } as unknown as ImageBitmap;
        const createImageBitmapSpy = vi.fn().mockResolvedValue(fakeBitmap);
        const originalCreateImageBitmap = (
            globalThis as unknown as { createImageBitmap?: unknown }
        ).createImageBitmap;
        Object.defineProperty(globalThis, 'createImageBitmap', {
            configurable: true,
            writable: true,
            value: createImageBitmapSpy,
        });

        const detectSpy = vi.fn().mockResolvedValue([{ rawValue: 'keben://friend/FR-IMG88' }]);
        class FakeBarcodeDetector {
            detect = detectSpy;
        }
        const originalBarcodeDetector = (window as unknown as { BarcodeDetector?: unknown })
            .BarcodeDetector;
        Object.defineProperty(window, 'BarcodeDetector', {
            configurable: true,
            writable: true,
            value: FakeBarcodeDetector,
        });

        const onDetectedCode = vi.fn();
        try {
            render(<QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={onDetectedCode} />);
            const fileInput = screen.getByLabelText('Chọn ảnh chứa mã QR');
            const file = new File(['img'], 'qr.png', { type: 'image/png' });
            fireEvent.change(fileInput, { target: { files: [file] } });

            await waitFor(() => {
                expect(onDetectedCode).toHaveBeenCalledWith('FR-IMG88');
            });
            expect(createImageBitmapSpy).toHaveBeenCalledWith(file);
            expect(detectSpy).toHaveBeenCalledWith(fakeBitmap);
            expect(closeBitmap).toHaveBeenCalledTimes(1);
        } finally {
            if (originalCreateImageBitmap === undefined) {
                Reflect.deleteProperty(globalThis, 'createImageBitmap');
            } else {
                Object.defineProperty(globalThis, 'createImageBitmap', {
                    configurable: true,
                    writable: true,
                    value: originalCreateImageBitmap,
                });
            }
            if (originalBarcodeDetector === undefined) {
                Reflect.deleteProperty(window, 'BarcodeDetector');
            } else {
                Object.defineProperty(window, 'BarcodeDetector', {
                    configurable: true,
                    writable: true,
                    value: originalBarcodeDetector,
                });
            }
        }
    });

    it('preserves pending and failed outgoing messages per friend when switching threads mid-send', async () => {
        const secondFriend: FriendEntry = {
            friendship_id: 'fr_2',
            friend_code: 'FR-NAM22',
            display_name: 'Nam Phong',
            status: 'accepted',
            created_at: '2026-12-06T06:00:00Z',
            updated_at: '2026-12-06T06:00:00Z',
        };
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend, secondFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockImplementation(async (friendshipId) => ({
            friendship: friendshipId === 'fr_1' ? acceptedFriend : secondFriend,
            messages: friendshipId === 'fr_1' ? initialMessages : [],
        }));

        let rejectFirstSend!: (error: unknown) => void;
        vi.spyOn(apiClient, 'sendFriendMessage').mockImplementationOnce(
            () =>
                new Promise<FriendMessage>((_resolve, reject) => {
                    rejectFirstSend = reject;
                }),
        );

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        const composer = await screen.findByLabelText('Nhắn tin cho bạn bè');
        fireEvent.change(composer, { target: { value: 'Tin nhắn gửi giữa chừng' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));
        expect(screen.getByText('Tin nhắn gửi giữa chừng')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: /Nam Phong/ }));
        expect(await screen.findByRole('heading', { name: 'Nam Phong' })).toBeInTheDocument();
        expect(screen.queryByText('Tin nhắn gửi giữa chừng')).not.toBeInTheDocument();

        act(() => {
            rejectFirstSend(new ApiError(503, 'server', 'Mất kết nối tạm thời.'));
        });
        await act(async () => {
            await Promise.resolve();
        });
        expect(screen.queryByText('Mất kết nối tạm thời.')).not.toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: /Lan Chi/ }));
        expect(await screen.findByText('Mất kết nối tạm thời.')).toBeInTheDocument();
        expect(screen.getByText('Tin nhắn gửi giữa chừng')).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Gửi lại' })).toBeInTheDocument();
    });

    it('preserves AI Companion transcript and Red crisis state across friend and tab switches, and clears on passcode lock', async () => {
        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });
        vi.spyOn(apiClient, 'aiTurn').mockResolvedValue({
            session_id: 'sess_red',
            reply: 'Bạn không một mình.',
            level: 'red',
            flow: 'auto',
            turn: 1,
            max_turns: 12,
            turn_limit_reached: false,
            suggest_counselor: true,
            create_red_case: true,
            hotline: '111',
        });

        render(
            <StudentApp
                user={studentUser}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        const sidebar = screen.getByRole('complementary', { name: 'Điều hướng chính' });
        fireEvent.click(within(sidebar).getByRole('button', { name: 'Bạn bè' }));
        const passcodeDialog = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(passcodeDialog).getByRole('button', { name: digit }));
        }

        fireEvent.click(await screen.findByRole('button', { name: /Bạn đồng hành/ }));
        const aiComposer = await screen.findByRole('textbox', { name: 'Soạn tin nhắn' });
        fireEvent.change(aiComposer, { target: { value: 'Mình cần giúp khẩn' } });
        fireEvent.keyDown(aiComposer, { key: 'Enter' });

        expect(await screen.findByRole('heading', { name: 'Cần hỗ trợ ngay' })).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: /Lan Chi/ }));
        expect(await screen.findByRole('heading', { name: 'Lan Chi' })).toBeInTheDocument();

        fireEvent.click(within(sidebar).getByRole('button', { name: 'Báo cáo' }));
        expect(await screen.findByRole('heading', { name: 'Báo cáo' })).toBeInTheDocument();

        fireEvent.click(within(sidebar).getByRole('button', { name: 'Bạn bè' }));
        fireEvent.click(await screen.findByRole('button', { name: /Bạn đồng hành/ }));
        expect(await screen.findByRole('heading', { name: 'Cần hỗ trợ ngay' })).toBeInTheDocument();
        expect(screen.getByText('Bạn không một mình.')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Khóa' }));
        fireEvent.click(screen.getByRole('button', { name: 'Mở khóa bằng mã 4 chữ số' }));
        const unlockAgain = await screen.findByRole('dialog', { name: 'Mã khóa riêng tư' });
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(unlockAgain).getByRole('button', { name: digit }));
        }

        fireEvent.click(await screen.findByRole('button', { name: /Bạn đồng hành/ }));
        expect(await screen.findByRole('textbox', { name: 'Soạn tin nhắn' })).toBeInTheDocument();
        expect(screen.queryByText('Bạn không một mình.')).not.toBeInTheDocument();
    });

    it('stops camera tracks when hidden, reopens on visible, and shows recovery UI on unexpected track end', async () => {
        const stopFirstTrack = vi.fn();
        const stopSecondTrack = vi.fn();
        let endedListener: (() => void) | null = null;
        const firstTrack = {
            stop: stopFirstTrack,
            addEventListener: vi.fn(),
            removeEventListener: vi.fn(),
        };
        const secondTrack = {
            stop: stopSecondTrack,
            addEventListener: vi.fn((type: string, listener: () => void) => {
                if (type === 'ended') {
                    endedListener = listener;
                }
            }),
            removeEventListener: vi.fn(),
        };
        const getUserMedia = vi
            .fn()
            .mockResolvedValueOnce({ getTracks: () => [firstTrack] } as unknown as MediaStream)
            .mockResolvedValueOnce({ getTracks: () => [secondTrack] } as unknown as MediaStream);
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: { getUserMedia },
        });
        const originalHidden = Object.getOwnPropertyDescriptor(document, 'hidden');
        let isHidden = false;
        Object.defineProperty(document, 'hidden', {
            configurable: true,
            get: () => isHidden,
        });

        try {
            render(<QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={vi.fn()} />);
            await waitFor(() => {
                expect(getUserMedia).toHaveBeenCalledTimes(1);
            });

            isHidden = true;
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
            });
            expect(stopFirstTrack).toHaveBeenCalledTimes(1);

            isHidden = false;
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
            });
            await waitFor(() => {
                expect(getUserMedia).toHaveBeenCalledTimes(2);
            });

            act(() => {
                endedListener?.();
            });
            expect(await screen.findByText(/Camera bị ngắt đột ngột/)).toBeInTheDocument();
            expect(stopSecondTrack).toHaveBeenCalledTimes(1);
        } finally {
            if (originalHidden) {
                Object.defineProperty(document, 'hidden', originalHidden);
            } else {
                Reflect.deleteProperty(document, 'hidden');
            }
        }
    });

    it('toggles reactions optimistically via picker and double-click, and rolls back on API error', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });
        const reactionSpy = vi
            .spyOn(apiClient, 'toggleFriendMessageReaction')
            .mockResolvedValueOnce({
                friendship_id: 'fr_1',
                message_id: 'fmsg_1',
                my_reaction: '👍',
                reactions: [{ emoji: '👍', count: 1, reacted_by_me: true }],
            })
            .mockRejectedValueOnce(new ApiError(500, 'server', 'Lỗi máy chủ.'));

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        expect(await screen.findByText('Chào cậu nhé', { selector: 'p' })).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Thả biểu cảm' }));
        const picker = screen.getByRole('toolbar', { name: 'Chọn biểu cảm' });
        fireEvent.click(within(picker).getByRole('button', { name: 'Thả biểu cảm Thích' }));

        expect(
            screen.getByRole('button', { name: 'Thích, bạn đã chọn' }),
        ).toBeInTheDocument();
        await waitFor(() => {
            expect(reactionSpy).toHaveBeenCalledWith('fr_1', 'fmsg_1', '👍');
        });

        fireEvent.doubleClick(screen.getByText('Chào cậu nhé', { selector: 'p' }));
        expect(
            screen.getByRole('button', { name: 'Yêu thích, bạn đã chọn' }),
        ).toBeInTheDocument();

        await waitFor(() => {
            expect(reactionSpy).toHaveBeenCalledWith('fr_1', 'fmsg_1', '❤️');
            expect(
                screen.queryByRole('button', { name: 'Yêu thích, bạn đã chọn' }),
            ).not.toBeInTheDocument();
        });
        expect(
            screen.getByRole('button', { name: 'Thích, bạn đã chọn' }),
        ).toBeInTheDocument();
    });

    it('restores draft with dismissible alert and no retry bubble when send is blocked for profanity', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });
        vi.spyOn(apiClient, 'sendFriendMessage').mockRejectedValueOnce(
            new ApiError(
                422,
                'profanity_blocked',
                'Tin nhắn chứa từ ngữ tục tĩu hoặc không phù hợp nên không thể gửi.',
                'profanity',
                undefined,
                'profanity_blocked',
            ),
        );

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        const composer = (await screen.findByLabelText('Nhắn tin cho bạn bè')) as HTMLTextAreaElement;
        fireEvent.change(composer, { target: { value: 'Nội dung bị chặn' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));

        const alert = await screen.findByRole('alert');
        expect(alert).toHaveTextContent(
            'Tin nhắn chứa từ ngữ tục tĩu hoặc không phù hợp nên không thể gửi.',
        );
        expect(composer.value).toBe('Nội dung bị chặn');
        expect(screen.queryByRole('button', { name: 'Gửi lại' })).not.toBeInTheDocument();
        expect(screen.queryByText('Nội dung bị chặn', { selector: 'p' })).not.toBeInTheDocument();

        fireEvent.click(within(alert).getByRole('button', { name: 'Đóng thông báo' }));
        expect(screen.queryByRole('alert')).not.toBeInTheDocument();

        fireEvent.change(composer, { target: { value: '\u2800\u200B' } });
        expect(screen.getByRole('button', { name: 'Gửi tin nhắn' })).toBeDisabled();
    });

    it('drops remaining queued sends after profanity_blocked so split bursts do not leak follow-up fragments', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });
        let rejectFirst!: (reason?: unknown) => void;
        const firstPromise = new Promise<never>((_resolve, reject) => {
            rejectFirst = reject;
        });
        const sendSpy = vi
            .spyOn(apiClient, 'sendFriendMessage')
            .mockImplementationOnce(() => firstPromise);

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        const composer = (await screen.findByLabelText('Nhắn tin cho bạn bè')) as HTMLTextAreaElement;
        const sendButton = screen.getByRole('button', { name: 'Gửi tin nhắn' });

        fireEvent.change(composer, { target: { value: 'n' } });
        fireEvent.click(sendButton);
        fireEvent.change(composer, { target: { value: 'm' } });
        fireEvent.click(sendButton);

        await waitFor(() => {
            expect(sendSpy).toHaveBeenCalledTimes(1);
        });

        rejectFirst(
            new ApiError(
                422,
                'profanity_blocked',
                'Tin nhắn chứa từ ngữ tục tĩu hoặc không phù hợp nên không thể gửi.',
                'profanity',
                undefined,
                'profanity_blocked',
            ),
        );

        expect(await screen.findByRole('alert')).toHaveTextContent(
            'Tin nhắn chứa từ ngữ tục tĩu hoặc không phù hợp nên không thể gửi.',
        );
        expect(composer.value).toBe('n');
        expect(sendSpy).toHaveBeenCalledTimes(1);
    });

    it('streams live messages, reactions, typing expiry, and full-window resync over SSE while pausing fallback polling', async () => {
        vi.useFakeTimers();
        vi.spyOn(apiClient, 'getToken').mockReturnValue('sse_student_token');
        const listFriendsSpy = vi
            .spyOn(apiClient, 'listFriends')
            .mockResolvedValue([{ ...acceptedFriend }]);
        const listMessagesSpy = vi
            .spyOn(apiClient, 'listFriendMessages')
            .mockResolvedValue({
                friendship: { ...acceptedFriend },
                messages: [...initialMessages],
            });
        const typingSpy = vi.spyOn(apiClient, 'sendFriendTyping').mockResolvedValue(undefined);

        let streamController: ReadableStreamDefaultController<Uint8Array> | null = null;
        const encoder = new TextEncoder();
        const pushSSE = (text: string) => {
            streamController?.enqueue(encoder.encode(text));
        };

        const fetchSpy = vi.spyOn(globalThis, 'fetch').mockImplementation(async (input, init) => {
            const url = typeof input === 'string' ? input : input.toString();
            expect(url).toBe('/api/friends/events');
            const stream = new ReadableStream<Uint8Array>({
                start(controller) {
                    streamController = controller;
                    init?.signal?.addEventListener(
                        'abort',
                        () => {
                            try {
                                controller.error(new DOMException('Aborted', 'AbortError'));
                            } catch {
                            }
                        },
                        { once: true },
                    );
                },
            });
            return new Response(stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        try {
            render(
                <FriendsView
                    user={studentUser}
                    initialFriendId="fr_1"
                    refreshNonce={0}
                    onLock={vi.fn()}
                    onOpenProfile={vi.fn()}
                    onOpenScanner={vi.fn()}
                    onSearchCode={vi.fn()}
                />,
            );

            await act(async () => {
                await Promise.resolve();
                await Promise.resolve();
                await Promise.resolve();
            });
            expect(fetchSpy).toHaveBeenCalledTimes(1);
            expect(listFriendsSpy).toHaveBeenCalledTimes(1);
            expect(listMessagesSpy).toHaveBeenCalledTimes(1);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(12_000);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(1);
            expect(listMessagesSpy).toHaveBeenCalledTimes(1);

            const composer = screen.getByLabelText('Nhắn tin cho bạn bè');
            fireEvent.change(composer, { target: { value: 'Đang nhập' } });
            fireEvent.change(composer, { target: { value: 'Đang nhập thêm' } });
            expect(typingSpy).toHaveBeenCalledTimes(1);
            expect(typingSpy).toHaveBeenCalledWith('fr_1', true);
            fireEvent.change(composer, { target: { value: '' } });
            expect(typingSpy).toHaveBeenLastCalledWith('fr_1', false);

            await act(async () => {
                pushSSE(
                    'id: 1\nevent: friend_typing\ndata: {"type":"friend_typing","friendship_id":"fr_1","is_typing":true,"expires_in_ms":800,"created_at":"2026-12-08T05:00:00Z"}\n\n',
                );
                await Promise.resolve();
                await Promise.resolve();
            });
            expect(screen.getByText('Lan Chi đang soạn tin nhắn…')).toBeInTheDocument();
            expect(screen.getAllByText('Đang soạn tin…').length).toBeGreaterThanOrEqual(1);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(850);
            });
            expect(screen.queryByText('Lan Chi đang soạn tin nhắn…')).not.toBeInTheDocument();

            await act(async () => {
                pushSSE(
                    'id: 2\nevent: friend_message\ndata: {"type":"friend_message","friendship_id":"fr_1","message":{"id":"fmsg_sse_1","friendship_id":"fr_1","is_mine":false,"sender_name":"Lan Chi","body":"Tin SSE trực tiếp","created_at":"2026-12-08T05:01:00Z"},"created_at":"2026-12-08T05:01:00Z"}\n\n',
                );
                await Promise.resolve();
                await Promise.resolve();
            });
            expect(screen.getByText('Tin SSE trực tiếp', { selector: 'p' })).toBeInTheDocument();
            expect(listMessagesSpy).toHaveBeenCalledTimes(1);

            await act(async () => {
                pushSSE(
                    'id: 3\nevent: friend_reaction\ndata: {"type":"friend_reaction","friendship_id":"fr_1","message_id":"fmsg_sse_1","reactions":[{"emoji":"😂","count":2,"reacted_by_me":false}],"created_at":"2026-12-08T05:01:05Z"}\n\n',
                );
                await Promise.resolve();
                await Promise.resolve();
            });
            expect(screen.getByRole('button', { name: 'Haha, 2' })).toBeInTheDocument();
            expect(listMessagesSpy).toHaveBeenCalledTimes(1);

            listMessagesSpy.mockResolvedValueOnce({
                friendship: { ...acceptedFriend },
                messages: [
                    {
                        ...initialMessages[0],
                        reactions: [
                            { emoji: '👍', count: 1, reacted_by_me: false },
                            { emoji: '❤️', count: 2, reacted_by_me: true },
                        ],
                    },
                ],
            });

            await act(async () => {
                pushSSE(
                    'id: 4\nevent: resync\ndata: {"type":"resync","created_at":"2026-12-08T05:01:10Z"}\n\n',
                );
                await Promise.resolve();
                await Promise.resolve();
            });
            expect(listMessagesSpy).toHaveBeenLastCalledWith(
                'fr_1',
                100,
                expect.any(AbortSignal),
            );
            expect(screen.getByRole('button', { name: 'Yêu thích, 2, bạn đã chọn' })).toBeInTheDocument();
            expect(screen.getByText('Tin SSE trực tiếp', { selector: 'p' })).toBeInTheDocument();
        } finally {
            vi.useRealTimers();
        }
    });

    it('queues consecutive outgoing messages immediately and preserves bubble DOM identity on ACK', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });

        let resolveFirst!: (msg: FriendMessage) => void;
        let resolveSecond!: (msg: FriendMessage) => void;
        const sendSpy = vi
            .spyOn(apiClient, 'sendFriendMessage')
            .mockImplementationOnce(
                () =>
                    new Promise<FriendMessage>((resolve) => {
                        resolveFirst = resolve;
                    }),
            )
            .mockImplementationOnce(
                () =>
                    new Promise<FriendMessage>((resolve) => {
                        resolveSecond = resolve;
                    }),
            );

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        const composer = await screen.findByLabelText('Nhắn tin cho bạn bè');
        fireEvent.change(composer, { target: { value: 'Tin nhắn 1' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));

        fireEvent.change(composer, { target: { value: 'Tin nhắn 2' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));

        const firstBubbleNode = screen.getByText('Tin nhắn 1', { selector: 'p' });
        expect(screen.getByText('Tin nhắn 2', { selector: 'p' })).toBeInTheDocument();
        expect(sendSpy).toHaveBeenCalledTimes(1);

        await act(async () => {
            resolveFirst({
                id: 'fmsg_ack_1',
                friendship_id: 'fr_1',
                is_mine: true,
                sender_name: 'Minh An',
                body: 'Tin nhắn 1',
                created_at: '2026-12-08T05:02:00Z',
            });
            await Promise.resolve();
            await Promise.resolve();
        });

        expect(screen.getByText('Tin nhắn 1', { selector: 'p' })).toBe(firstBubbleNode);
        await waitFor(() => {
            expect(sendSpy).toHaveBeenCalledTimes(2);
        });

        await act(async () => {
            resolveSecond({
                id: 'fmsg_ack_2',
                friendship_id: 'fr_1',
                is_mine: true,
                sender_name: 'Minh An',
                body: 'Tin nhắn 2',
                created_at: '2026-12-08T05:02:01Z',
            });
            await Promise.resolve();
        });
        expect(screen.getByText('Tin nhắn 2', { selector: 'p' })).toBeInTheDocument();
    });

    it('preserves initial history when sending mid-load, applies is-picker-open on message row, and sorts reactions by count desc then palette', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        let resolveInitialLoad!: (payload: { friendship: FriendEntry; messages: FriendMessage[] }) => void;
        vi.spyOn(apiClient, 'listFriendMessages').mockImplementationOnce(
            () =>
                new Promise((resolve) => {
                    resolveInitialLoad = resolve;
                }),
        );
        vi.spyOn(apiClient, 'sendFriendMessage').mockResolvedValueOnce({
            id: 'fmsg_fast_send',
            friendship_id: 'fr_1',
            is_mine: true,
            sender_name: 'Minh An',
            body: 'Tin gửi sớm',
            created_at: '2026-12-08T06:00:00Z',
        });

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        const composer = await screen.findByLabelText('Nhắn tin cho bạn bè');
        fireEvent.change(composer, { target: { value: 'Tin gửi sớm' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));
        expect(await screen.findByText('Tin gửi sớm', { selector: 'p' })).toBeInTheDocument();

        await act(async () => {
            resolveInitialLoad({
                friendship: acceptedFriend,
                messages: [
                    {
                        ...initialMessages[0],
                        reactions: [
                            { emoji: '👍', count: 1, reacted_by_me: false },
                            { emoji: '😂', count: 3, reacted_by_me: false },
                        ],
                    },
                ],
            });
            await Promise.resolve();
            await Promise.resolve();
        });

        expect(screen.getByText('Chào cậu nhé', { selector: 'p' })).toBeInTheDocument();
        expect(screen.getByText('Tin gửi sớm', { selector: 'p' })).toBeInTheDocument();

        const triggerButtons = screen.getAllByRole('button', { name: 'Thả biểu cảm' });
        fireEvent.click(triggerButtons[0]);
        const messageRow = screen.getByText('Chào cậu nhé', { selector: 'p' }).closest('.st-friends-message');
        expect(messageRow).toHaveClass('is-picker-open');

        const reactionGroup = screen.getByRole('group', { name: 'Biểu cảm tin nhắn' });
        const pills = within(reactionGroup).getAllByRole('button');
        expect(pills[0]).toHaveAccessibleName('Haha, 3');
        expect(pills[1]).toHaveAccessibleName('Thích');
    });

    it('does not pin dead thread on self-unfriend SSE removed race and stops queued sends after unmount', async () => {
        vi.spyOn(apiClient, 'getToken').mockReturnValue('sse_student_token');
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });

        let streamController: ReadableStreamDefaultController<Uint8Array> | null = null;
        const encoder = new TextEncoder();
        vi.spyOn(globalThis, 'fetch').mockImplementation(async () => {
            const stream = new ReadableStream<Uint8Array>({
                start(controller) {
                    streamController = controller;
                },
            });
            return new Response(stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        let resolveDelete!: (value: { status: string }) => void;
        vi.spyOn(apiClient, 'deleteFriendship').mockImplementationOnce(
            () =>
                new Promise((resolve) => {
                    resolveDelete = resolve;
                }),
        );

        const { unmount } = render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        expect(await screen.findByText('Chào cậu nhé', { selector: 'p' })).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Thông tin bạn bè' }));
        const infoDialog = await screen.findByRole('dialog', { name: 'Thông tin bạn bè' });
        fireEvent.click(within(infoDialog).getByRole('button', { name: /Hủy kết bạn/ }));
        const confirmGroup = within(infoDialog).getByRole('group', { name: 'Xác nhận hủy kết bạn' });
        fireEvent.click(within(confirmGroup).getByRole('button', { name: 'Hủy kết bạn' }));

        await act(async () => {
            streamController?.enqueue(
                encoder.encode(
                    'id: 1\nevent: friendship_updated\ndata: {"type":"friendship_updated","friendship_id":"fr_1","action":"removed","created_at":"2026-12-08T05:05:00Z"}\n\n',
                ),
            );
            await Promise.resolve();
            await Promise.resolve();
        });

        await act(async () => {
            resolveDelete({ status: 'removed' });
            await Promise.resolve();
            await Promise.resolve();
        });

        expect(screen.queryByText('Kết nối bạn bè này không còn tồn tại.')).not.toBeInTheDocument();
        expect(await screen.findByLabelText('Soạn tin nhắn')).toBeInTheDocument();
        unmount();

        let resolveFirstSend!: (message: FriendMessage) => void;
        const sendSpy = vi.spyOn(apiClient, 'sendFriendMessage').mockImplementationOnce(
            () =>
                new Promise((resolve) => {
                    resolveFirstSend = resolve;
                }),
        );

        const rendered = render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );
        const composer = await screen.findByLabelText('Nhắn tin cho bạn bè');
        fireEvent.change(composer, { target: { value: 'Tin 1' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));
        fireEvent.change(composer, { target: { value: 'Tin 2' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));
        expect(sendSpy).toHaveBeenCalledTimes(1);

        rendered.unmount();
        await act(async () => {
            resolveFirstSend({
                id: 'fmsg_after_unmount',
                friendship_id: 'fr_1',
                is_mine: true,
                sender_name: 'Minh An',
                body: 'Tin 1',
                created_at: '2026-12-08T05:06:00Z',
            });
            await Promise.resolve();
            await Promise.resolve();
        });
        expect(sendSpy).toHaveBeenCalledTimes(1);
    });

    it('rolls back rapid failed reactions to last server-confirmed state and ignores stale SSE while toggle is in flight', async () => {
        vi.spyOn(apiClient, 'getToken').mockReturnValue('sse_student_token');
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });

        let streamController: ReadableStreamDefaultController<Uint8Array> | null = null;
        const encoder = new TextEncoder();
        vi.spyOn(globalThis, 'fetch').mockImplementation(async () => {
            const stream = new ReadableStream<Uint8Array>({
                start(controller) {
                    streamController = controller;
                },
            });
            return new Response(stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        let rejectFirst!: (error: unknown) => void;
        let rejectSecond!: (error: unknown) => void;
        vi.spyOn(apiClient, 'toggleFriendMessageReaction')
            .mockImplementationOnce(
                () =>
                    new Promise((_resolve, reject) => {
                        rejectFirst = reject;
                    }),
            )
            .mockImplementationOnce(
                () =>
                    new Promise((_resolve, reject) => {
                        rejectSecond = reject;
                    }),
            );

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        const bubble = await screen.findByText('Chào cậu nhé', { selector: 'p' });
        fireEvent.click(screen.getByRole('button', { name: 'Thả biểu cảm' }));
        const picker = screen.getByRole('toolbar', { name: 'Chọn biểu cảm' });
        fireEvent.click(within(picker).getByRole('button', { name: 'Thả biểu cảm Thích' }));
        fireEvent.doubleClick(bubble);

        expect(screen.getByRole('button', { name: 'Yêu thích, bạn đã chọn' })).toBeInTheDocument();

        await act(async () => {
            streamController?.enqueue(
                encoder.encode(
                    'id: 1\nevent: friend_reaction\ndata: {"type":"friend_reaction","friendship_id":"fr_1","message_id":"fmsg_1","reactions":[{"emoji":"👍","count":1,"reacted_by_me":true}],"created_at":"2026-12-08T05:06:00Z"}\n\n',
                ),
            );
            await Promise.resolve();
            await Promise.resolve();
        });
        expect(screen.getByRole('button', { name: 'Yêu thích, bạn đã chọn' })).toBeInTheDocument();

        await act(async () => {
            rejectFirst(new ApiError(500, 'server', 'Lỗi'));
            await Promise.resolve();
            await Promise.resolve();
        });
        await act(async () => {
            rejectSecond(new ApiError(500, 'server', 'Lỗi'));
            await Promise.resolve();
            await Promise.resolve();
        });
        expect(screen.queryByRole('button', { name: /Thích/ })).not.toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /Yêu thích/ })).not.toBeInTheDocument();
    });

    it('does not re-trigger getUserMedia on visibility return after camera permission denied', async () => {
        const deniedError = new Error('Permission denied');
        deniedError.name = 'NotAllowedError';
        const getUserMedia = vi.fn().mockRejectedValue(deniedError);
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: { getUserMedia },
        });
        const originalHidden = Object.getOwnPropertyDescriptor(document, 'hidden');
        let isHidden = false;
        Object.defineProperty(document, 'hidden', {
            configurable: true,
            get: () => isHidden,
        });

        try {
            render(<QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={vi.fn()} />);
            expect(
                await screen.findByText(/Chưa có quyền dùng camera/),
            ).toBeInTheDocument();
            expect(getUserMedia).toHaveBeenCalledTimes(1);

            isHidden = true;
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
            });
            isHidden = false;
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
            });
            await act(async () => {
                await Promise.resolve();
            });
            expect(getUserMedia).toHaveBeenCalledTimes(1);
        } finally {
            if (originalHidden) {
                Object.defineProperty(document, 'hidden', originalHidden);
            } else {
                Reflect.deleteProperty(document, 'hidden');
            }
        }
    });

    it('does not resurrect wiped AI companion conversation when locking during an in-flight turn', async () => {
        vi.spyOn(apiClient, 'listStudentCases').mockResolvedValue([]);
        vi.spyOn(apiClient, 'verifyPasscode').mockResolvedValue({ valid: true });
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([]);
        vi.spyOn(apiClient, 'getToken').mockReturnValue(null);

        let capturedSignal: AbortSignal | undefined;
        vi.spyOn(apiClient, 'aiTurn').mockImplementation(
            (_payload, signal) =>
                new Promise<AITurnResponse>((_resolve, reject) => {
                    capturedSignal = signal;
                    signal?.addEventListener(
                        'abort',
                        () => reject(new DOMException('Aborted', 'AbortError')),
                        { once: true },
                    );
                }),
        );

        render(
            <StudentApp
                user={studentUser}
                onUserUpdated={vi.fn()}
                onLogout={vi.fn()}
                loggingOut={false}
            />,
        );

        const sidebar = screen.getByRole('complementary', { name: 'Điều hướng chính' });
        fireEvent.click(within(sidebar).getByRole('button', { name: 'Bạn bè' }));
        const passcodeDialog = await screen.findByRole('dialog');
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(passcodeDialog).getByRole('button', { name: digit }));
        }

        const composer = await screen.findByRole('textbox', { name: 'Soạn tin nhắn' });
        fireEvent.change(composer, { target: { value: 'Bí mật cần xóa khi khóa' } });
        fireEvent.keyDown(composer, { key: 'Enter' });

        await waitFor(() => {
            expect(screen.getByText('Bí mật cần xóa khi khóa')).toBeInTheDocument();
        });

        fireEvent.click(screen.getByRole('button', { name: 'Khóa' }));
        expect(await screen.findByRole('heading', { name: 'Bạn bè đang khóa' })).toBeInTheDocument();
        expect(capturedSignal?.aborted).toBe(true);

        fireEvent.click(screen.getByRole('button', { name: /Mở khóa bằng mã 4 chữ số/ }));
        const unlockAgainDialog = await screen.findByRole('dialog');
        for (const digit of ['1', '2', '3', '4']) {
            fireEvent.click(within(unlockAgainDialog).getByRole('button', { name: digit }));
        }

        await screen.findByRole('textbox', { name: 'Soạn tin nhắn' });
        expect(screen.queryByText('Bí mật cần xóa khi khóa')).not.toBeInTheDocument();
    });

    it('serializes rapid reactions per message and keeps an earlier succeeded reaction when the follow-up fails', async () => {
        vi.spyOn(apiClient, 'getToken').mockReturnValue(null);
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });

        let resolveFirst!: (value: {
            friendship_id: string;
            message_id: string;
            reactions: Array<{ emoji: string; count: number; reacted_by_me: boolean }>;
        }) => void;
        let rejectSecond!: (error: unknown) => void;
        const toggleSpy = vi.spyOn(apiClient, 'toggleFriendMessageReaction')
            .mockImplementationOnce(
                () =>
                    new Promise((resolve) => {
                        resolveFirst = resolve;
                    }),
            )
            .mockImplementationOnce(
                () =>
                    new Promise((_resolve, reject) => {
                        rejectSecond = reject;
                    }),
            );

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        const bubble = await screen.findByText('Chào cậu nhé', { selector: 'p' });
        fireEvent.click(screen.getByRole('button', { name: 'Thả biểu cảm' }));
        const picker = screen.getByRole('toolbar', { name: 'Chọn biểu cảm' });
        fireEvent.click(within(picker).getByRole('button', { name: 'Thả biểu cảm Thích' }));
        fireEvent.doubleClick(bubble);

        expect(toggleSpy).toHaveBeenCalledTimes(1);

        await act(async () => {
            resolveFirst({
                friendship_id: 'fr_1',
                message_id: 'fmsg_1',
                reactions: [{ emoji: '👍', count: 1, reacted_by_me: true }],
            });
            await Promise.resolve();
            await Promise.resolve();
        });

        expect(toggleSpy).toHaveBeenCalledTimes(2);
        expect(toggleSpy).toHaveBeenLastCalledWith('fr_1', 'fmsg_1', '❤️');

        await act(async () => {
            rejectSecond(new ApiError(500, 'server', 'Lỗi'));
            await Promise.resolve();
            await Promise.resolve();
        });

        expect(screen.getByRole('button', { name: 'Thích, bạn đã chọn' })).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /Yêu thích/ })).not.toBeInTheDocument();
    });

    it('re-runs deferred SSE resync after an in-flight outgoing send completes', async () => {
        vi.spyOn(apiClient, 'getToken').mockReturnValue('sse_student_token');
        vi.spyOn(apiClient, 'sendFriendTyping').mockResolvedValue(undefined);
        const listFriendsSpy = vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);

        const missedPeerMessage: FriendMessage = {
            id: 'fmsg_missed',
            friendship_id: 'fr_1',
            is_mine: false,
            sender_name: 'Lan Chi',
            body: 'Tin bị lỡ khi mất kết nối',
            created_at: '2026-12-08T06:01:00Z',
        };
        const sentMessage: FriendMessage = {
            id: 'fmsg_mine_1',
            friendship_id: 'fr_1',
            is_mine: true,
            sender_name: 'Minh An',
            body: 'Tin mình đang gửi',
            created_at: '2026-12-08T06:02:00Z',
        };

        let messageLoads = 0;
        const listMessagesSpy = vi.spyOn(apiClient, 'listFriendMessages').mockImplementation(async () => {
            messageLoads += 1;
            if (messageLoads === 1) {
                return { friendship: acceptedFriend, messages: initialMessages };
            }
            return {
                friendship: acceptedFriend,
                messages: [...initialMessages, missedPeerMessage, sentMessage],
            };
        });

        let streamController: ReadableStreamDefaultController<Uint8Array> | null = null;
        const encoder = new TextEncoder();
        vi.spyOn(globalThis, 'fetch').mockImplementation(async (input) => {
            const url = typeof input === 'string' ? input : input.toString();
            if (!url.includes('/api/friends/events')) {
                return new Response(JSON.stringify({}), {
                    status: 200,
                    headers: { 'Content-Type': 'application/json' },
                });
            }
            const stream = new ReadableStream<Uint8Array>({
                start(controller) {
                    streamController = controller;
                },
            });
            return new Response(stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        let resolveSend!: (message: FriendMessage) => void;
        vi.spyOn(apiClient, 'sendFriendMessage').mockImplementationOnce(
            () =>
                new Promise((resolve) => {
                    resolveSend = resolve;
                }),
        );

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        expect(await screen.findByText('Chào cậu nhé', { selector: 'p' })).toBeInTheDocument();
        await waitFor(() => {
            expect(streamController).not.toBeNull();
        });

        const composer = screen.getByLabelText('Nhắn tin cho bạn bè');
        fireEvent.change(composer, { target: { value: 'Tin mình đang gửi' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));
        expect(await screen.findByText('Tin mình đang gửi', { selector: 'p' })).toBeInTheDocument();

        const friendsCallsBeforeResync = listFriendsSpy.mock.calls.length;
        const messagesCallsBeforeResync = listMessagesSpy.mock.calls.length;

        await act(async () => {
            streamController?.enqueue(
                encoder.encode(
                    'id: 5\nevent: resync\ndata: {"type":"resync","created_at":"2026-12-08T06:01:30Z"}\n\n',
                ),
            );
            await Promise.resolve();
            await Promise.resolve();
        });

        expect(listFriendsSpy.mock.calls.length).toBe(friendsCallsBeforeResync);
        expect(listMessagesSpy.mock.calls.length).toBe(messagesCallsBeforeResync);

        await act(async () => {
            resolveSend(sentMessage);
            await Promise.resolve();
            await Promise.resolve();
        });

        await waitFor(() => {
            expect(listFriendsSpy.mock.calls.length).toBeGreaterThan(friendsCallsBeforeResync);
            expect(listMessagesSpy.mock.calls.length).toBeGreaterThan(messagesCallsBeforeResync);
            expect(screen.getByText('Tin bị lỡ khi mất kết nối', { selector: 'p' })).toBeInTheDocument();
        });
    });

    it('recovers hidden-mount camera startup, handles paused video.play(), toggles torch, acquires wakeLock, and uses OffscreenCanvas decodeBitmap', async () => {
        const stopTrack = vi.fn();
        const applyConstraints = vi.fn().mockResolvedValue(undefined);
        const fakeTrack = {
            stop: stopTrack,
            getCapabilities: () => ({ focusMode: ['continuous'], torch: true }),
            applyConstraints,
            addEventListener: vi.fn(),
            removeEventListener: vi.fn(),
        };
        const fakeStream = {
            getTracks: () => [fakeTrack],
            getVideoTracks: () => [fakeTrack],
        } as unknown as MediaStream;
        const getUserMedia = vi.fn().mockResolvedValue(fakeStream);
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: { getUserMedia },
        });

        const releaseWakeLock = vi.fn().mockResolvedValue(undefined);
        const requestWakeLock = vi
            .fn()
            .mockResolvedValue({ released: false, release: releaseWakeLock });
        const originalWakeLock = Object.getOwnPropertyDescriptor(navigator, 'wakeLock');
        Object.defineProperty(navigator, 'wakeLock', {
            configurable: true,
            value: { request: requestWakeLock },
        });

        const originalHidden = Object.getOwnPropertyDescriptor(document, 'hidden');
        let isHidden = true;
        Object.defineProperty(document, 'hidden', {
            configurable: true,
            get: () => isHidden,
        });

        const playSpy = vi
            .spyOn(HTMLMediaElement.prototype, 'play')
            .mockRejectedValueOnce(new Error('Low Power Mode'))
            .mockResolvedValueOnce(undefined);

        const workerMessages: Array<Record<string, unknown>> = [];
        let messageListener: ((event: MessageEvent) => void) | null = null;
        class BitmapFakeWorker {
            addEventListener(type: string, listener: (event: MessageEvent) => void) {
                if (type === 'message') {
                    messageListener = listener;
                }
            }
            postMessage(data: Record<string, unknown>) {
                workerMessages.push(data);
                if (data.type === 'warmup') {
                    queueMicrotask(() => {
                        messageListener?.({
                            data: { type: 'ready', supportsOffscreenCanvas: true },
                        } as MessageEvent);
                    });
                } else if (data.type === 'decodeBitmap') {
                    queueMicrotask(() => {
                        messageListener?.({
                            data: {
                                type: 'result',
                                id: data.id,
                                data: 'keben://friend/FR-BMP77',
                            },
                        } as MessageEvent);
                    });
                }
            }
            terminate = vi.fn();
        }
        const originalWorker = (globalThis as unknown as { Worker?: unknown }).Worker;
        const originalBarcodeDetector = (window as unknown as { BarcodeDetector?: unknown })
            .BarcodeDetector;
        const originalCreateImageBitmap = (
            globalThis as unknown as { createImageBitmap?: unknown }
        ).createImageBitmap;
        Object.defineProperty(globalThis, 'Worker', {
            configurable: true,
            writable: true,
            value: BitmapFakeWorker,
        });
        Reflect.deleteProperty(window, 'BarcodeDetector');
        const closeBitmap = vi.fn();
        Object.defineProperty(globalThis, 'createImageBitmap', {
            configurable: true,
            writable: true,
            value: vi.fn().mockResolvedValue({ width: 1280, height: 720, close: closeBitmap }),
        });

        const onDetectedCode = vi.fn();
        try {
            const { unmount } = render(
                <QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={onDetectedCode} />,
            );
            expect(getUserMedia).not.toHaveBeenCalled();

            isHidden = false;
            act(() => {
                document.dispatchEvent(new Event('visibilitychange'));
            });

            expect(await screen.findByRole('button', { name: 'Tiếp tục quét' })).toBeInTheDocument();
            expect(getUserMedia).toHaveBeenCalledTimes(1);
            expect(playSpy).toHaveBeenCalledTimes(1);

            const video = document.querySelector('video')!;
            Object.defineProperty(video, 'readyState', { configurable: true, value: 0 });
            fireEvent.click(screen.getByRole('button', { name: 'Tiếp tục quét' }));

            const torchButton = await screen.findByRole('button', { name: 'Bật đèn pin' });
            await waitFor(() => {
                expect(requestWakeLock).toHaveBeenCalledWith('screen');
            });

            fireEvent.click(torchButton);
            await waitFor(() => {
                expect(applyConstraints).toHaveBeenCalledWith({
                    advanced: [{ torch: true }],
                });
            });
            expect(screen.getByRole('button', { name: 'Tắt đèn pin' })).toHaveAttribute(
                'aria-pressed',
                'true',
            );

            Object.defineProperty(video, 'readyState', { configurable: true, value: 4 });
            Object.defineProperty(video, 'videoWidth', { configurable: true, value: 1280 });
            Object.defineProperty(video, 'videoHeight', { configurable: true, value: 720 });
            fireEvent(video, new Event('loadeddata'));

            await waitFor(() => {
                expect(onDetectedCode).toHaveBeenCalledWith('FR-BMP77');
            });
            expect(workerMessages.some((entry) => entry.type === 'decodeBitmap')).toBe(true);
            expect(applyConstraints).toHaveBeenCalledWith({
                advanced: [{ torch: false }],
            });
            unmount();
            expect(releaseWakeLock).toHaveBeenCalled();
        } finally {
            if (originalWakeLock) {
                Object.defineProperty(navigator, 'wakeLock', originalWakeLock);
            } else {
                Reflect.deleteProperty(navigator, 'wakeLock');
            }
            if (originalHidden) {
                Object.defineProperty(document, 'hidden', originalHidden);
            } else {
                Reflect.deleteProperty(document, 'hidden');
            }
            if (originalWorker === undefined) {
                Reflect.deleteProperty(globalThis, 'Worker');
            } else {
                Object.defineProperty(globalThis, 'Worker', {
                    configurable: true,
                    writable: true,
                    value: originalWorker,
                });
            }
            if (originalBarcodeDetector !== undefined) {
                Object.defineProperty(window, 'BarcodeDetector', {
                    configurable: true,
                    writable: true,
                    value: originalBarcodeDetector,
                });
            }
            if (originalCreateImageBitmap === undefined) {
                Reflect.deleteProperty(globalThis, 'createImageBitmap');
            } else {
                Object.defineProperty(globalThis, 'createImageBitmap', {
                    configurable: true,
                    writable: true,
                    value: originalCreateImageBitmap,
                });
            }
        }
    });

    it('skips redundant jsQR fallback when BarcodeDetector returns non-Keben barcode on uploaded photo', async () => {
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: undefined,
        });
        const closeBitmap = vi.fn();
        const fakeBitmap = { width: 1000, height: 1000, close: closeBitmap } as unknown as ImageBitmap;
        const originalCreateImageBitmap = (
            globalThis as unknown as { createImageBitmap?: unknown }
        ).createImageBitmap;
        Object.defineProperty(globalThis, 'createImageBitmap', {
            configurable: true,
            writable: true,
            value: vi.fn().mockResolvedValue(fakeBitmap),
        });

        const detectSpy = vi.fn().mockResolvedValue([{ rawValue: 'https://example.com/menu' }]);
        let detectorConstructCount = 0;
        class NonKebenBarcodeDetector {
            constructor() {
                detectorConstructCount += 1;
            }
            detect = detectSpy;
        }
        const originalBarcodeDetector = (window as unknown as { BarcodeDetector?: unknown })
            .BarcodeDetector;
        Object.defineProperty(window, 'BarcodeDetector', {
            configurable: true,
            writable: true,
            value: NonKebenBarcodeDetector,
        });

        const getContextSpy = vi.spyOn(HTMLCanvasElement.prototype, 'getContext');
        try {
            render(<QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={vi.fn()} />);
            const fileInput = screen.getByLabelText('Chọn ảnh chứa mã QR');
            const firstFile = new File(['img1'], 'other1.png', { type: 'image/png' });
            fireEvent.change(fileInput, { target: { files: [firstFile] } });

            expect(
                await screen.findByText('Mã QR này không phải mã kết bạn Kề Bên.'),
            ).toBeInTheDocument();
            expect(getContextSpy).not.toHaveBeenCalled();

            const secondFile = new File(['img2'], 'other2.png', { type: 'image/png' });
            fireEvent.change(fileInput, { target: { files: [secondFile] } });
            await waitFor(() => {
                expect(detectSpy).toHaveBeenCalledTimes(2);
            });
            expect(detectorConstructCount).toBe(1);
        } finally {
            getContextSpy.mockRestore();
            if (originalCreateImageBitmap === undefined) {
                Reflect.deleteProperty(globalThis, 'createImageBitmap');
            } else {
                Object.defineProperty(globalThis, 'createImageBitmap', {
                    configurable: true,
                    writable: true,
                    value: originalCreateImageBitmap,
                });
            }
            if (originalBarcodeDetector === undefined) {
                Reflect.deleteProperty(window, 'BarcodeDetector');
            } else {
                Object.defineProperty(window, 'BarcodeDetector', {
                    configurable: true,
                    writable: true,
                    value: originalBarcodeDetector,
                });
            }
        }
    });

    it('reconciles 409 conflicts in FriendLookupSheet and exposes Quét mã QR tiếp on success states', async () => {
        const lookupSpy = vi
            .spyOn(apiClient, 'lookupFriend')
            .mockResolvedValueOnce({
                friend_code: 'FR-RACE1',
                display_name: 'Gia Huy',
                relation: 'none',
            })
            .mockResolvedValueOnce({
                friend_code: 'FR-RACE1',
                display_name: 'Gia Huy',
                relation: 'friends',
                friendship_id: 'fr_race_1',
            });
        vi.spyOn(apiClient, 'sendFriendRequest').mockRejectedValueOnce(
            new ApiError(409, 'conflict', 'Hai bạn đã là bạn bè.'),
        );
        const onScanQR = vi.fn();
        const onFriendshipChanged = vi.fn();

        render(
            <FriendLookupSheet
                code="FR-RACE1"
                canScanQR
                onClose={vi.fn()}
                onScanQR={onScanQR}
                onOpenFriendChat={vi.fn()}
                onFriendshipChanged={onFriendshipChanged}
            />,
        );

        expect(await screen.findByText('Gia Huy')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Kết bạn' }));

        expect(await screen.findByRole('button', { name: 'Mở khung chat' })).toBeInTheDocument();
        expect(screen.queryByRole('alert')).not.toBeInTheDocument();
        expect(lookupSpy).toHaveBeenCalledTimes(2);
        expect(onFriendshipChanged).toHaveBeenCalledTimes(1);

        const scanNextButton = screen.getByRole('button', { name: 'Quét mã QR tiếp' });
        fireEvent.click(scanNextButton);
        expect(onScanQR).toHaveBeenCalledTimes(1);
    });

    it('supports concurrent per-row bulk accept staying on mobile list, wires mobile QR button, and converges reactions on fallback polls without afterId', async () => {
        vi.useFakeTimers();
        const incomingOne: FriendEntry = {
            friendship_id: 'fr_in_1',
            friend_code: 'FR-IN01',
            display_name: 'Bảo Ngọc',
            status: 'pending',
            direction: 'incoming',
            created_at: '2026-12-08T06:00:00Z',
            updated_at: '2026-12-08T06:00:00Z',
        };
        const incomingTwo: FriendEntry = {
            friendship_id: 'fr_in_2',
            friend_code: 'FR-IN02',
            display_name: 'Quốc Anh',
            status: 'pending',
            direction: 'incoming',
            created_at: '2026-12-08T06:01:00Z',
            updated_at: '2026-12-08T06:01:00Z',
        };
        const olderHistoryMessage: FriendMessage = {
            id: 'fmsg_0',
            friendship_id: 'fr_1',
            is_mine: false,
            sender_name: 'Gia Huy',
            body: 'Tin nhắn cũ hơn',
            created_at: '2026-12-08T04:55:00Z',
        };
        vi.spyOn(apiClient, 'getToken').mockReturnValue(null);
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([
            acceptedFriend,
            incomingOne,
            incomingTwo,
        ]);
        const listMessagesSpy = vi
            .spyOn(apiClient, 'listFriendMessages')
            .mockResolvedValueOnce({
                friendship: acceptedFriend,
                messages: [olderHistoryMessage, ...initialMessages],
            })
            .mockResolvedValue({
                friendship: acceptedFriend,
                messages: [
                    {
                        ...initialMessages[0],
                        reactions: [{ emoji: '❤️', count: 1, reacted_by_me: false }],
                    },
                ],
            });

        let resolveFirstAccept!: (entry: FriendEntry) => void;
        let resolveSecondAccept!: (entry: FriendEntry) => void;
        const acceptSpy = vi
            .spyOn(apiClient, 'acceptFriendRequest')
            .mockImplementationOnce(
                () =>
                    new Promise((resolve) => {
                        resolveFirstAccept = resolve;
                    }),
            )
            .mockImplementationOnce(
                () =>
                    new Promise((resolve) => {
                        resolveSecondAccept = resolve;
                    }),
            );
        const onShowMyQR = vi.fn();

        try {
            const { container } = render(
                <FriendsView
                    user={studentUser}
                    initialFriendId={null}
                    refreshNonce={0}
                    canScanQR
                    onLock={vi.fn()}
                    onOpenProfile={vi.fn()}
                    onShowMyQR={onShowMyQR}
                    onOpenScanner={vi.fn()}
                    onSearchCode={vi.fn()}
                />,
            );

            await act(async () => {
                await Promise.resolve();
                await Promise.resolve();
            });

            fireEvent.click(screen.getByRole('button', { name: 'Hồ sơ & QR của tôi' }));
            expect(onShowMyQR).toHaveBeenCalledTimes(1);

            const acceptButtons = screen.getAllByRole('button', { name: 'Chấp nhận' });
            expect(acceptButtons).toHaveLength(2);
            fireEvent.click(acceptButtons[0]);

            const remainingAcceptButton = screen.getByRole('button', { name: 'Chấp nhận' });
            expect(remainingAcceptButton).not.toBeDisabled();
            fireEvent.click(remainingAcceptButton);
            expect(acceptSpy).toHaveBeenCalledTimes(2);

            await act(async () => {
                resolveFirstAccept({
                    ...incomingOne,
                    status: 'accepted',
                    updated_at: '2026-12-08T06:02:00Z',
                });
                resolveSecondAccept({
                    ...incomingTwo,
                    status: 'accepted',
                    updated_at: '2026-12-08T06:03:00Z',
                });
                await Promise.resolve();
                await Promise.resolve();
            });

            expect(container.querySelector('.st-friends')).not.toHaveClass('is-thread-open');
            expect(container.querySelectorAll('.shield-high-five')).toHaveLength(1);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(4_000);
            });
            expect(container.querySelector('.shield-high-five')).toBeNull();
            expect(listMessagesSpy).toHaveBeenLastCalledWith(
                'fr_1',
                100,
                expect.any(AbortSignal),
            );
            expect(screen.getByRole('button', { name: 'Yêu thích' })).toBeInTheDocument();
            expect(screen.getByText('Tin nhắn cũ hơn', { selector: 'p' })).toBeInTheDocument();
        } finally {
            vi.useRealTimers();
        }
    });

    it('prevents mutual-scan SSE downgrade, preserves peer reaction on rollback, and guards unfriend send race', async () => {
        vi.spyOn(apiClient, 'getToken').mockReturnValue('sse_student_token');
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });

        let streamController: ReadableStreamDefaultController<Uint8Array> | null = null;
        const encoder = new TextEncoder();
        vi.spyOn(globalThis, 'fetch').mockImplementation(async () => {
            const stream = new ReadableStream<Uint8Array>({
                start(controller) {
                    streamController = controller;
                },
            });
            return new Response(stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        let rejectReaction!: (error: unknown) => void;
        vi.spyOn(apiClient, 'toggleFriendMessageReaction').mockImplementationOnce(
            () =>
                new Promise((_resolve, reject) => {
                    rejectReaction = reject;
                }),
        );

        let resolveLateSend!: (message: FriendMessage) => void;
        vi.spyOn(apiClient, 'sendFriendMessage').mockImplementationOnce(
            () =>
                new Promise((resolve) => {
                    resolveLateSend = resolve;
                }),
        );
        vi.spyOn(apiClient, 'deleteFriendship').mockResolvedValue({ status: 'removed' });

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        expect(await screen.findByText('Chào cậu nhé', { selector: 'p' })).toBeInTheDocument();
        await waitFor(() => {
            expect(streamController).not.toBeNull();
        });

        await act(async () => {
            streamController?.enqueue(
                encoder.encode(
                    'id: 1\nevent: friendship_updated\ndata: {"type":"friendship_updated","action":"requested","friendship_id":"fr_1","friendship":{"friendship_id":"fr_1","friend_code":"FR-LAN88","display_name":"Lan Chi","status":"pending","direction":"incoming","created_at":"2026-12-06T06:00:00Z","updated_at":"2026-12-07T06:00:01Z"},"created_at":"2026-12-07T06:00:01Z"}\n\n',
                ),
            );
            await Promise.resolve();
            await Promise.resolve();
        });
        expect(screen.queryByRole('heading', { name: /Lời mời kết bạn/ })).not.toBeInTheDocument();
        expect(screen.getByRole('heading', { name: 'Lan Chi' })).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Thả biểu cảm' }));
        const picker = screen.getByRole('toolbar', { name: 'Chọn biểu cảm' });
        fireEvent.click(within(picker).getByRole('button', { name: 'Thả biểu cảm Thích' }));

        await act(async () => {
            streamController?.enqueue(
                encoder.encode(
                    'id: 2\nevent: friend_reaction\ndata: {"type":"friend_reaction","friendship_id":"fr_1","message_id":"fmsg_1","reactions":[{"emoji":"😂","count":1,"reacted_by_me":false}],"created_at":"2026-12-08T05:06:00Z"}\n\n',
                ),
            );
            await Promise.resolve();
            await Promise.resolve();
        });

        await act(async () => {
            rejectReaction(new ApiError(500, 'server', 'Lỗi'));
            await Promise.resolve();
            await Promise.resolve();
        });
        expect(screen.getByRole('button', { name: 'Haha' })).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: /Thích/ })).not.toBeInTheDocument();

        const composer = screen.getByLabelText('Nhắn tin cho bạn bè');
        fireEvent.change(composer, { target: { value: 'Tin trước khi hủy' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));

        fireEvent.click(screen.getByRole('button', { name: 'Thông tin bạn bè' }));
        const infoDialog = await screen.findByRole('dialog', { name: 'Thông tin bạn bè' });
        fireEvent.click(within(infoDialog).getByRole('button', { name: /Hủy kết bạn/ }));
        const confirmGroup = within(infoDialog).getByRole('group', { name: 'Xác nhận hủy kết bạn' });
        fireEvent.click(within(confirmGroup).getByRole('button', { name: 'Hủy kết bạn' }));

        expect(await screen.findByLabelText('Soạn tin nhắn')).toBeInTheDocument();

        await act(async () => {
            resolveLateSend({
                id: 'fmsg_late_after_unfriend',
                friendship_id: 'fr_1',
                is_mine: true,
                sender_name: 'Minh An',
                body: 'Tin trước khi hủy',
                created_at: '2026-12-08T06:05:00Z',
            });
            await Promise.resolve();
            await Promise.resolve();
        });
        expect(screen.queryByText('Tin trước khi hủy')).not.toBeInTheDocument();
    });

    it('delays fallback polling during 2.5s SSE connect grace window and evicts LRU thread cache beyond 20 threads', async () => {
        vi.useFakeTimers();
        vi.spyOn(apiClient, 'getToken').mockReturnValue('sse_student_token');
        const manyFriends: FriendEntry[] = Array.from({ length: 21 }, (_, index) => ({
            friendship_id: `fr_lru_${index + 1}`,
            friend_code: `FR-LRU${String(index + 1).padStart(2, '0')}`,
            display_name: `Bạn ${String(index + 1).padStart(2, '0')}`,
            status: 'accepted',
            created_at: '2026-12-06T06:00:00Z',
            updated_at: `2026-12-07T06:${String(index).padStart(2, '0')}:00Z`,
        }));
        const listFriendsSpy = vi.spyOn(apiClient, 'listFriends').mockResolvedValue(manyFriends);
        const listMessagesSpy = vi
            .spyOn(apiClient, 'listFriendMessages')
            .mockImplementation(async (friendshipId) => ({
                friendship:
                    manyFriends.find((entry) => entry.friendship_id === friendshipId) ??
                    manyFriends[0],
                messages: [
                    {
                        id: `msg_${friendshipId}`,
                        friendship_id: friendshipId,
                        is_mine: false,
                        sender_name: 'Bạn',
                        body: `Nội dung ${friendshipId}`,
                        created_at: '2026-12-07T06:00:00Z',
                    },
                ],
            }));

        vi.spyOn(globalThis, 'fetch').mockImplementation(
            () => new Promise<Response>(() => {}),
        );

        try {
            render(
                <FriendsView
                    user={studentUser}
                    initialFriendId="fr_lru_1"
                    refreshNonce={0}
                    onLock={vi.fn()}
                    onOpenProfile={vi.fn()}
                    onOpenScanner={vi.fn()}
                    onSearchCode={vi.fn()}
                />,
            );

            await act(async () => {
                await Promise.resolve();
                await Promise.resolve();
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(1);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(2_400);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(1);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(100);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(1);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(4_000);
            });
            expect(listFriendsSpy).toHaveBeenCalledTimes(2);

            const threadList = screen.getByRole('region', { name: 'Danh sách trò chuyện' });
            for (let index = 2; index <= 21; index += 1) {
                const label = `Bạn ${String(index).padStart(2, '0')}`;
                fireEvent.click(getFriendThreadButton(threadList, label));
                await act(async () => {
                    await Promise.resolve();
                    await Promise.resolve();
                });
            }

            const callsForThreadOneBeforeReturn = listMessagesSpy.mock.calls.filter(
                (call) => call[0] === 'fr_lru_1',
            ).length;
            fireEvent.click(getFriendThreadButton(threadList, 'Bạn 01'));
            await act(async () => {
                await Promise.resolve();
                await Promise.resolve();
            });
            const callsForThreadOneAfterReturn = listMessagesSpy.mock.calls.filter(
                (call) => call[0] === 'fr_lru_1',
            ).length;
            expect(callsForThreadOneAfterReturn).toBe(callsForThreadOneBeforeReturn + 1);
            expect(listMessagesSpy).toHaveBeenLastCalledWith(
                'fr_lru_1',
                100,
                expect.any(AbortSignal),
            );
        } finally {
            vi.useRealTimers();
        }
    });

    it('recalls own recent friend message after confirmation, hides recall on peer/expired messages, and applies live SSE recall updates', async () => {
        const nowMs = Date.now();
        const expiredIso = new Date(nowMs - 20 * 60 * 1000).toISOString();
        const peerRecentIso = new Date(nowMs - 2 * 60 * 1000).toISOString();
        const ownRecentIso = new Date(nowMs - 30 * 1000).toISOString();
        const recalledAtIso = new Date(nowMs).toISOString();

        const recallFriend: FriendEntry = {
            ...acceptedFriend,
            last_message_body: 'Tin vừa gửi của mình',
            last_message_at: ownRecentIso,
            updated_at: ownRecentIso,
        };
        const threadMessages: FriendMessage[] = [
            {
                id: 'fmsg_old_mine',
                friendship_id: 'fr_1',
                is_mine: true,
                sender_name: 'Minh An',
                body: 'Tin cũ quá 15 phút',
                created_at: expiredIso,
            },
            {
                id: 'fmsg_peer_recent',
                friendship_id: 'fr_1',
                is_mine: false,
                sender_name: 'Lan Chi',
                body: 'Tin gần đây của bạn',
                created_at: peerRecentIso,
            },
            {
                id: 'fmsg_mine_recent',
                friendship_id: 'fr_1',
                is_mine: true,
                sender_name: 'Minh An',
                body: 'Tin vừa gửi của mình',
                created_at: ownRecentIso,
                reactions: [{ emoji: '👍', count: 1, reacted_by_me: false }],
            },
        ];

        vi.spyOn(apiClient, 'getToken').mockReturnValue('sse_recall_token');
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([recallFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: recallFriend,
            messages: threadMessages,
        });
        const recallSpy = vi.spyOn(apiClient, 'recallFriendMessage').mockResolvedValue({
            id: 'fmsg_mine_recent',
            friendship_id: 'fr_1',
            is_mine: true,
            sender_name: 'Minh An',
            body: '',
            created_at: ownRecentIso,
            recalled: true,
            recalled_at: recalledAtIso,
        });

        let streamController: ReadableStreamDefaultController<Uint8Array> | null = null;
        const encoder = new TextEncoder();
        vi.spyOn(globalThis, 'fetch').mockImplementation(async () => {
            const stream = new ReadableStream<Uint8Array>({
                start(controller) {
                    streamController = controller;
                },
            });
            return new Response(stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        expect(await screen.findByText('Tin vừa gửi của mình', { selector: 'p' })).toBeInTheDocument();
        await waitFor(() => {
            expect(streamController).not.toBeNull();
        });

        const message = screen.getByText('Tin vừa gửi của mình', { selector: 'p' });
        const row = message.closest('.st-friends-message') as HTMLElement;
        const options = within(row).getByRole('button', { name: 'Tùy chọn tin nhắn' });
        expect(screen.queryByRole('button', { name: 'Thu hồi tin nhắn' })).not.toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Thích' })).toBeInTheDocument();

        fireEvent.click(options);
        fireEvent.click(within(row).getByRole('button', { name: 'Thu hồi tin nhắn' }));
        const cancelDialog = await screen.findByRole('dialog', { name: 'Thu hồi tin nhắn?' });
        fireEvent.click(within(cancelDialog).getByRole('button', { name: 'Giữ lại' }));
        expect(recallSpy).not.toHaveBeenCalled();

        fireEvent.click(options);
        fireEvent.click(within(row).getByRole('button', { name: 'Thu hồi tin nhắn' }));
        const confirmDialog = await screen.findByRole('dialog', { name: 'Thu hồi tin nhắn?' });
        fireEvent.click(within(confirmDialog).getByRole('button', { name: 'Thu hồi' }));

        await waitFor(() => {
            expect(recallSpy).toHaveBeenCalledWith('fr_1', 'fmsg_mine_recent');
        });
        expect(screen.queryByText('Tin vừa gửi của mình', { selector: 'p' })).not.toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Thích' })).not.toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Thu hồi tin nhắn' })).not.toBeInTheDocument();
        expect(screen.getAllByText('Tin nhắn đã được thu hồi').length).toBeGreaterThanOrEqual(2);

        await act(async () => {
            streamController?.enqueue(
                encoder.encode(
                    `id: 10\nevent: friend_message_recalled\ndata: ${JSON.stringify({
                        type: 'friend_message_recalled',
                        friendship_id: 'fr_1',
                        message_id: 'fmsg_peer_recent',
                        message: {
                            id: 'fmsg_peer_recent',
                            friendship_id: 'fr_1',
                            is_mine: false,
                            sender_name: 'Lan Chi',
                            body: '',
                            created_at: peerRecentIso,
                            recalled: true,
                            recalled_at: recalledAtIso,
                        },
                        is_latest_message: false,
                        recalled_at: recalledAtIso,
                        created_at: recalledAtIso,
                    })}\n\n`,
                ),
            );
            await Promise.resolve();
            await Promise.resolve();
        });

        expect(screen.queryByText('Tin gần đây của bạn', { selector: 'p' })).not.toBeInTheDocument();
        expect(screen.getAllByText('Tin nhắn đã được thu hồi', { selector: 'p' })).toHaveLength(2);
    });

    it('loads older messages with beforeId pagination and stops when has_more is false', async () => {
        vi.spyOn(apiClient, 'getToken').mockReturnValue('tok_older');
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        const listMessagesSpy = vi
            .spyOn(apiClient, 'listFriendMessages')
            .mockResolvedValueOnce({
                friendship: acceptedFriend,
                messages: [
                    {
                        id: 'fmsg_newest',
                        friendship_id: 'fr_1',
                        is_mine: false,
                        sender_name: 'Lan Chi',
                        body: 'Tin nhắn mới hơn',
                        created_at: '2026-12-07T06:05:00Z',
                    },
                ],
                has_more: true,
            })
            .mockResolvedValueOnce({
                friendship: acceptedFriend,
                messages: [
                    {
                        id: 'fmsg_oldest',
                        friendship_id: 'fr_1',
                        is_mine: true,
                        sender_name: 'Minh An',
                        body: 'Tin nhắn cũ từ trước',
                        created_at: '2026-12-07T05:00:00Z',
                    },
                ],
                has_more: false,
            });

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        expect(await screen.findByText('Tin nhắn mới hơn', { selector: 'p' })).toBeInTheDocument();
        const olderBtn = screen.getByRole('button', { name: 'Tải tin nhắn cũ hơn' });
        fireEvent.click(olderBtn);

        expect(await screen.findByText('Tin nhắn cũ từ trước', { selector: 'p' })).toBeInTheDocument();
        expect(listMessagesSpy).toHaveBeenNthCalledWith(
            2,
            'fr_1',
            100,
            expect.any(AbortSignal),
            { beforeId: 'fmsg_newest' },
        );
        expect(screen.queryByRole('button', { name: 'Tải tin nhắn cũ hơn' })).not.toBeInTheDocument();

        const olderBubble = screen.getByText('Tin nhắn cũ từ trước', { selector: 'p' });
        const newerBubble = screen.getByText('Tin nhắn mới hơn', { selector: 'p' });
        expect(
            Boolean(olderBubble.compareDocumentPosition(newerBubble) & Node.DOCUMENT_POSITION_FOLLOWING),
        ).toBe(true);
    });

    it('preserves concurrent peer SSE reactions when an older optimistic reaction HTTP response resolves', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
            has_more: false,
        });
        let resolveReaction!: (value: {
            friendship_id: string;
            message_id: string;
            my_reaction?: string;
            reactions: { emoji: string; count: number; reacted_by_me: boolean }[];
        }) => void;
        vi.spyOn(apiClient, 'toggleFriendMessageReaction').mockImplementationOnce(
            () =>
                new Promise((resolve) => {
                    resolveReaction = resolve;
                }),
        );

        let sseListener: { onEvent: (event: FriendSSEEvent) => void; onResync?: () => void } | null = null;
        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
                externalSseEnabled
                externalSseConnected
                registerExternalFriendSse={(listener) => {
                    sseListener = listener;
                }}
            />,
        );

        expect(await screen.findByText('Chào cậu nhé', { selector: 'p' })).toBeInTheDocument();
        fireEvent.doubleClick(screen.getByText('Chào cậu nhé', { selector: 'p' }));
        expect(screen.getByRole('button', { name: 'Yêu thích, bạn đã chọn' })).toBeInTheDocument();

        act(() => {
            sseListener?.onEvent({
                type: 'friend_reaction',
                friendship_id: 'fr_1',
                message_id: 'fmsg_1',
                reactions: [
                    { emoji: '❤️', count: 1, reacted_by_me: true },
                    { emoji: '😂', count: 1, reacted_by_me: false },
                ],
                created_at: '2026-12-08T06:01:00Z',
            });
        });

        await act(async () => {
            resolveReaction({
                friendship_id: 'fr_1',
                message_id: 'fmsg_1',
                my_reaction: '❤️',
                reactions: [{ emoji: '❤️', count: 1, reacted_by_me: true }],
            });
            await Promise.resolve();
        });

        expect(screen.getByRole('button', { name: 'Yêu thích, bạn đã chọn' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Haha' })).toBeInTheDocument();
    });

    it('saves blocked message text into draftsByFriend when profanity_blocked resolves after switching threads', async () => {
        const secondFriend: FriendEntry = {
            ...acceptedFriend,
            friendship_id: 'fr_2',
            friend_code: 'FR-MINH9',
            display_name: 'Gia Minh',
        };
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend, secondFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockImplementation(async (friendshipId) => ({
            friendship: friendshipId === 'fr_1' ? acceptedFriend : secondFriend,
            messages: friendshipId === 'fr_1' ? initialMessages : [],
            has_more: false,
        }));
        let rejectSend!: (reason?: unknown) => void;
        vi.spyOn(apiClient, 'sendFriendMessage').mockImplementationOnce(
            () =>
                new Promise<never>((_resolve, reject) => {
                    rejectSend = reject;
                }),
        );

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        const composer = (await screen.findByLabelText('Nhắn tin cho bạn bè')) as HTMLTextAreaElement;
        fireEvent.change(composer, { target: { value: 'Tin bị chặn khi chuyển khung chat' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));

        fireEvent.click(await screen.findByRole('button', { name: /Gia Minh/ }));
        await waitFor(() => {
            expect(screen.getByRole('heading', { name: 'Gia Minh' })).toBeInTheDocument();
        });

        await act(async () => {
            rejectSend(
                new ApiError(
                    422,
                    'profanity_blocked',
                    'Tin nhắn chứa từ ngữ tục tĩu hoặc không phù hợp nên không thể gửi.',
                    'profanity',
                    undefined,
                    'profanity_blocked',
                ),
            );
            await Promise.resolve();
        });

        fireEvent.click(screen.getByRole('button', { name: /Lan Chi/ }));
        const restoredComposer = (await screen.findByLabelText(
            'Nhắn tin cho bạn bè',
        )) as HTMLTextAreaElement;
        expect(restoredComposer.value).toBe('Tin bị chặn khi chuyển khung chat');
    });

    it('does not mark a message failed when SSE confirms delivery before the send HTTP call drops', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
            has_more: false,
        });
        let rejectSend!: (reason?: unknown) => void;
        vi.spyOn(apiClient, 'sendFriendMessage').mockImplementationOnce(
            () =>
                new Promise<never>((_resolve, reject) => {
                    rejectSend = reject;
                }),
        );

        let sseListener: { onEvent: (event: FriendSSEEvent) => void; onResync?: () => void } | null = null;
        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
                externalSseEnabled
                externalSseConnected
                registerExternalFriendSse={(listener) => {
                    sseListener = listener;
                }}
            />,
        );

        const composer = (await screen.findByLabelText('Nhắn tin cho bạn bè')) as HTMLTextAreaElement;
        fireEvent.change(composer, { target: { value: 'Tin nhắn đến qua SSE trước' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));

        act(() => {
            sseListener?.onEvent({
                type: 'friend_message',
                friendship_id: 'fr_1',
                message: {
                    id: 'fmsg_sse_confirmed',
                    friendship_id: 'fr_1',
                    is_mine: true,
                    sender_name: 'Minh An',
                    body: 'Tin nhắn đến qua SSE trước',
                    created_at: '2026-12-08T06:02:00Z',
                },
                created_at: '2026-12-08T06:02:00Z',
            });
        });

        await act(async () => {
            rejectSend(new ApiError(0, 'network', 'Mất kết nối mạng.'));
            await Promise.resolve();
        });

        expect(screen.getAllByText('Tin nhắn đến qua SSE trước', { selector: 'p' })).toHaveLength(1);
        expect(screen.queryByRole('button', { name: 'Gửi lại' })).not.toBeInTheDocument();
    });

    it('updates hasMoreMessages to true when a later full-window resync reports has_more after an initial short load', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages')
            .mockResolvedValueOnce({
                friendship: acceptedFriend,
                messages: initialMessages,
                has_more: false,
            })
            .mockResolvedValueOnce({
                friendship: acceptedFriend,
                messages: [
                    {
                        id: 'fmsg_recent_101',
                        friendship_id: 'fr_1',
                        is_mine: false,
                        sender_name: 'Lan Chi',
                        body: 'Tin nhắn sau khi vượt quá 100',
                        created_at: '2026-12-08T09:00:00Z',
                    },
                ],
                has_more: true,
            });

        let sseListener: { onEvent: (event: FriendSSEEvent) => void; onResync?: () => void } | null = null;
        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
                externalSseEnabled
                externalSseConnected
                registerExternalFriendSse={(listener) => {
                    sseListener = listener;
                }}
            />,
        );

        expect(await screen.findByText('Chào cậu nhé', { selector: 'p' })).toBeInTheDocument();
        expect(screen.queryByRole('button', { name: 'Tải tin nhắn cũ hơn' })).not.toBeInTheDocument();

        act(() => {
            sseListener?.onResync?.();
        });

        expect(await screen.findByText('Tin nhắn sau khi vượt quá 100', { selector: 'p' })).toBeInTheDocument();
        expect(screen.getByRole('button', { name: 'Tải tin nhắn cũ hơn' })).toBeInTheDocument();
    });

    it('preserves the AI companion conversation when switching AI -> Friend -> AI', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
            has_more: false,
        });
        vi.spyOn(apiClient, 'aiTurn').mockResolvedValue({
            session_id: 'sess_keep',
            reply: 'Mình vẫn nhớ cuộc trò chuyện này.',
            level: 'green',
            flow: 'auto',
            turn: 1,
            max_turns: 12,
            turn_limit_reached: false,
            suggest_counselor: false,
            create_red_case: false,
        });

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="__ai_companion__"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        const aiInput = await screen.findByRole('textbox', { name: 'Soạn tin nhắn' });
        fireEvent.change(aiInput, { target: { value: 'Giữ lại giúp mình nhé' } });
        fireEvent.keyDown(aiInput, { key: 'Enter' });
        expect(await screen.findByText('Mình vẫn nhớ cuộc trò chuyện này.')).toBeInTheDocument();

        const friendRow = await screen.findByRole('button', { name: /Lan Chi/i });
        fireEvent.click(friendRow);
        expect(await screen.findByText('Chào cậu nhé', { selector: 'p' })).toBeInTheDocument();

        const aiRow = screen.getByRole('button', { name: /AI đồng hành/i });
        fireEvent.click(aiRow);
        expect(await screen.findByText('Mình vẫn nhớ cuộc trò chuyện này.')).toBeInTheDocument();
    });

    it('ignores late handleUnfriend completion safely after FriendsView unmounts', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
            has_more: false,
        });
        let rejectDelete!: (error: unknown) => void;
        vi.spyOn(apiClient, 'deleteFriendship').mockImplementation(
            () =>
                new Promise<{ status: string }>((_resolve, reject) => {
                    rejectDelete = reject;
                }),
        );

        const view = render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
            />,
        );

        const profileTrigger = await screen.findByRole('button', { name: 'Thông tin bạn bè' });
        fireEvent.click(profileTrigger);
        const profileDialog = await screen.findByRole('dialog', { name: 'Thông tin bạn bè' });
        fireEvent.click(within(profileDialog).getByRole('button', { name: /Hủy kết bạn/ }));
        const confirmGroup = within(profileDialog).getByRole('group', { name: 'Xác nhận hủy kết bạn' });
        fireEvent.click(within(confirmGroup).getByRole('button', { name: 'Hủy kết bạn' }));

        view.unmount();
        await act(async () => {
            rejectDelete(new ApiError(500, 'server', 'Lỗi máy chủ'));
            await Promise.resolve();
        });
    });

    it('runs external SSE onResync synchronously before externalSseConnected updates and invalidates background thread caches on SSE resync event', async () => {
        const secondFriend: FriendEntry = {
            friendship_id: 'fr_2',
            friend_code: 'FR-MIN99',
            display_name: 'Minh Khôi',
            status: 'accepted',
            last_message_body: 'Tin ban đầu bạn 2',
            last_message_at: '2026-12-07T06:05:00Z',
            created_at: '2026-12-06T06:05:00Z',
            updated_at: '2026-12-07T06:05:00Z',
        };
        let friendTwoMessages: FriendMessage[] = [
            {
                id: 'fmsg_2_initial',
                friendship_id: 'fr_2',
                is_mine: false,
                sender_name: 'Minh Khôi',
                body: 'Tin ban đầu bạn 2',
                created_at: '2026-12-07T06:05:00Z',
            },
        ];

        const listFriendsSpy = vi
            .spyOn(apiClient, 'listFriends')
            .mockResolvedValue([acceptedFriend, secondFriend]);
        const listMessagesSpy = vi
            .spyOn(apiClient, 'listFriendMessages')
            .mockImplementation(async (friendshipId) => {
                if (friendshipId === 'fr_2') {
                    return {
                        friendship: secondFriend,
                        messages: [...friendTwoMessages],
                        has_more: false,
                    };
                }
                return {
                    friendship: acceptedFriend,
                    messages: [...initialMessages],
                    has_more: false,
                };
            });

        let sseListener: { onEvent: (event: FriendSSEEvent) => void; onResync?: () => void } | null = null;
        const { rerender } = render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
                externalSseEnabled
                externalSseConnected={false}
                registerExternalFriendSse={(listener) => {
                    sseListener = listener;
                }}
            />,
        );

        expect(await screen.findByText('Chào cậu nhé', { selector: 'p' })).toBeInTheDocument();
        expect(listFriendsSpy).toHaveBeenCalledTimes(1);
        expect(listMessagesSpy).toHaveBeenCalledTimes(1);

        act(() => {
            sseListener?.onResync?.();
        });
        await waitFor(() => {
            expect(listFriendsSpy).toHaveBeenCalledTimes(2);
            expect(listMessagesSpy).toHaveBeenCalledTimes(2);
        });

        rerender(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
                externalSseEnabled
                externalSseConnected={true}
                registerExternalFriendSse={(listener) => {
                    sseListener = listener;
                }}
            />,
        );

        fireEvent.click(screen.getByRole('button', { name: /Minh Khôi/i }));
        expect(await screen.findByText('Tin ban đầu bạn 2', { selector: 'p' })).toBeInTheDocument();
        expect(listMessagesSpy).toHaveBeenCalledTimes(3);

        fireEvent.click(screen.getByRole('button', { name: /Lan Chi/i }));
        expect(await screen.findByText('Chào cậu nhé', { selector: 'p' })).toBeInTheDocument();
        const callsBeforeResyncEvent = listMessagesSpy.mock.calls.length;

        friendTwoMessages = [
            ...friendTwoMessages,
            {
                id: 'fmsg_2_after_resync',
                friendship_id: 'fr_2',
                is_mine: false,
                sender_name: 'Minh Khôi',
                body: 'Tin mới sau resync',
                created_at: '2026-12-08T10:00:00Z',
            },
        ];

        act(() => {
            sseListener?.onEvent({
                type: 'resync',
                created_at: '2026-12-08T10:00:05Z',
            });
        });

        await waitFor(() => {
            expect(listMessagesSpy.mock.calls.length).toBeGreaterThan(callsBeforeResyncEvent);
        });

        fireEvent.click(screen.getByRole('button', { name: /Minh Khôi/i }));
        expect(await screen.findByText('Tin mới sau resync', { selector: 'p' })).toBeInTheDocument();
    });

    it('releases stale ScreenWakeLock sentinels across visibility races and re-acquires after OS release', async () => {
        const originalWakeLock = Object.getOwnPropertyDescriptor(navigator, 'wakeLock');
        const originalHidden = Object.getOwnPropertyDescriptor(document, 'hidden');
        let isHidden = false;
        Object.defineProperty(document, 'hidden', {
            configurable: true,
            get: () => isHidden,
        });

        type MockSentinel = {
            released: boolean;
            release: ReturnType<typeof vi.fn>;
            addEventListener: ReturnType<typeof vi.fn>;
            removeEventListener: ReturnType<typeof vi.fn>;
            triggerRelease: () => void;
        };
        const createSentinel = (): MockSentinel => {
            const releaseListeners = new Set<() => void>();
            const sentinel: MockSentinel = {
                released: false,
                release: vi.fn(async () => {
                    sentinel.released = true;
                }),
                addEventListener: vi.fn((type: string, cb: () => void) => {
                    if (type === 'release') {
                        releaseListeners.add(cb);
                    }
                }),
                removeEventListener: vi.fn((type: string, cb: () => void) => {
                    if (type === 'release') {
                        releaseListeners.delete(cb);
                    }
                }),
                triggerRelease: () => {
                    sentinel.released = true;
                    for (const listener of releaseListeners) {
                        listener();
                    }
                },
            };
            return sentinel;
        };

        const sentinel1 = createSentinel();
        const sentinel2 = createSentinel();
        const sentinel3 = createSentinel();
        let resolveFirst!: (sentinel: MockSentinel) => void;
        let resolveSecond!: (sentinel: MockSentinel) => void;
        const requestSpy = vi
            .fn()
            .mockImplementationOnce(
                () =>
                    new Promise<MockSentinel>((resolve) => {
                        resolveFirst = resolve;
                    }),
            )
            .mockImplementationOnce(
                () =>
                    new Promise<MockSentinel>((resolve) => {
                        resolveSecond = resolve;
                    }),
            )
            .mockResolvedValueOnce(sentinel3);

        Object.defineProperty(navigator, 'wakeLock', {
            configurable: true,
            value: { request: requestSpy },
        });

        try {
            const view = render(
                <ProfileSheet user={studentUser} initialShowQR onClose={vi.fn()} />,
            );
            expect(requestSpy).toHaveBeenCalledTimes(1);

            isHidden = true;
            document.dispatchEvent(new Event('visibilitychange'));
            isHidden = false;
            document.dispatchEvent(new Event('visibilitychange'));
            expect(requestSpy).toHaveBeenCalledTimes(2);

            await act(async () => {
                resolveFirst(sentinel1);
                await Promise.resolve();
            });
            expect(sentinel1.release).toHaveBeenCalledTimes(1);

            await act(async () => {
                resolveSecond(sentinel2);
                await Promise.resolve();
            });
            expect(sentinel2.release).not.toHaveBeenCalled();

            sentinel2.triggerRelease();
            document.dispatchEvent(new Event('visibilitychange'));
            await waitFor(() => {
                expect(requestSpy).toHaveBeenCalledTimes(3);
            });

            view.unmount();
            expect(sentinel3.release).toHaveBeenCalledTimes(1);
        } finally {
            if (originalWakeLock) {
                Object.defineProperty(navigator, 'wakeLock', originalWakeLock);
            } else {
                Reflect.deleteProperty(navigator, 'wakeLock');
            }
            if (originalHidden) {
                Object.defineProperty(document, 'hidden', originalHidden);
            } else {
                Reflect.deleteProperty(document, 'hidden');
            }
        }
    });

    it('does not permanently disable cropped ImageBitmap decoding after a transient frame error', async () => {
        vi.useFakeTimers();
        const fakeStream = {
            getTracks: () => [{ stop: vi.fn() }],
        } as unknown as MediaStream;
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: { getUserMedia: vi.fn().mockResolvedValue(fakeStream) },
        });

        let messageListener: ((event: MessageEvent) => void) | null = null;
        class FakeBitmapWorker {
            addEventListener(type: string, listener: (event: MessageEvent) => void) {
                if (type === 'message') {
                    messageListener = listener;
                }
            }
            postMessage(data: Record<string, unknown>) {
                if (data.type === 'warmup') {
                    queueMicrotask(() => {
                        messageListener?.({
                            data: { type: 'ready', supportsOffscreenCanvas: true },
                        } as MessageEvent);
                    });
                } else if (data.type === 'decode' || data.type === 'decodeBitmap') {
                    queueMicrotask(() => {
                        messageListener?.({
                            data: { type: 'result', id: data.id, data: null },
                        } as MessageEvent);
                    });
                }
            }
            terminate = vi.fn();
        }

        const bitmapCalls: number[] = [];
        let callIndex = 0;
        const createImageBitmapSpy = vi.fn(async (...args: unknown[]) => {
            bitmapCalls.push(args.length);
            callIndex += 1;
            if (callIndex <= 2) {
                throw new DOMException('Transient frame error', 'InvalidStateError');
            }
            return { width: 320, height: 320, close: vi.fn() } as unknown as ImageBitmap;
        });

        const originalWorker = (globalThis as unknown as { Worker?: unknown }).Worker;
        const originalCreateImageBitmap = (
            globalThis as unknown as { createImageBitmap?: unknown }
        ).createImageBitmap;
        const originalBarcodeDetector = (window as unknown as { BarcodeDetector?: unknown })
            .BarcodeDetector;
        Object.defineProperty(globalThis, 'Worker', {
            configurable: true,
            writable: true,
            value: FakeBitmapWorker,
        });
        Object.defineProperty(globalThis, 'createImageBitmap', {
            configurable: true,
            writable: true,
            value: createImageBitmapSpy,
        });
        Reflect.deleteProperty(window, 'BarcodeDetector');

        const getContextSpy = vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(
            () =>
                ({
                    drawImage: vi.fn(),
                    getImageData: (_x: number, _y: number, width: number, height: number) => ({
                        data: new Uint8ClampedArray(width * height * 4),
                        width,
                        height,
                    }),
                }) as unknown as CanvasRenderingContext2D,
        );

        try {
            const view = render(
                <QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={vi.fn()} />,
            );
            const video = document.querySelector('video')!;
            Object.defineProperty(video, 'readyState', { configurable: true, value: 4 });
            Object.defineProperty(video, 'videoWidth', { configurable: true, value: 1280 });
            Object.defineProperty(video, 'videoHeight', { configurable: true, value: 720 });

            await act(async () => {
                await Promise.resolve();
                await Promise.resolve();
                await Promise.resolve();
            });
            await act(async () => {
                await vi.advanceTimersByTimeAsync(120);
            });

            expect(bitmapCalls.length).toBeGreaterThanOrEqual(3);
            expect(bitmapCalls[0]).toBe(6);
            expect(bitmapCalls[1]).toBe(1);
            expect(bitmapCalls[2]).toBe(6);
            view.unmount();
        } finally {
            vi.useRealTimers();
            getContextSpy.mockRestore();
            if (originalWorker === undefined) {
                Reflect.deleteProperty(globalThis, 'Worker');
            } else {
                Object.defineProperty(globalThis, 'Worker', {
                    configurable: true,
                    writable: true,
                    value: originalWorker,
                });
            }
            if (originalCreateImageBitmap === undefined) {
                Reflect.deleteProperty(globalThis, 'createImageBitmap');
            } else {
                Object.defineProperty(globalThis, 'createImageBitmap', {
                    configurable: true,
                    writable: true,
                    value: originalCreateImageBitmap,
                });
            }
            if (originalBarcodeDetector !== undefined) {
                Object.defineProperty(window, 'BarcodeDetector', {
                    configurable: true,
                    writable: true,
                    value: originalBarcodeDetector,
                });
            }
        }
    });

    it('keeps QR worker scan backoff monotonically non-decreasing for slow frames and decays smoothly on fast frames', () => {
        const slowElapsedValues = [56, 60, 140, 150, 200, 300, 500];
        let targetIntervalMs = 55;
        let previousDelayMs = 0;
        const delays: number[] = [];

        for (const elapsedMs of slowElapsedValues) {
            const result = computeWorkerScanDelay(elapsedMs, targetIntervalMs);
            expect(result.nextDelayMs).toBeGreaterThanOrEqual(previousDelayMs);
            expect(result.nextDelayMs).toBeGreaterThanOrEqual(16);
            expect(result.nextDelayMs).toBeLessThanOrEqual(220);
            expect(result.workerTargetIntervalMs).toBeLessThanOrEqual(220);
            previousDelayMs = result.nextDelayMs;
            targetIntervalMs = result.workerTargetIntervalMs;
            delays.push(result.nextDelayMs);
        }

        expect(delays).toEqual([28, 30, 70, 75, 100, 150, 220]);
        expect(targetIntervalMs).toBe(220);

        const decayedTargets: number[] = [];
        for (let step = 0; step < 8; step += 1) {
            const result = computeWorkerScanDelay(20, targetIntervalMs);
            targetIntervalMs = result.workerTargetIntervalMs;
            decayedTargets.push(targetIntervalMs);
            expect(result.nextDelayMs).toBe(Math.max(0, targetIntervalMs - 20));
        }

        expect(decayedTargets).toEqual([176, 141, 113, 90, 72, 58, 55, 55]);
    });

    it('retries cropped ImageBitmap after transient InvalidStateError even when fallback succeeds, but caches permanent NotSupportedError', async () => {
        vi.useFakeTimers();
        const fakeStream = {
            getTracks: () => [{ stop: vi.fn() }],
        } as unknown as MediaStream;
        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: { getUserMedia: vi.fn().mockResolvedValue(fakeStream) },
        });

        let messageListener: ((event: MessageEvent) => void) | null = null;
        class FakeBitmapWorker {
            addEventListener(type: string, listener: (event: MessageEvent) => void) {
                if (type === 'message') {
                    messageListener = listener;
                }
            }
            postMessage(data: Record<string, unknown>) {
                if (data.type === 'warmup') {
                    queueMicrotask(() => {
                        messageListener?.({
                            data: { type: 'ready', supportsOffscreenCanvas: true },
                        } as MessageEvent);
                    });
                } else if (data.type === 'decode' || data.type === 'decodeBitmap') {
                    queueMicrotask(() => {
                        messageListener?.({
                            data: { type: 'result', id: data.id, data: null },
                        } as MessageEvent);
                    });
                }
            }
            terminate = vi.fn();
        }

        const originalWorker = (globalThis as unknown as { Worker?: unknown }).Worker;
        const originalCreateImageBitmap = (
            globalThis as unknown as { createImageBitmap?: unknown }
        ).createImageBitmap;
        const originalBarcodeDetector = (window as unknown as { BarcodeDetector?: unknown })
            .BarcodeDetector;
        Object.defineProperty(globalThis, 'Worker', {
            configurable: true,
            writable: true,
            value: FakeBitmapWorker,
        });
        Reflect.deleteProperty(window, 'BarcodeDetector');

        const getContextSpy = vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation(
            () =>
                ({
                    drawImage: vi.fn(),
                    getImageData: (_x: number, _y: number, width: number, height: number) => ({
                        data: new Uint8ClampedArray(width * height * 4),
                        width,
                        height,
                    }),
                }) as unknown as CanvasRenderingContext2D,
        );

        try {
            const transientCalls: number[] = [];
            let transientIndex = 0;
            const transientBitmapFn = vi.fn(async (...args: unknown[]) => {
                transientCalls.push(args.length);
                transientIndex += 1;
                if (transientIndex === 1) {
                    throw new DOMException('Frame not ready', 'InvalidStateError');
                }
                return { width: 320, height: 320, close: vi.fn() } as unknown as ImageBitmap;
            });
            Object.defineProperty(globalThis, 'createImageBitmap', {
                configurable: true,
                writable: true,
                value: transientBitmapFn,
            });

            const firstView = render(
                <QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={vi.fn()} />,
            );
            const firstVideo = document.querySelector('video')!;
            Object.defineProperty(firstVideo, 'readyState', { configurable: true, value: 4 });
            Object.defineProperty(firstVideo, 'videoWidth', { configurable: true, value: 1280 });
            Object.defineProperty(firstVideo, 'videoHeight', { configurable: true, value: 720 });

            await act(async () => {
                await Promise.resolve();
                await Promise.resolve();
                await Promise.resolve();
            });
            await act(async () => {
                await vi.advanceTimersByTimeAsync(120);
            });

            expect(transientCalls.length).toBeGreaterThanOrEqual(3);
            expect(transientCalls[0]).toBe(6);
            expect(transientCalls[1]).toBe(1);
            expect(transientCalls[2]).toBe(6);
            firstView.unmount();

            const unsupportedCalls: number[] = [];
            const unsupportedBitmapFn = vi.fn(async (...args: unknown[]) => {
                unsupportedCalls.push(args.length);
                if (args.length === 6) {
                    throw new DOMException('Resize unsupported', 'NotSupportedError');
                }
                return { width: 1280, height: 720, close: vi.fn() } as unknown as ImageBitmap;
            });
            Object.defineProperty(globalThis, 'createImageBitmap', {
                configurable: true,
                writable: true,
                value: unsupportedBitmapFn,
            });

            const secondView = render(
                <QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={vi.fn()} />,
            );
            const secondVideo = document.querySelector('video')!;
            Object.defineProperty(secondVideo, 'readyState', { configurable: true, value: 4 });
            Object.defineProperty(secondVideo, 'videoWidth', { configurable: true, value: 1280 });
            Object.defineProperty(secondVideo, 'videoHeight', { configurable: true, value: 720 });

            await act(async () => {
                await Promise.resolve();
                await Promise.resolve();
                await Promise.resolve();
            });
            await act(async () => {
                await vi.advanceTimersByTimeAsync(120);
            });

            expect(unsupportedCalls.length).toBeGreaterThanOrEqual(3);
            expect(unsupportedCalls[0]).toBe(6);
            expect(unsupportedCalls[1]).toBe(1);
            expect(unsupportedCalls[2]).toBe(1);
            secondView.unmount();
        } finally {
            vi.useRealTimers();
            getContextSpy.mockRestore();
            if (originalWorker === undefined) {
                Reflect.deleteProperty(globalThis, 'Worker');
            } else {
                Object.defineProperty(globalThis, 'Worker', {
                    configurable: true,
                    writable: true,
                    value: originalWorker,
                });
            }
            if (originalCreateImageBitmap === undefined) {
                Reflect.deleteProperty(globalThis, 'createImageBitmap');
            } else {
                Object.defineProperty(globalThis, 'createImageBitmap', {
                    configurable: true,
                    writable: true,
                    value: originalCreateImageBitmap,
                });
            }
            if (originalBarcodeDetector !== undefined) {
                Object.defineProperty(window, 'BarcodeDetector', {
                    configurable: true,
                    writable: true,
                    value: originalBarcodeDetector,
                });
            }
        }
    });

    it('coalesces entering-animation timers into one earliest-expiry timeout and handles active/background SSE reaction & recall updates', async () => {
        vi.useFakeTimers();
        const secondFriend: FriendEntry = {
            friendship_id: 'fr_2',
            friend_code: 'FR-NAM22',
            display_name: 'Hải Nam',
            status: 'accepted',
            last_message_body: 'Xin chào',
            last_message_at: '2026-12-07T05:00:00Z',
            created_at: '2026-12-06T05:00:00Z',
            updated_at: '2026-12-07T05:00:00Z',
        };
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend, secondFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockImplementation(async (friendshipId) => {
            if (friendshipId === 'fr_1') {
                return {
                    friendship: acceptedFriend,
                    messages: initialMessages,
                };
            }
            return {
                friendship: secondFriend,
                messages: [
                    {
                        id: 'fmsg_bg_1',
                        friendship_id: 'fr_2',
                        is_mine: false,
                        sender_name: 'Hải Nam',
                        body: 'Tin nhắn nền',
                        created_at: '2026-12-07T05:00:00Z',
                    },
                ],
            };
        });

        let registeredSse: { onEvent: (event: FriendSSEEvent) => void; onResync?: () => void } | null = null;
        const fakeSetTimeout = window.setTimeout;
        const recordedTimeouts: Array<[TimerHandler, number | undefined]> = [];
        window.setTimeout = ((handler: TimerHandler, timeout?: number, ...args: unknown[]) => {
            recordedTimeouts.push([handler, timeout]);
            return fakeSetTimeout(handler, timeout, ...args);
        }) as typeof window.setTimeout;

        try {
            const view = render(
                <FriendsView
                    user={studentUser}
                    initialFriendId="fr_1"
                    refreshNonce={0}
                    onLock={vi.fn()}
                    onOpenProfile={vi.fn()}
                    onOpenScanner={vi.fn()}
                    onSearchCode={vi.fn()}
                    externalSseEnabled
                    externalSseConnected
                    registerExternalFriendSse={(listener) => {
                        registeredSse = listener;
                    }}
                />,
            );

            await act(async () => {
                await Promise.resolve();
                await Promise.resolve();
            });
            expect(screen.getAllByText('Chào cậu nhé').length).toBeGreaterThan(0);

            const countEnteringTimers = () =>
                recordedTimeouts.filter((call) => call[1] === 320).length;
            const baselineTimers = countEnteringTimers();

            await act(async () => {
                for (let index = 1; index <= 5; index += 1) {
                    registeredSse?.onEvent({
                        type: 'friend_message',
                        friendship_id: 'fr_1',
                        message: {
                            id: `fmsg_burst_${index}`,
                            friendship_id: 'fr_1',
                            is_mine: false,
                            sender_name: 'Lan Chi',
                            body: `Tin burst ${index}`,
                            created_at: `2026-12-07T06:01:0${index}Z`,
                        },
                        created_at: `2026-12-07T06:01:0${index}Z`,
                    });
                }
            });

            expect(countEnteringTimers() - baselineTimers).toBe(1);
            expect(document.querySelectorAll('.st-friends-bubble-row.is-entering')).toHaveLength(5);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(100);
            });

            const beforeStaggeredTimers = recordedTimeouts.length;
            await act(async () => {
                registeredSse?.onEvent({
                    type: 'friend_message',
                    friendship_id: 'fr_1',
                    message: {
                        id: 'fmsg_burst_6',
                        friendship_id: 'fr_1',
                        is_mine: false,
                        sender_name: 'Lan Chi',
                        body: 'Tin burst 6',
                        created_at: '2026-12-07T06:01:10Z',
                    },
                    created_at: '2026-12-07T06:01:10Z',
                });
            });
            expect(
                recordedTimeouts
                    .slice(beforeStaggeredTimers)
                    .filter((call) => call[1] === 320),
            ).toHaveLength(0);
            expect(document.querySelectorAll('.st-friends-bubble-row.is-entering')).toHaveLength(6);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(220);
            });
            expect(document.querySelectorAll('.st-friends-bubble-row.is-entering')).toHaveLength(1);

            await act(async () => {
                await vi.advanceTimersByTimeAsync(100);
            });
            expect(document.querySelectorAll('.st-friends-bubble-row.is-entering')).toHaveLength(0);

            await act(async () => {
                registeredSse?.onEvent({
                    type: 'friend_message',
                    friendship_id: 'fr_2',
                    message: {
                        id: 'fmsg_unhydrated_bg',
                        friendship_id: 'fr_2',
                        is_mine: false,
                        sender_name: 'Hải Nam',
                        body: 'Chưa mở hội thoại',
                        created_at: '2026-12-07T06:02:00Z',
                    },
                    created_at: '2026-12-07T06:02:00Z',
                });
                registeredSse?.onEvent({
                    type: 'friend_reaction',
                    friendship_id: 'fr_2',
                    message_id: 'fmsg_unhydrated_bg',
                    reactions: [{ emoji: '👍', count: 1, reacted_by_me: false }],
                    created_at: '2026-12-07T06:02:01Z',
                });
                registeredSse?.onEvent({
                    type: 'friend_reaction',
                    friendship_id: 'fr_1',
                    message_id: 'fmsg_1',
                    reactions: [{ emoji: '❤️', count: 1, reacted_by_me: false }],
                    created_at: '2026-12-07T06:02:02Z',
                });
            });
            expect(screen.getByRole('button', { name: 'Yêu thích' })).toBeInTheDocument();

            await act(async () => {
                registeredSse?.onEvent({
                    type: 'friend_message_recalled',
                    friendship_id: 'fr_1',
                    message_id: 'fmsg_burst_6',
                    recalled_at: '2026-12-07T06:03:00Z',
                    created_at: '2026-12-07T06:03:00Z',
                });
            });
            expect(screen.getAllByText('Tin nhắn đã được thu hồi').length).toBeGreaterThan(0);

            view.unmount();
        } finally {
            window.setTimeout = fakeSetTimeout;
            vi.useRealTimers();
        }
    });

    it('prevents cross-thread message leak during fast switch and keeps foreground fetch intact on background resync', async () => {
        const secondFriend: FriendEntry = {
            friendship_id: 'fr_2',
            friend_code: 'FR-NAM77',
            display_name: 'Hải Nam',
            status: 'accepted',
            last_message_body: 'Nhắn sau nhé',
            last_message_at: '2026-12-07T06:05:00Z',
            created_at: '2026-12-06T06:00:00Z',
            updated_at: '2026-12-07T06:05:00Z',
        };
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend, secondFriend]);

        let resolveSecondThread!: (response: {
            friendship: FriendEntry;
            messages: FriendMessage[];
        }) => void;
        const secondSignals: Array<AbortSignal | undefined> = [];
        vi.spyOn(apiClient, 'listFriendMessages').mockImplementation((friendshipId, _opts, signal) => {
            if (friendshipId === 'fr_1') {
                return Promise.resolve({
                    friendship: acceptedFriend,
                    messages: initialMessages,
                });
            }
            secondSignals.push(signal);
            return new Promise((resolve) => {
                resolveSecondThread = resolve;
            });
        });

        let registeredSse: {
            onEvent: (event: FriendSSEEvent) => void;
            onResync?: () => void;
        } | null = null;

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
                externalSseEnabled
                externalSseConnected
                registerExternalFriendSse={(listener) => {
                    registeredSse = listener;
                }}
            />,
        );

        await waitFor(() => {
            expect(screen.getAllByText('Chào cậu nhé').length).toBeGreaterThan(1);
        });

        fireEvent.click(screen.getByRole('button', { name: /Hải Nam/ }));

        act(() => {
            registeredSse?.onEvent({
                type: 'friend_message',
                friendship_id: 'fr_2',
                message: {
                    id: 'fmsg_fr2_sse',
                    friendship_id: 'fr_2',
                    is_mine: false,
                    sender_name: 'Hải Nam',
                    body: 'Tin mới của Hải Nam',
                    created_at: '2026-12-07T06:06:00Z',
                },
                created_at: '2026-12-07T06:06:00Z',
            });
            registeredSse?.onResync?.();
        });

        expect(secondSignals).toHaveLength(1);
        expect(secondSignals[0]?.aborted).toBe(false);
        expect(screen.getAllByText('Tin mới của Hải Nam').length).toBeGreaterThan(0);
        expect(screen.queryByText('Chào cậu!')).not.toBeInTheDocument();
        const timeline = document.querySelector('.st-friends-timeline');
        expect(timeline?.textContent).not.toContain('Chào cậu nhé');

        await act(async () => {
            resolveSecondThread({
                friendship: secondFriend,
                messages: [
                    {
                        id: 'fmsg_fr2_history',
                        friendship_id: 'fr_2',
                        is_mine: false,
                        sender_name: 'Hải Nam',
                        body: 'Lịch sử Hải Nam',
                        created_at: '2026-12-07T06:05:00Z',
                    },
                ],
            });
            await Promise.resolve();
        });
        expect(await screen.findByText('Lịch sử Hải Nam')).toBeInTheDocument();
    });

    it('does not let an identical-text is_mine SSE echo suppress a 422 profanity_blocked rejection', async () => {
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockResolvedValue({
            friendship: acceptedFriend,
            messages: initialMessages,
        });

        let rejectSend!: (error: Error) => void;
        vi.spyOn(apiClient, 'sendFriendMessage').mockImplementation(
            () =>
                new Promise<FriendMessage>((_resolve, reject) => {
                    rejectSend = reject;
                }),
        );

        let registeredSse: {
            onEvent: (event: FriendSSEEvent) => void;
            onResync?: () => void;
        } | null = null;

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
                externalSseEnabled
                externalSseConnected
                registerExternalFriendSse={(listener) => {
                    registeredSse = listener;
                }}
            />,
        );

        await waitFor(() => {
            expect(screen.getAllByText('Chào cậu nhé').length).toBeGreaterThan(1);
        });

        const composer = screen.getByLabelText('Nhắn tin cho bạn bè') as HTMLTextAreaElement;
        fireEvent.change(composer, { target: { value: 'câu thử nghiệm' } });
        fireEvent.click(screen.getByRole('button', { name: 'Gửi tin nhắn' }));

        act(() => {
            registeredSse?.onEvent({
                type: 'friend_message',
                friendship_id: 'fr_1',
                message: {
                    id: 'fmsg_other_tab_echo',
                    friendship_id: 'fr_1',
                    is_mine: true,
                    sender_name: 'Minh An',
                    body: 'câu thử nghiệm',
                    created_at: '2026-12-07T06:09:00Z',
                },
                created_at: '2026-12-07T06:09:00Z',
            });
        });

        await act(async () => {
            rejectSend(
                new ApiError(
                    422,
                    'profanity_blocked',
                    'Tin nhắn có nội dung chưa phù hợp.',
                ),
            );
            await Promise.resolve();
        });

        expect(await screen.findByRole('alert')).toHaveTextContent(
            'Tin nhắn có nội dung chưa phù hợp.',
        );
    });

    it('serializes torch toggle, waits for torch-off before stopping video track, and terminates shared QR worker on request', async () => {
        const stopTrack = vi.fn();
        let resolveTorchOn!: () => void;
        let resolveTorchOff!: () => void;
        const applyConstraints = vi.fn((constraints: MediaTrackConstraints) => {
            const advanced = (constraints as { advanced?: Array<{ torch?: boolean }> }).advanced;
            if (advanced?.[0]?.torch === true) {
                return new Promise<void>((resolve) => {
                    resolveTorchOn = resolve;
                });
            }
            if (advanced?.[0]?.torch === false) {
                return new Promise<void>((resolve) => {
                    resolveTorchOff = resolve;
                });
            }
            return Promise.resolve();
        });
        const fakeTrack = {
            stop: stopTrack,
            getCapabilities: () => ({ torch: true }),
            applyConstraints,
        };
        const fakeStream = {
            getTracks: () => [fakeTrack],
            getVideoTracks: () => [fakeTrack],
        } as unknown as MediaStream;
        const originalMediaDevices = Object.getOwnPropertyDescriptor(navigator, 'mediaDevices');
        const originalBarcodeDetector = (window as unknown as { BarcodeDetector?: unknown })
            .BarcodeDetector;
        const originalWorker = Object.getOwnPropertyDescriptor(globalThis, 'Worker');

        const terminateSpy = vi.fn();
        class FakeQRWorker {
            addEventListener = vi.fn();
            postMessage = vi.fn();
            terminate = terminateSpy;
        }

        Object.defineProperty(navigator, 'mediaDevices', {
            configurable: true,
            value: { getUserMedia: vi.fn().mockResolvedValue(fakeStream) },
        });
        Object.defineProperty(window, 'BarcodeDetector', {
            configurable: true,
            writable: true,
            value: undefined,
        });
        Object.defineProperty(globalThis, 'Worker', {
            configurable: true,
            writable: true,
            value: FakeQRWorker,
        });

        try {
            const view = render(
                <QRScannerSheet canScanQR onClose={vi.fn()} onDetectedCode={vi.fn()} />,
            );

            const torchButton = await screen.findByRole('button', { name: 'Bật đèn pin' });
            fireEvent.click(torchButton);
            fireEvent.click(torchButton);
            expect(torchButton).toBeDisabled();

            const torchOnCalls = applyConstraints.mock.calls.filter((call) => {
                const adv = (call[0] as { advanced?: Array<{ torch?: boolean }> }).advanced;
                return adv?.[0]?.torch === true;
            });
            expect(torchOnCalls).toHaveLength(1);

            await act(async () => {
                resolveTorchOn();
                await Promise.resolve();
            });
            expect(await screen.findByRole('button', { name: 'Tắt đèn pin' })).toBeEnabled();

            view.unmount();

            expect(stopTrack).not.toHaveBeenCalled();
            const torchOffCalls = applyConstraints.mock.calls.filter((call) => {
                const adv = (call[0] as { advanced?: Array<{ torch?: boolean }> }).advanced;
                return adv?.[0]?.torch === false;
            });
            expect(torchOffCalls).toHaveLength(1);

            await act(async () => {
                resolveTorchOff();
                await Promise.resolve();
            });
            await waitFor(() => {
                expect(stopTrack).toHaveBeenCalledTimes(1);
            });

            terminateSharedQRWorker();
            expect(terminateSpy).toHaveBeenCalledTimes(1);
        } finally {
            terminateSharedQRWorker();
            if (originalMediaDevices) {
                Object.defineProperty(navigator, 'mediaDevices', originalMediaDevices);
            } else {
                Reflect.deleteProperty(navigator, 'mediaDevices');
            }
            if (originalBarcodeDetector === undefined) {
                Reflect.deleteProperty(window, 'BarcodeDetector');
            } else {
                Object.defineProperty(window, 'BarcodeDetector', {
                    configurable: true,
                    writable: true,
                    value: originalBarcodeDetector,
                });
            }
            if (originalWorker) {
                Object.defineProperty(globalThis, 'Worker', originalWorker);
            } else {
                Reflect.deleteProperty(globalThis, 'Worker');
            }
        }
    });

    it('clears per-iteration SSE reaction snapshot during rapid toggles and swaps messages synchronously on initialFriendId change', async () => {
        const secondFriend: FriendEntry = {
            ...acceptedFriend,
            friendship_id: 'fr_2',
            friend_code: 'FR-MINH99',
            display_name: 'Minh Khôi',
            last_message_body: 'Tin của Minh Khôi',
        };
        let resolveFirstReaction!: (res: {
            friendship_id: string;
            message_id: string;
            reactions: Array<{ emoji: string; count: number; reacted_by_me: boolean }>;
        }) => void;
        let resolveSecondReaction!: (res: {
            friendship_id: string;
            message_id: string;
            reactions: Array<{ emoji: string; count: number; reacted_by_me: boolean }>;
        }) => void;
        let reactionCalls = 0;

        vi.spyOn(apiClient, 'listFriends').mockResolvedValue([acceptedFriend, secondFriend]);
        vi.spyOn(apiClient, 'listFriendMessages').mockImplementation(async (friendshipId) => {
            if (friendshipId === 'fr_1') {
                return { friendship: acceptedFriend, messages: initialMessages, has_more: false };
            }
            return new Promise(() => {});
        });
        vi.spyOn(apiClient, 'toggleFriendMessageReaction').mockImplementation(() => {
            reactionCalls += 1;
            if (reactionCalls === 1) {
                return new Promise((resolve) => {
                    resolveFirstReaction = resolve;
                });
            }
            return new Promise((resolve) => {
                resolveSecondReaction = resolve;
            });
        });

        let externalListener: { onEvent: (event: FriendSSEEvent) => void; onResync?: () => void } | null = null;
        const registerExternalFriendSse = (
            listener: { onEvent: (event: FriendSSEEvent) => void; onResync?: () => void } | null,
        ) => {
            externalListener = listener;
        };

        const view = render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_1"
                initialFriendNonce={1}
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
                registerExternalFriendSse={registerExternalFriendSse}
                externalSseEnabled={true}
            />,
        );

        const log = await screen.findByRole('log');
        expect(await within(log).findByText('Chào cậu nhé')).toBeInTheDocument();

        fireEvent.click(screen.getByRole('button', { name: 'Thả biểu cảm' }));
        fireEvent.click(screen.getByRole('button', { name: 'Thả biểu cảm Yêu thích' }));
        await waitFor(() => expect(reactionCalls).toBe(1));

        act(() => {
            externalListener?.onEvent({
                type: 'friend_reaction',
                friendship_id: 'fr_1',
                message_id: 'fmsg_1',
                reactions: [{ emoji: '😂', count: 1, reacted_by_me: false }],
                created_at: '2026-12-07T06:01:00Z',
            });
        });

        fireEvent.click(screen.getByRole('button', { name: 'Thả biểu cảm' }));
        fireEvent.click(screen.getByRole('button', { name: 'Thả biểu cảm Thích' }));

        await act(async () => {
            resolveFirstReaction({
                friendship_id: 'fr_1',
                message_id: 'fmsg_1',
                reactions: [{ emoji: '❤️', count: 1, reacted_by_me: true }],
            });
            await Promise.resolve();
        });
        await waitFor(() => expect(reactionCalls).toBe(2));

        await act(async () => {
            resolveSecondReaction({
                friendship_id: 'fr_1',
                message_id: 'fmsg_1',
                reactions: [{ emoji: '👍', count: 1, reacted_by_me: true }],
            });
            await Promise.resolve();
        });

        await waitFor(() => {
            expect(within(log).getByRole('button', { name: /^Thích/ })).toBeInTheDocument();
        });
        expect(within(log).queryByRole('button', { name: /^Haha/ })).not.toBeInTheDocument();

        view.rerender(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_2"
                initialFriendNonce={2}
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
                registerExternalFriendSse={registerExternalFriendSse}
                externalSseEnabled={true}
            />,
        );

        const chatPane = screen.getByRole('region', { name: 'Khung chat với bạn bè' });
        expect(within(chatPane).queryByText('Chào cậu nhé')).not.toBeInTheDocument();
    });

    it('keeps reactions and SSE reaction updates unblocked after LRU thread eviction during an in-flight reaction drain', async () => {
        const friendsPool: FriendEntry[] = Array.from({ length: 22 }, (_, index) => ({
            friendship_id: `fr_evict_${index}`,
            friend_code: `FR-EV${String(index).padStart(2, '0')}`,
            display_name: `Bạn ${index}`,
            status: 'accepted',
            last_message_body: `Tin mở đầu ${index}`,
            last_message_at: `2026-12-07T06:${String(index).padStart(2, '0')}:00Z`,
            created_at: '2026-12-07T06:00:00Z',
            updated_at: `2026-12-07T06:${String(index).padStart(2, '0')}:00Z`,
        }));
        vi.spyOn(apiClient, 'listFriends').mockResolvedValue(friendsPool);
        vi.spyOn(apiClient, 'listFriendMessages').mockImplementation(async (friendshipId) => {
            const entry =
                friendsPool.find((item) => item.friendship_id === friendshipId) ?? friendsPool[0];
            return {
                friendship: entry,
                messages: [
                    {
                        id: `msg_${friendshipId}`,
                        friendship_id: friendshipId,
                        is_mine: false,
                        sender_name: entry.display_name,
                        body: `Xin chào từ ${entry.display_name}`,
                        created_at: '2026-12-07T06:00:00Z',
                    },
                ],
            };
        });

        const deferredResolvers: Array<(value: FriendMessageReactionResult) => void> = [];
        const toggleSpy = vi
            .spyOn(apiClient, 'toggleFriendMessageReaction')
            .mockImplementation(
                () =>
                    new Promise<FriendMessageReactionResult>((resolve) => {
                        deferredResolvers.push(resolve);
                    }),
            );

        let externalListener: { onEvent: (event: FriendSSEEvent) => void } | null = null;
        const registerExternalFriendSse = vi.fn(
            (listener: { onEvent: (event: FriendSSEEvent) => void } | null) => {
                externalListener = listener;
            },
        );

        render(
            <FriendsView
                user={studentUser}
                initialFriendId="fr_evict_0"
                refreshNonce={0}
                onLock={vi.fn()}
                onOpenProfile={vi.fn()}
                onOpenScanner={vi.fn()}
                onSearchCode={vi.fn()}
                registerExternalFriendSse={registerExternalFriendSse}
                externalSseEnabled={true}
            />,
        );

        expect(await screen.findByText('Xin chào từ Bạn 0')).toBeInTheDocument();

        const chatPane = screen.getByRole('region', { name: 'Khung chat với bạn bè' });
        fireEvent.click(within(chatPane).getByRole('button', { name: 'Thả biểu cảm' }));
        fireEvent.click(within(chatPane).getByRole('button', { name: 'Thả biểu cảm Yêu thích' }));
        await waitFor(() => expect(toggleSpy).toHaveBeenCalledTimes(1));

        const threadList = screen.getByRole('region', { name: 'Danh sách trò chuyện' });
        for (let idx = 1; idx <= 20; idx += 1) {
            fireEvent.click(getFriendThreadButton(threadList, `Bạn ${idx}`));
            expect(await screen.findByText(`Xin chào từ Bạn ${idx}`)).toBeInTheDocument();
        }

        fireEvent.click(getFriendThreadButton(threadList, 'Bạn 0'));
        expect(await screen.findByText('Xin chào từ Bạn 0')).toBeInTheDocument();

        fireEvent.click(within(chatPane).getByRole('button', { name: 'Thả biểu cảm' }));
        fireEvent.click(within(chatPane).getByRole('button', { name: 'Thả biểu cảm Thích' }));
        await waitFor(() => expect(toggleSpy).toHaveBeenCalledTimes(2));

        await act(async () => {
            deferredResolvers[0]?.({
                friendship_id: 'fr_evict_0',
                message_id: 'msg_fr_evict_0',
                reactions: [{ emoji: '❤️', count: 1, reacted_by_me: true }],
            });
            await Promise.resolve();
        });
        await act(async () => {
            deferredResolvers[1]?.({
                friendship_id: 'fr_evict_0',
                message_id: 'msg_fr_evict_0',
                reactions: [{ emoji: '👍', count: 1, reacted_by_me: true }],
            });
            await Promise.resolve();
        });

        const log = within(chatPane).getByRole('log', { name: 'Trò chuyện với Bạn 0' });
        await waitFor(() => {
            expect(within(log).getByRole('button', { name: /^Thích/ })).toBeInTheDocument();
        });

        act(() => {
            externalListener?.onEvent({
                type: 'friend_reaction',
                friendship_id: 'fr_evict_0',
                message_id: 'msg_fr_evict_0',
                reactions: [
                    { emoji: '👍', count: 1, reacted_by_me: true },
                    { emoji: '😂', count: 1, reacted_by_me: false },
                ],
                created_at: '2026-12-07T06:25:00Z',
            });
        });
        expect(await within(log).findByRole('button', { name: /^Haha/ })).toBeInTheDocument();

        fireEvent.click(within(chatPane).getByRole('button', { name: 'Thả biểu cảm' }));
        fireEvent.click(within(chatPane).getByRole('button', { name: 'Thả biểu cảm Ngạc nhiên' }));
        await waitFor(() => expect(toggleSpy).toHaveBeenCalledTimes(3));
        await act(async () => {
            deferredResolvers[2]?.({
                friendship_id: 'fr_evict_0',
                message_id: 'msg_fr_evict_0',
                reactions: [
                    { emoji: '😮', count: 1, reacted_by_me: true },
                    { emoji: '😂', count: 1, reacted_by_me: false },
                ],
            });
            await Promise.resolve();
        });
        expect(await within(log).findByRole('button', { name: /^Ngạc nhiên/ })).toBeInTheDocument();
    });
});
