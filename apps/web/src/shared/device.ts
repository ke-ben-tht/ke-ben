import { useSyncExternalStore } from 'react';

export type DeviceCategory = 'mobile' | 'tablet' | 'desktop';

export interface DeviceCapabilities {
    category: DeviceCategory;
    isDesktop: boolean;
    supportsQRScanning: boolean;
}

export interface DeviceEnvironmentSnapshot {
    userAgent: string;
    platform?: string;
    maxTouchPoints?: number;
    userAgentDataMobile?: boolean;
    userAgentDataPlatform?: string;
    hasCoarsePointer?: boolean;
    hasFinePointer?: boolean;
}

interface NavigatorUserAgentData {
    mobile?: boolean;
    platform?: string;
}

interface NavigatorWithUserAgentData extends Navigator {
    userAgentData?: NavigatorUserAgentData;
}

const MOBILE_USER_AGENT_PATTERN =
    /iPhone|iPod|Android.*Mobile|Windows Phone|IEMobile|Opera Mini|BlackBerry|BB10|Mobile Safari/i;
const TABLET_USER_AGENT_PATTERN = /iPad|Tablet|PlayBook|Silk|Kindle/i;
const ANDROID_USER_AGENT_PATTERN = /Android/i;
const MAC_USER_AGENT_PATTERN = /Macintosh|Mac OS X/i;
const DESKTOP_USER_AGENT_PATTERN =
    /Windows NT|Win32|Win64|WOW64|Macintosh|Mac OS X|X11|CrOS|Linux|darwin/i;
const DESKTOP_PLATFORMS = new Set(['macos', 'windows', 'linux', 'chrome os', 'chromeos']);
const MOBILE_OR_TABLET_PLATFORMS = new Set(['android', 'ios']);

function matchesMedia(query: string): boolean {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
        return false;
    }
    try {
        return window.matchMedia(query).matches;
    } catch {
        return false;
    }
}

export function readDeviceEnvironment(): DeviceEnvironmentSnapshot {
    if (typeof navigator === 'undefined') {
        return { userAgent: '' };
    }
    const browserNavigator = navigator as NavigatorWithUserAgentData;
    const userAgentData = browserNavigator.userAgentData;
    return {
        userAgent: browserNavigator.userAgent ?? '',
        platform: browserNavigator.platform ?? '',
        maxTouchPoints: typeof browserNavigator.maxTouchPoints === 'number' ? browserNavigator.maxTouchPoints : 0,
        userAgentDataMobile: typeof userAgentData?.mobile === 'boolean' ? userAgentData.mobile : undefined,
        userAgentDataPlatform: typeof userAgentData?.platform === 'string' ? userAgentData.platform : undefined,
        hasCoarsePointer: matchesMedia('(pointer: coarse)'),
        hasFinePointer: matchesMedia('(any-pointer: fine)'),
    };
}

export function detectDeviceCapabilities(
    snapshot: DeviceEnvironmentSnapshot = readDeviceEnvironment(),
): DeviceCapabilities {
    const userAgent = snapshot.userAgent ?? '';
    const platform = snapshot.platform ?? '';
    const maxTouchPoints = snapshot.maxTouchPoints ?? 0;
    const normalizedUADataPlatform = snapshot.userAgentDataPlatform?.trim().toLowerCase() ?? '';

    if (snapshot.userAgentDataMobile === true || MOBILE_USER_AGENT_PATTERN.test(userAgent)) {
        return {
            category: 'mobile',
            isDesktop: false,
            supportsQRScanning: true,
        };
    }

    const isIPadDesktopMode =
        (MAC_USER_AGENT_PATTERN.test(userAgent) || platform === 'MacIntel') && maxTouchPoints > 1;

    if (
        isIPadDesktopMode ||
        TABLET_USER_AGENT_PATTERN.test(userAgent) ||
        ANDROID_USER_AGENT_PATTERN.test(userAgent) ||
        MOBILE_OR_TABLET_PLATFORMS.has(normalizedUADataPlatform)
    ) {
        return {
            category: 'tablet',
            isDesktop: false,
            supportsQRScanning: true,
        };
    }

    if (
        DESKTOP_PLATFORMS.has(normalizedUADataPlatform) ||
        DESKTOP_USER_AGENT_PATTERN.test(userAgent)
    ) {
        return {
            category: 'desktop',
            isDesktop: true,
            supportsQRScanning: false,
        };
    }

    if (snapshot.hasCoarsePointer && !snapshot.hasFinePointer) {
        return {
            category: 'mobile',
            isDesktop: false,
            supportsQRScanning: true,
        };
    }

    return {
        category: 'desktop',
        isDesktop: true,
        supportsQRScanning: false,
    };
}

let cachedDeviceCapabilities: DeviceCapabilities = detectDeviceCapabilities();
const deviceCapabilityListeners = new Set<() => void>();
let detachDeviceCapabilityMediaListeners: (() => void) | null = null;

function readStableDeviceCapabilities(): DeviceCapabilities {
    const next = detectDeviceCapabilities();
    if (
        cachedDeviceCapabilities.category === next.category &&
        cachedDeviceCapabilities.isDesktop === next.isDesktop &&
        cachedDeviceCapabilities.supportsQRScanning === next.supportsQRScanning
    ) {
        return cachedDeviceCapabilities;
    }
    cachedDeviceCapabilities = next;
    return cachedDeviceCapabilities;
}

function handleDeviceCapabilityMediaChange(): void {
    const previous = cachedDeviceCapabilities;
    const next = readStableDeviceCapabilities();
    if (next === previous) {
        return;
    }
    for (const listener of deviceCapabilityListeners) {
        listener();
    }
}

function subscribeDeviceCapabilities(listener: () => void): () => void {
    if (
        deviceCapabilityListeners.size === 0 &&
        typeof window !== 'undefined' &&
        typeof window.matchMedia === 'function'
    ) {
        const coarseQuery = window.matchMedia('(pointer: coarse)');
        const fineQuery = window.matchMedia('(any-pointer: fine)');
        if (typeof coarseQuery?.addEventListener === 'function') {
            coarseQuery.addEventListener('change', handleDeviceCapabilityMediaChange);
            fineQuery?.addEventListener?.('change', handleDeviceCapabilityMediaChange);
            detachDeviceCapabilityMediaListeners = () => {
                coarseQuery.removeEventListener('change', handleDeviceCapabilityMediaChange);
                fineQuery?.removeEventListener?.('change', handleDeviceCapabilityMediaChange);
            };
        }
    }
    deviceCapabilityListeners.add(listener);
    return () => {
        deviceCapabilityListeners.delete(listener);
        if (deviceCapabilityListeners.size === 0 && detachDeviceCapabilityMediaListeners) {
            detachDeviceCapabilityMediaListeners();
            detachDeviceCapabilityMediaListeners = null;
        }
    };
}

export function useDeviceCapabilities(): DeviceCapabilities {
    return useSyncExternalStore(
        subscribeDeviceCapabilities,
        readStableDeviceCapabilities,
        readStableDeviceCapabilities,
    );
}
