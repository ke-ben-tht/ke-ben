import type { Locale } from './messages';

export type PlatformId = 'ios' | 'android' | 'web';

export interface DownloadOption {
    id: PlatformId;
    label: string;
    sublabel: string;
}

export interface DownloadSectionCopy {
    headline: string;
    wipTooltip: string;
    footerMeta: string;
    wordmarkAria: string;
    easterEggPeek: string;
    easterEggBinary: string;
    downloads: readonly DownloadOption[];
}

export const DOWNLOAD_SECTION_COPY: Record<Locale, DownloadSectionCopy> = {
    vi: {
        headline: 'Tải Kề Bên',
        wipTooltip: 'Ứng dụng vẫn đang trong quá trình hoàn thiện',
        footerMeta: '© 2026 Kề Bên',
        wordmarkAria: 'Kề Bên',
        easterEggPeek: '01 · Luôn ở đây.',
        easterEggBinary: '01001011 01000010 · Kề Bên',
        downloads: [
            { id: 'ios', label: 'iOS', sublabel: 'Tải cho' },
            { id: 'android', label: 'Android', sublabel: 'Tải cho' },
            { id: 'web', label: 'Web', sublabel: 'Mở trên' },
        ],
    },
    en: {
        headline: 'Get Kề Bên',
        wipTooltip: 'App is still in development',
        footerMeta: '© 2026 Kề Bên',
        wordmarkAria: 'Kề Bên',
        easterEggPeek: '01 · Always here.',
        easterEggBinary: '01001011 01000010 · Kề Bên',
        downloads: [
            { id: 'ios', label: 'iOS', sublabel: 'Download for' },
            { id: 'android', label: 'Android', sublabel: 'Download for' },
            { id: 'web', label: 'Web', sublabel: 'Open on' },
        ],
    },
};
