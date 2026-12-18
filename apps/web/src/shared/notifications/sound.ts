export type WebNotificationSoundKind = 'notify' | 'pop' | 'send' | 'urgent';

const SOUND_PATHS: Record<WebNotificationSoundKind, string> = {
    notify: '/sounds/notify.wav',
    pop: '/sounds/pop.wav',
    send: '/sounds/send.wav',
    urgent: '/sounds/urgent.wav',
};

const SOUND_VOLUMES: Record<WebNotificationSoundKind, number> = {
    notify: 0.85,
    pop: 0.72,
    send: 0.45,
    urgent: 0.92,
};

const SOUND_COOLDOWN_MS: Record<WebNotificationSoundKind, number> = {
    notify: 220,
    pop: 180,
    send: 60,
    urgent: 800,
};

const ALL_SOUND_KINDS: readonly WebNotificationSoundKind[] = ['notify', 'pop', 'send', 'urgent'];

const MUTE_STORAGE_PREFIX = 'keben:sound-muted:';

let activeSoundMuted = false;
let audioUnlocked = false;
let unlockListenersAttached = false;
const audioElements = new Map<WebNotificationSoundKind, HTMLAudioElement>();
const lastPlayedAt = new Map<WebNotificationSoundKind, number>();

function createAudioElement(kind: WebNotificationSoundKind): HTMLAudioElement | null {
    if (typeof Audio === 'undefined') {
        return null;
    }
    try {
        const element = new Audio(SOUND_PATHS[kind]);
        element.preload = 'auto';
        return element;
    } catch {
        return null;
    }
}

function getOrCreateAudioElement(kind: WebNotificationSoundKind): HTMLAudioElement | null {
    const existing = audioElements.get(kind);
    if (existing) {
        return existing;
    }
    const created = createAudioElement(kind);
    if (created) {
        audioElements.set(kind, created);
    }
    return created;
}

function preloadAudioOnGesture(): void {
    if (audioUnlocked) {
        return;
    }
    audioUnlocked = true;
    for (const kind of ALL_SOUND_KINDS) {
        getOrCreateAudioElement(kind);
    }
}

export function initSoundUnlockListeners(): () => void {
    if (typeof window === 'undefined') {
        return () => {};
    }
    if (unlockListenersAttached) {
        return () => {};
    }
    unlockListenersAttached = true;
    const detach = () => {
        window.removeEventListener('pointerdown', onGesture);
        window.removeEventListener('keydown', onGesture);
        unlockListenersAttached = false;
    };
    const onGesture = () => {
        preloadAudioOnGesture();
        detach();
    };
    window.addEventListener('pointerdown', onGesture, { passive: true });
    window.addEventListener('keydown', onGesture, { passive: true });
    return detach;
}

export function readWebSoundMuted(userId?: string | null): boolean {
    if (typeof window === 'undefined' || !userId) {
        return false;
    }
    try {
        return window.localStorage?.getItem?.(`${MUTE_STORAGE_PREFIX}${userId}`) === '1';
    } catch {
        return false;
    }
}

export function writeWebSoundMuted(userId: string | null | undefined, muted: boolean): void {
    if (typeof window === 'undefined' || !userId) {
        return;
    }
    try {
        if (muted) {
            window.localStorage?.setItem?.(`${MUTE_STORAGE_PREFIX}${userId}`, '1');
        } else if (typeof window.localStorage?.removeItem === 'function') {
            window.localStorage.removeItem(`${MUTE_STORAGE_PREFIX}${userId}`);
        } else {
            window.localStorage?.setItem?.(`${MUTE_STORAGE_PREFIX}${userId}`, '');
        }
    } catch {
    }
}

export function syncActiveSoundPreferences(userId?: string | null, serverSoundOff?: boolean): void {
    const localMuted = readWebSoundMuted(userId);
    const resolved = serverSoundOff !== undefined ? serverSoundOff : localMuted;
    activeSoundMuted = Boolean(resolved);
    if (serverSoundOff !== undefined && userId) {
        writeWebSoundMuted(userId, serverSoundOff);
    }
}

export function isActiveSoundMuted(): boolean {
    return activeSoundMuted;
}

export function setActiveSoundMutedState(userId: string | null | undefined, muted: boolean): void {
    activeSoundMuted = Boolean(muted);
    writeWebSoundMuted(userId, activeSoundMuted);
}

function removeSoundStorageKey(storage: Storage, storageKey: string): void {
    if (typeof storage.removeItem === 'function') {
        storage.removeItem(storageKey);
    } else if (typeof storage.setItem === 'function') {
        storage.setItem(storageKey, '');
    }
}

export function resetActiveSoundState(userId?: string | null): void {
    activeSoundMuted = false;
    if (typeof window === 'undefined') {
        return;
    }
    try {
        const storage = window.localStorage;
        if (!storage) {
            return;
        }
        if (userId) {
            removeSoundStorageKey(storage, `${MUTE_STORAGE_PREFIX}${userId}`);
            return;
        }
        const matchedKeys: string[] = [];
        if (typeof storage.length === 'number' && typeof storage.key === 'function') {
            for (let keyIndex = 0; keyIndex < storage.length; keyIndex += 1) {
                const candidateKey = storage.key(keyIndex);
                if (candidateKey && candidateKey.startsWith(MUTE_STORAGE_PREFIX)) {
                    matchedKeys.push(candidateKey);
                }
            }
        } else {
            for (const candidateKey of Object.keys(storage)) {
                if (candidateKey.startsWith(MUTE_STORAGE_PREFIX)) {
                    matchedKeys.push(candidateKey);
                }
            }
        }
        for (const matchedKey of matchedKeys) {
            removeSoundStorageKey(storage, matchedKey);
        }
    } catch {
    }
}

export function playNotificationSound(
    kind: WebNotificationSoundKind,
    options: { muted?: boolean; force?: boolean } = {},
): void {
    if (typeof window === 'undefined') {
        return;
    }
    const isMuted = options.muted ?? activeSoundMuted;
    if (!options.force && isMuted) {
        return;
    }
    const now = Date.now();
    const last = lastPlayedAt.get(kind) ?? 0;
    if (!options.force && now - last < SOUND_COOLDOWN_MS[kind]) {
        return;
    }
    lastPlayedAt.set(kind, now);

    const baseElement = getOrCreateAudioElement(kind);
    if (!baseElement || typeof baseElement.play !== 'function') {
        return;
    }
    if (
        typeof HTMLAudioElement !== 'undefined' &&
        baseElement instanceof HTMLAudioElement &&
        typeof navigator !== 'undefined' &&
        /jsdom/i.test(navigator.userAgent || '')
    ) {
        return;
    }
    const element =
        baseElement.paused === false && !baseElement.ended
            ? createAudioElement(kind) ?? baseElement
            : baseElement;
    try {
        element.volume = SOUND_VOLUMES[kind];
        element.currentTime = 0;
        const promise = element.play();
        if (promise && typeof promise.catch === 'function') {
            promise.catch(() => {});
        }
    } catch {
    }
}

export function resetWebSoundStateForTests(): void {
    lastPlayedAt.clear();
    audioElements.clear();
    audioUnlocked = false;
    activeSoundMuted = false;
}
