import cat from './avatars/cat.png';
import fox from './avatars/fox.png';
import moon from './avatars/moon.png';
import panda from './avatars/panda.png';
import rainbow from './avatars/rainbow.png';
import sprout from './avatars/sprout.png';

export const AVATAR_PRESETS = [
    { id: '', label: 'Mặc định', src: null },
    { id: 'cat', label: 'Mèo', src: cat },
    { id: 'fox', label: 'Cáo', src: fox },
    { id: 'panda', label: 'Gấu trúc', src: panda },
    { id: 'sprout', label: 'Mầm cây', src: sprout },
    { id: 'moon', label: 'Mặt trăng', src: moon },
    { id: 'rainbow', label: 'Cầu vồng', src: rainbow },
] as const;

export function getAvatarPreset(id: string | undefined) {
    return AVATAR_PRESETS.find((option) => option.id === id) ?? AVATAR_PRESETS[0];
}
