import { Cloud, CloudLightning, CloudRain, CloudSun, Sun } from 'lucide-react';
import type { VisualMeta } from './meta';

export const MOOD_META: Record<number, VisualMeta> = {
    1: { label: 'Rất tệ', icon: CloudLightning, tone: 'red' },
    2: { label: 'Không vui', icon: CloudRain, tone: 'orange' },
    3: { label: 'Bình thường', icon: Cloud, tone: 'yellow' },
    4: { label: 'Khá ổn', icon: CloudSun, tone: 'blue' },
    5: { label: 'Vui vẻ', icon: Sun, tone: 'green' },
};

export const MOOD_LEVELS = [1, 2, 3, 4, 5] as const;
