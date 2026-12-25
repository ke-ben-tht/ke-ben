import '@testing-library/jest-dom/vitest';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import { apiClient } from '../../../shared/api/client';
import type { UserProfile } from '../../../shared/types/api';
import { ProfileSheet } from './ProfileSheet';

afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
});

it('previews presets, saves the chosen ID and can restore the default', async () => {
    const student: UserProfile = {
        id: 'student',
        name: 'An',
        role: 'student',
        status: 'active',
        prefs: { silent_vibrate: true },
    };
    const save = vi.spyOn(apiClient, 'updatePreferences')
        .mockRejectedValueOnce(new Error('offline'))
        .mockImplementation(async (patch) => ({ ...student, prefs: { ...student.prefs, ...patch } }));

    function Profile() {
        const [user, setUser] = useState(student);
        return <ProfileSheet user={user} onClose={() => {}} onUserUpdated={setUser} canScanQR={false} />;
    }
    const { container } = render(<Profile />);
    const currentAvatar = () => container.querySelector('.st-profile-identity .st-profile-avatar');
    const openEditor = () => fireEvent.click(screen.getByRole('button', { name: 'Đổi ảnh đại diện' }));
    const saveSelection = () => fireEvent.click(screen.getByRole('button', { name: 'Lưu ảnh đại diện' }));

    openEditor();
    fireEvent.click(await screen.findByRole('button', { name: 'Cáo' }));
    expect(currentAvatar()?.querySelector('img')).toHaveAttribute('src', expect.stringContaining('fox.png'));
    fireEvent.click(screen.getByRole('button', { name: 'Hủy đổi ảnh' }));
    expect(currentAvatar()).toHaveTextContent('A');
    expect(save).not.toHaveBeenCalled();

    openEditor();
    fireEvent.click(await screen.findByRole('button', { name: 'Cáo' }));
    saveSelection();
    expect(await screen.findByRole('alert')).toHaveTextContent('Không lưu được ảnh đại diện');
    expect(screen.getByRole('button', { name: 'Cáo' })).toHaveAttribute('aria-pressed', 'true');
    saveSelection();
    await screen.findByRole('button', { name: 'Đổi ảnh đại diện' });
    expect(currentAvatar()?.querySelector('img')).toHaveAttribute('src', expect.stringContaining('fox.png'));
    expect(save).toHaveBeenLastCalledWith({ avatar_id: 'fox' });

    openEditor();
    fireEvent.click(await screen.findByRole('button', { name: 'Mặc định' }));
    saveSelection();
    await waitFor(() => expect(save).toHaveBeenLastCalledWith({ avatar_id: '' }));
    await screen.findByRole('button', { name: 'Đổi ảnh đại diện' });
    expect(currentAvatar()).toHaveTextContent('A');
});
