const RESTORATIVE_STORAGE_PREFIX = 'keben:restorative:';
const SOUND_MUTE_STORAGE_PREFIX = 'keben:sound-muted:';

function parseRestorativeStorageValue(
    raw: string | null | undefined,
): Record<string, Record<string, boolean>> | null {
    if (!raw) {
        return null;
    }
    try {
        const parsed = JSON.parse(raw) as unknown;
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
            return null;
        }
        return parsed as Record<string, Record<string, boolean>>;
    } catch {
        return null;
    }
}

function removeStorageKey(storage: Storage, storageKey: string): void {
    if (typeof storage.removeItem === 'function') {
        storage.removeItem(storageKey);
    } else if (typeof storage.setItem === 'function') {
        storage.setItem(storageKey, '');
    }
}

function sweepPrefixFromStorage(
    storage: Storage | undefined,
    prefix: string,
    userId?: string | null,
): void {
    if (!storage) {
        return;
    }
    if (userId) {
        removeStorageKey(storage, `${prefix}${userId}`);
        return;
    }
    const matchedKeys: string[] = [];
    if (typeof storage.length === 'number' && typeof storage.key === 'function') {
        for (let keyIndex = 0; keyIndex < storage.length; keyIndex += 1) {
            const candidateKey = storage.key(keyIndex);
            if (candidateKey && candidateKey.startsWith(prefix)) {
                matchedKeys.push(candidateKey);
            }
        }
    } else {
        for (const candidateKey of Object.keys(storage)) {
            if (candidateKey.startsWith(prefix)) {
                matchedKeys.push(candidateKey);
            }
        }
    }
    for (const matchedKey of matchedKeys) {
        removeStorageKey(storage, matchedKey);
    }
}

export function readRestorativeStorage(userId: string): Record<string, Record<string, boolean>> {
    if (typeof window === 'undefined') {
        return {};
    }
    const storageKey = `${RESTORATIVE_STORAGE_PREFIX}${userId}`;
    let sessionRaw: string | null = null;
    try {
        sessionRaw = window.sessionStorage?.getItem(storageKey) ?? null;
    } catch {
        sessionRaw = null;
    }
    const sessionValue = parseRestorativeStorageValue(sessionRaw);

    let legacyRaw: string | null = null;
    try {
        const legacyStorage = window.localStorage;
        if (legacyStorage) {
            legacyRaw = legacyStorage.getItem(storageKey);
            if (legacyRaw !== null) {
                if (typeof legacyStorage.removeItem === 'function') {
                    legacyStorage.removeItem(storageKey);
                } else if (legacyRaw !== '') {
                    removeStorageKey(legacyStorage, storageKey);
                }
            }
        }
    } catch {
        legacyRaw = null;
    }

    if (sessionValue) {
        return sessionValue;
    }
    const legacyValue = parseRestorativeStorageValue(legacyRaw);
    if (legacyValue) {
        writeRestorativeStorage(userId, legacyValue);
        return legacyValue;
    }
    return {};
}

export function writeRestorativeStorage(
    userId: string,
    value: Record<string, Record<string, boolean>>,
): void {
    if (typeof window === 'undefined') {
        return;
    }
    try {
        window.sessionStorage?.setItem(
            `${RESTORATIVE_STORAGE_PREFIX}${userId}`,
            JSON.stringify(value),
        );
    } catch {
        return;
    }
}

export function clearRestorativeStorage(userId?: string | null): void {
    if (typeof window === 'undefined') {
        return;
    }
    try {
        sweepPrefixFromStorage(window.sessionStorage, RESTORATIVE_STORAGE_PREFIX, userId);
    } catch {
    }
    try {
        sweepPrefixFromStorage(window.localStorage, RESTORATIVE_STORAGE_PREFIX, userId);
    } catch {
    }
}

export function clearStoredSoundMutedKeys(userId?: string | null): void {
    if (typeof window === 'undefined') {
        return;
    }
    try {
        sweepPrefixFromStorage(window.sessionStorage, SOUND_MUTE_STORAGE_PREFIX, userId);
    } catch {
    }
    try {
        sweepPrefixFromStorage(window.localStorage, SOUND_MUTE_STORAGE_PREFIX);
    } catch {
    }
}
