export type WebNotificationSoundKind = 'notify' | 'pop' | 'send' | 'urgent';

const SOUND_PATHS: Record<WebNotificationSoundKind, string> = {
    notify: '/sounds/notify.mp3',
    pop: '/sounds/pop.mp3',
    send: '/sounds/send.mp3',
    urgent: '/sounds/urgent.mp3',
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
const MAX_CONCURRENT_CLONES_PER_KIND = 3;
const NON_ACTIVATING_KEYS = new Set([
    'Tab',
    'Shift',
    'Control',
    'Alt',
    'Meta',
    'Escape',
    'CapsLock',
    'NumLock',
    'ScrollLock',
    'Pause',
    'PrintScreen',
    'ContextMenu',
    'ArrowUp',
    'ArrowDown',
    'ArrowLeft',
    'ArrowRight',
    'Home',
    'End',
    'PageUp',
    'PageDown',
    'Insert',
]);

type AudioContextConstructor = new () => AudioContext;

let activeSoundMuted = false;
let audioUnlocked = false;
let unlockListenersAttached = false;
let detachActiveUnlockListeners: (() => void) | null = null;
let sharedAudioContext: AudioContext | null = null;
let webAudioUnavailable = false;
let webAudioPlaybackGeneration = 0;
const decodedAudioBuffers = new Map<WebNotificationSoundKind, AudioBuffer>();
const decodingAudioPromises = new Map<WebNotificationSoundKind, Promise<AudioBuffer | null>>();
const activeBufferSources = new Set<AudioBufferSourceNode>();
const audioElements = new Map<WebNotificationSoundKind, HTMLAudioElement>();
const activeClones = new Map<WebNotificationSoundKind, HTMLAudioElement[]>();
const lastPlayedAt = new Map<WebNotificationSoundKind, number>();
const playbackGenerations = new WeakMap<HTMLAudioElement, number>();
const unlockingElements = new WeakSet<HTMLAudioElement>();

function isActivatingGestureEvent(event: Event): boolean {
    if (typeof navigator !== 'undefined') {
        const userActivation = (
            navigator as Navigator & { userActivation?: { isActive?: boolean } }
        ).userActivation;
        if (userActivation && userActivation.isActive === false) {
            return false;
        }
    }
    if (event.type !== 'keydown') {
        return true;
    }
    const keyEvent = event as KeyboardEvent;
    if (keyEvent.metaKey || keyEvent.ctrlKey || keyEvent.altKey) {
        return false;
    }
    if (NON_ACTIVATING_KEYS.has(keyEvent.key) || /^F\d{1,2}$/.test(keyEvent.key)) {
        return false;
    }
    return true;
}

function markAudioUnlocked(): void {
    audioUnlocked = true;
    detachActiveUnlockListeners?.();
}

function isJsdomEnvironment(): boolean {
    return typeof navigator !== 'undefined' && /jsdom/i.test(navigator.userAgent || '');
}

function getAudioContextConstructor(): AudioContextConstructor | null {
    if (typeof window === 'undefined') {
        return null;
    }
    const audioWindow = window as Window & {
        AudioContext?: AudioContextConstructor;
        webkitAudioContext?: AudioContextConstructor;
    };
    const ctor = audioWindow.AudioContext ?? audioWindow.webkitAudioContext;
    return typeof ctor === 'function' ? ctor : null;
}

function canUseWebAudio(): boolean {
    return (
        !webAudioUnavailable &&
        !isJsdomEnvironment() &&
        typeof fetch === 'function' &&
        getAudioContextConstructor() !== null
    );
}

function getOrCreateAudioContext(): AudioContext | null {
    if (!canUseWebAudio()) {
        return null;
    }
    if (sharedAudioContext && sharedAudioContext.state !== 'closed') {
        return sharedAudioContext;
    }
    const AudioContextCtor = getAudioContextConstructor();
    if (!AudioContextCtor) {
        webAudioUnavailable = true;
        return null;
    }
    try {
        sharedAudioContext = new AudioContextCtor();
        return sharedAudioContext;
    } catch {
        webAudioUnavailable = true;
        sharedAudioContext = null;
        return null;
    }
}

function decodeAudioDataCompat(ctx: AudioContext, arrayBuffer: ArrayBuffer): Promise<AudioBuffer> {
    return new Promise<AudioBuffer>((resolve, reject) => {
        try {
            const maybePromise = ctx.decodeAudioData(arrayBuffer, resolve, reject);
            if (maybePromise && typeof maybePromise.then === 'function') {
                void maybePromise.then(resolve, reject);
            }
        } catch (error) {
            reject(error);
        }
    });
}

function isAudioContextClosed(ctx: AudioContext): boolean {
    return ctx.state === 'closed';
}

function decodeSoundBuffer(kind: WebNotificationSoundKind, ctx: AudioContext): Promise<AudioBuffer | null> {
    const cached = decodedAudioBuffers.get(kind);
    if (cached) {
        return Promise.resolve(cached);
    }
    const existing = decodingAudioPromises.get(kind);
    if (existing) {
        return existing;
    }
    let task: Promise<AudioBuffer | null> | null = null;
    task = (async (): Promise<AudioBuffer | null> => {
        try {
            const response = await fetch(SOUND_PATHS[kind]);
            if (!response.ok) {
                return null;
            }
            const arrayBuffer = await response.arrayBuffer();
            if (isAudioContextClosed(ctx) || sharedAudioContext !== ctx) {
                return null;
            }
            const decoded = await decodeAudioDataCompat(ctx, arrayBuffer);
            if (sharedAudioContext === ctx && !isAudioContextClosed(ctx)) {
                decodedAudioBuffers.set(kind, decoded);
            }
            return decoded;
        } catch {
            return null;
        } finally {
            if (decodingAudioPromises.get(kind) === task) {
                decodingAudioPromises.delete(kind);
            }
        }
    })();
    decodingAudioPromises.set(kind, task);
    return task;
}

function playDecodedAudioBuffer(ctx: AudioContext, kind: WebNotificationSoundKind, buffer: AudioBuffer): boolean {
    try {
        const source = ctx.createBufferSource();
        const gainNode = ctx.createGain();
        source.buffer = buffer;
        gainNode.gain.value = SOUND_VOLUMES[kind];
        source.connect(gainNode);
        gainNode.connect(ctx.destination);
        activeBufferSources.add(source);
        source.onended = () => {
            activeBufferSources.delete(source);
            try {
                source.disconnect();
            } catch {
            }
            try {
                gainNode.disconnect();
            } catch {
            }
        };
        source.start(0);
        return true;
    } catch {
        return false;
    }
}

function isJsdomAudioElement(element: HTMLAudioElement): boolean {
    return (
        typeof HTMLAudioElement !== 'undefined' &&
        element instanceof HTMLAudioElement &&
        isJsdomEnvironment()
    );
}

function nextPlaybackGeneration(element: HTMLAudioElement): number {
    const next = (playbackGenerations.get(element) ?? 0) + 1;
    playbackGenerations.set(element, next);
    return next;
}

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

function stopAudioElement(element: HTMLAudioElement, releaseSource: boolean): void {
    nextPlaybackGeneration(element);
    if (isJsdomAudioElement(element)) {
        return;
    }
    try {
        element.pause?.();
    } catch {
    }
    try {
        element.currentTime = 0;
    } catch {
    }
    if (releaseSource) {
        try {
            element.src = '';
            element.load?.();
        } catch {
        }
    }
}

function releaseCloneElement(kind: WebNotificationSoundKind, clone: HTMLAudioElement): void {
    const bucket = activeClones.get(kind);
    if (bucket) {
        const index = bucket.indexOf(clone);
        if (index !== -1) {
            bucket.splice(index, 1);
        }
        if (bucket.length === 0) {
            activeClones.delete(kind);
        }
    }
    stopAudioElement(clone, true);
}

function stopAllActiveAudio(): void {
    webAudioPlaybackGeneration += 1;
    for (const source of activeBufferSources) {
        source.onended = null;
        try {
            source.stop();
        } catch {
        }
        try {
            source.disconnect();
        } catch {
        }
    }
    activeBufferSources.clear();
    for (const element of audioElements.values()) {
        stopAudioElement(element, false);
    }
    for (const bucket of activeClones.values()) {
        for (const clone of bucket) {
            stopAudioElement(clone, true);
        }
    }
    activeClones.clear();
}

function unlockAudioElementOnGesture(element: HTMLAudioElement): void {
    if (
        isJsdomAudioElement(element) ||
        typeof element.play !== 'function' ||
        unlockingElements.has(element)
    ) {
        return;
    }
    if (element.paused === false && !element.ended) {
        return;
    }
    unlockingElements.add(element);
    const generation = nextPlaybackGeneration(element);
    const previousMuted = element.muted;
    const restoreMuted = () => {
        unlockingElements.delete(element);
        if (playbackGenerations.get(element) === generation) {
            element.muted = previousMuted;
        }
    };
    try {
        element.muted = true;
        const playPromise = element.play();
        if (playPromise && typeof playPromise.then === 'function') {
            void playPromise.then(
                () => {
                    unlockingElements.delete(element);
                    markAudioUnlocked();
                    if (playbackGenerations.get(element) !== generation) {
                        return;
                    }
                    try {
                        element.pause?.();
                        element.currentTime = 0;
                    } catch {
                    }
                    element.muted = previousMuted;
                },
                restoreMuted,
            );
        } else {
            unlockingElements.delete(element);
            markAudioUnlocked();
            try {
                element.pause?.();
                element.currentTime = 0;
            } catch {
            }
            element.muted = previousMuted;
        }
    } catch {
        restoreMuted();
    }
}

function preloadAudioOnGesture(): void {
    if (audioUnlocked || activeSoundMuted) {
        return;
    }
    const ctx = getOrCreateAudioContext();
    if (ctx) {
        if (ctx.state === 'running') {
            markAudioUnlocked();
        } else if (ctx.state === 'suspended' && typeof ctx.resume === 'function') {
            try {
                const resumePromise = ctx.resume();
                if (resumePromise && typeof resumePromise.then === 'function') {
                    void resumePromise.then(
                        () => {
                            if (ctx.state === 'running') {
                                markAudioUnlocked();
                            }
                        },
                        () => {},
                    );
                }
            } catch {
            }
        }
        for (const kind of ALL_SOUND_KINDS) {
            void decodeSoundBuffer(kind, ctx);
        }
        return;
    }
    for (const kind of ALL_SOUND_KINDS) {
        const element = getOrCreateAudioElement(kind);
        if (element) {
            unlockAudioElementOnGesture(element);
        }
    }
}

export function initSoundUnlockListeners(): () => void {
    if (typeof window === 'undefined') {
        return () => {};
    }
    if (unlockListenersAttached || audioUnlocked) {
        return () => {};
    }
    unlockListenersAttached = true;
    const detach = () => {
        window.removeEventListener('pointerdown', onGesture);
        window.removeEventListener('keydown', onGesture);
        unlockListenersAttached = false;
        if (detachActiveUnlockListeners === detach) {
            detachActiveUnlockListeners = null;
        }
    };
    const onGesture = (event: Event) => {
        if (activeSoundMuted || !isActivatingGestureEvent(event)) {
            return;
        }
        preloadAudioOnGesture();
    };
    detachActiveUnlockListeners = detach;
    window.addEventListener('pointerdown', onGesture, { passive: true });
    window.addEventListener('keydown', onGesture, { passive: true });
    return detach;
}

function removeSoundStorageKey(storage: Storage, storageKey: string): void {
    if (typeof storage.removeItem === 'function') {
        storage.removeItem(storageKey);
    } else if (typeof storage.setItem === 'function') {
        storage.setItem(storageKey, '');
    }
}

function sweepSoundStoragePrefix(storage: Storage | undefined, userId?: string | null): void {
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
}

function sweepLegacyLocalSoundMutedKeys(): void {
    if (typeof window === 'undefined') {
        return;
    }
    try {
        sweepSoundStoragePrefix(window.localStorage);
    } catch {
    }
}

export function readWebSoundMuted(userId?: string | null): boolean {
    if (typeof window === 'undefined') {
        return false;
    }
    const storageKey = userId ? `${MUTE_STORAGE_PREFIX}${userId}` : null;
    let sessionRaw: string | null = null;
    if (storageKey) {
        try {
            sessionRaw = window.sessionStorage?.getItem?.(storageKey) ?? null;
        } catch {
            sessionRaw = null;
        }
    }
    let legacyRaw: string | null = null;
    if (storageKey) {
        try {
            legacyRaw = window.localStorage?.getItem?.(storageKey) ?? null;
        } catch {
            legacyRaw = null;
        }
    }
    sweepLegacyLocalSoundMutedKeys();
    if (!userId) {
        return false;
    }
    if (sessionRaw !== null) {
        return sessionRaw === '1';
    }
    if (legacyRaw === '1') {
        writeWebSoundMuted(userId, true);
        return true;
    }
    return false;
}

export function writeWebSoundMuted(userId: string | null | undefined, muted: boolean): void {
    if (typeof window === 'undefined') {
        return;
    }
    sweepLegacyLocalSoundMutedKeys();
    if (!userId) {
        return;
    }
    try {
        const storage = window.sessionStorage;
        if (!storage) {
            return;
        }
        if (muted) {
            storage.setItem?.(`${MUTE_STORAGE_PREFIX}${userId}`, '1');
        } else {
            removeSoundStorageKey(storage, `${MUTE_STORAGE_PREFIX}${userId}`);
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
    if (activeSoundMuted) {
        stopAllActiveAudio();
    }
    writeWebSoundMuted(userId, activeSoundMuted);
}

export function resetActiveSoundState(userId?: string | null): void {
    activeSoundMuted = false;
    stopAllActiveAudio();
    if (typeof window === 'undefined') {
        return;
    }
    try {
        sweepSoundStoragePrefix(window.sessionStorage, userId);
    } catch {
    }
    sweepLegacyLocalSoundMutedKeys();
}

function acquireOverlapAudioElement(
    kind: WebNotificationSoundKind,
    baseElement: HTMLAudioElement,
): HTMLAudioElement {
    let bucket = activeClones.get(kind);
    if (bucket) {
        for (let index = bucket.length - 1; index >= 0; index -= 1) {
            const candidate = bucket[index];
            if (candidate.paused || candidate.ended) {
                bucket.splice(index, 1);
                stopAudioElement(candidate, true);
            }
        }
        if (bucket.length === 0) {
            activeClones.delete(kind);
            bucket = undefined;
        }
    }

    if (bucket && bucket.length >= MAX_CONCURRENT_CLONES_PER_KIND) {
        const oldest = bucket.shift()!;
        bucket.push(oldest);
        return oldest;
    }

    const clone = createAudioElement(kind);
    if (!clone) {
        return baseElement;
    }
    if (!bucket) {
        bucket = [];
        activeClones.set(kind, bucket);
    }
    bucket.push(clone);
    const cleanupClone = () => releaseCloneElement(kind, clone);
    clone.addEventListener?.('ended', cleanupClone, { once: true });
    clone.addEventListener?.('error', cleanupClone, { once: true });
    return clone;
}

function playViaHtmlAudio(kind: WebNotificationSoundKind): void {
    const baseElement = getOrCreateAudioElement(kind);
    if (!baseElement || typeof baseElement.play !== 'function') {
        return;
    }
    if (isJsdomAudioElement(baseElement)) {
        return;
    }
    const element =
        baseElement.paused === false && !baseElement.ended && !unlockingElements.has(baseElement)
            ? acquireOverlapAudioElement(kind, baseElement)
            : baseElement;
    unlockingElements.delete(element);
    nextPlaybackGeneration(element);
    try {
        element.muted = false;
        element.volume = SOUND_VOLUMES[kind];
        element.currentTime = 0;
        const promise = element.play();
        if (promise && typeof promise.then === 'function') {
            void promise.then(
                () => {
                    markAudioUnlocked();
                },
                () => {},
            );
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

    const ctx = getOrCreateAudioContext();
    if (ctx) {
        const generation = webAudioPlaybackGeneration;
        const startBufferPlayback = (buffer: AudioBuffer) => {
            if (generation !== webAudioPlaybackGeneration) {
                return;
            }
            if (!options.force && activeSoundMuted) {
                return;
            }
            if (ctx.state === 'running') {
                markAudioUnlocked();
                if (!playDecodedAudioBuffer(ctx, kind, buffer)) {
                    playViaHtmlAudio(kind);
                }
                return;
            }
            if (ctx.state === 'suspended' && typeof ctx.resume === 'function') {
                try {
                    const resumePromise = ctx.resume();
                    if (resumePromise && typeof resumePromise.then === 'function') {
                        void resumePromise.then(
                            () => {
                                if (generation !== webAudioPlaybackGeneration) {
                                    return;
                                }
                                if (!options.force && activeSoundMuted) {
                                    return;
                                }
                                if (ctx.state === 'running') {
                                    markAudioUnlocked();
                                    if (!playDecodedAudioBuffer(ctx, kind, buffer)) {
                                        playViaHtmlAudio(kind);
                                    }
                                    return;
                                }
                                playViaHtmlAudio(kind);
                            },
                            () => {
                                if (generation !== webAudioPlaybackGeneration) {
                                    return;
                                }
                                if (!options.force && activeSoundMuted) {
                                    return;
                                }
                                playViaHtmlAudio(kind);
                            },
                        );
                        return;
                    }
                } catch {
                }
            }
            playViaHtmlAudio(kind);
        };

        const cachedBuffer = decodedAudioBuffers.get(kind);
        if (cachedBuffer) {
            startBufferPlayback(cachedBuffer);
            return;
        }
        void decodeSoundBuffer(kind, ctx).then((buffer) => {
            if (generation !== webAudioPlaybackGeneration) {
                return;
            }
            if (!options.force && activeSoundMuted) {
                return;
            }
            if (buffer) {
                startBufferPlayback(buffer);
            } else {
                playViaHtmlAudio(kind);
            }
        });
        return;
    }

    playViaHtmlAudio(kind);
}

export function resetWebSoundStateForTests(): void {
    detachActiveUnlockListeners?.();
    detachActiveUnlockListeners = null;
    unlockListenersAttached = false;
    stopAllActiveAudio();
    const ctxToClose = sharedAudioContext;
    sharedAudioContext = null;
    webAudioUnavailable = false;
    webAudioPlaybackGeneration = 0;
    decodedAudioBuffers.clear();
    decodingAudioPromises.clear();
    if (ctxToClose && typeof ctxToClose.close === 'function') {
        try {
            const closePromise = ctxToClose.close();
            if (closePromise && typeof closePromise.catch === 'function') {
                void closePromise.catch(() => {});
            }
        } catch {
        }
    }
    lastPlayedAt.clear();
    audioElements.clear();
    activeClones.clear();
    audioUnlocked = false;
    activeSoundMuted = false;
}
