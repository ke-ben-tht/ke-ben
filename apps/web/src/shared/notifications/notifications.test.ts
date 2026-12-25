import '@testing-library/jest-dom/vitest';
import { createElement } from 'react';
import { cleanup, render } from '@testing-library/react';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest';
import {
    initSoundUnlockListeners,
    isActiveSoundMuted,
    playNotificationSound,
    readWebSoundMuted,
    resetActiveSoundState,
    resetWebSoundStateForTests,
    setActiveSoundMutedState,
    syncActiveSoundPreferences,
} from './sound';
import { clearStoredSoundMutedKeys } from '../sessionCleanup';
import {
    urlBase64ToUint8Array,
    ensureWebPushSubscribed,
    syncExistingWebPushSubscription,
    unsubscribeLocalWebPush,
    unsubscribeWebPush,
} from './webPush';
import { NotificationBanner } from './NotificationBanner';
import { connectSchoolCaseEvents, connectStudentCaseEvents } from '../api/sse';

describe('web notifications audio and push', () => {
    beforeEach(() => {
        resetWebSoundStateForTests();
        const localBacking = new Map<string, string>();
        const sessionBacking = new Map<string, string>();
        const makeMockStorage = (backing: Map<string, string>) => ({
            get length() {
                return backing.size;
            },
            key: (index: number) => Array.from(backing.keys())[index] ?? null,
            getItem: (key: string) => backing.get(key) ?? null,
            setItem: (key: string, val: string) => {
                backing.set(key, val);
            },
            removeItem: (key: string) => {
                backing.delete(key);
            },
            clear: () => {
                backing.clear();
            },
        });
        vi.stubGlobal('localStorage', makeMockStorage(localBacking));
        vi.stubGlobal('sessionStorage', makeMockStorage(sessionBacking));
    });

    afterEach(() => {
        cleanup();
        vi.restoreAllMocks();
        vi.unstubAllGlobals();
    });

    it('tracks per-user sound mute state and suppresses audio unless forced', () => {
        const playedUrls: string[] = [];
        class FakeAudio {
            preload = '';
            volume = 1;
            currentTime = 0;
            private readonly url: string;
            constructor(url: string) {
                this.url = url;
            }
            play() {
                playedUrls.push(this.url);
                return Promise.resolve();
            }
        }
        vi.stubGlobal('Audio', FakeAudio);

        syncActiveSoundPreferences('stu_1', false);
        expect(isActiveSoundMuted()).toBe(false);
        playNotificationSound('notify');
        expect(playedUrls).toEqual(['/sounds/notify.mp3']);

        setActiveSoundMutedState('stu_1', true);
        expect(isActiveSoundMuted()).toBe(true);
        playNotificationSound('pop');
        expect(playedUrls).toEqual(['/sounds/notify.mp3']);

        playNotificationSound('notify', { force: true });
        expect(playedUrls).toEqual(['/sounds/notify.mp3', '/sounds/notify.mp3']);
    });

    it('overlaps active tails without synth AudioContext fallback on autoplay rejection and caps concurrent clones', async () => {
        const audioContextCtor = vi.fn();
        vi.stubGlobal('AudioContext', audioContextCtor);
        const instances: Array<{
            url: string;
            src: string;
            paused: boolean;
            ended: boolean;
            muted: boolean;
            pause: ReturnType<typeof vi.fn>;
            load: ReturnType<typeof vi.fn>;
            emitEnded: () => void;
        }> = [];
        class PlayingFakeAudio {
            preload = '';
            volume = 1;
            currentTime = 0;
            paused = true;
            ended = false;
            muted = false;
            src: string;
            readonly url: string;
            private endedListeners: Array<() => void> = [];
            pause = vi.fn(() => {
                this.paused = true;
            });
            load = vi.fn();
            constructor(url: string) {
                this.url = url;
                this.src = url;
                instances.push(this);
            }
            addEventListener(type: string, listener: () => void) {
                if (type === 'ended') {
                    this.endedListeners.push(listener);
                }
            }
            emitEnded() {
                this.ended = true;
                this.paused = true;
                const listeners = this.endedListeners.splice(0);
                for (const listener of listeners) {
                    listener();
                }
            }
            play() {
                this.paused = false;
                return Promise.reject(new DOMException('blocked', 'NotAllowedError'));
            }
        }
        vi.stubGlobal('Audio', PlayingFakeAudio);

        playNotificationSound('pop', { force: true });
        playNotificationSound('pop', { force: true });
        await Promise.resolve();

        expect(instances).toHaveLength(2);
        expect(audioContextCtor).not.toHaveBeenCalled();

        for (let step = 0; step < 8; step += 1) {
            playNotificationSound('pop', { force: true });
        }
        expect(instances).toHaveLength(4);

        const firstClone = instances[1];
        firstClone.emitEnded();
        expect(firstClone.src).toBe('');
        expect(firstClone.load).toHaveBeenCalledTimes(1);

        resetActiveSoundState('stu_1');
        expect(instances[0].pause).toHaveBeenCalled();
    });

    it('skips gesture sound preload while muted and unlocks muted-play on gesture when unmuted', async () => {
        const created: Array<{ url: string; muted: boolean; play: ReturnType<typeof vi.fn>; pause: ReturnType<typeof vi.fn> }> = [];
        class UnlockFakeAudio {
            preload = '';
            volume = 1;
            currentTime = 0;
            paused = true;
            ended = false;
            muted = false;
            readonly url: string;
            play = vi.fn(() => Promise.resolve());
            pause = vi.fn();
            constructor(url: string) {
                this.url = url;
                created.push(this);
            }
        }
        vi.stubGlobal('Audio', UnlockFakeAudio);

        setActiveSoundMutedState('stu_1', true);
        const detach = initSoundUnlockListeners();
        try {
            window.dispatchEvent(new Event('pointerdown'));
            expect(created).toHaveLength(0);

            setActiveSoundMutedState('stu_1', false);
            window.dispatchEvent(new Event('pointerdown'));
            await Promise.resolve();
            expect(created).toHaveLength(4);
            expect(created.every((item) => item.play.mock.calls.length === 1)).toBe(true);
            expect(created.every((item) => item.pause.mock.calls.length === 1)).toBe(true);
            expect(created.every((item) => item.muted === false)).toBe(true);
        } finally {
            detach();
        }
    });

    it('caches decoded Web Audio buffers for overlapping playback without Audio cloning and falls back cleanly on decode error', async () => {
        vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7)');
        const audioCtorSpy = vi.fn();
        class FallbackAudio {
            preload = '';
            volume = 1;
            currentTime = 0;
            paused = true;
            ended = false;
            muted = false;
            play = vi.fn(() => Promise.resolve());
            constructor(public readonly url: string) {
                audioCtorSpy(url);
            }
        }
        vi.stubGlobal('Audio', FallbackAudio);

        const startedSources: Array<{
            buffer: unknown;
            gainValue: number;
            start: ReturnType<typeof vi.fn>;
            stop: ReturnType<typeof vi.fn>;
            disconnect: ReturnType<typeof vi.fn>;
            onended: (() => void) | null;
        }> = [];
        const decodeAudioDataSpy = vi.fn(async (buf: ArrayBuffer) => ({ byteLength: buf.byteLength }) as unknown as AudioBuffer);
        class FakeAudioContext {
            state: AudioContextState = 'running';
            destination = {};
            resume = vi.fn(async () => {
                this.state = 'running';
            });
            close = vi.fn(async () => {
                this.state = 'closed';
            });
            decodeAudioData = decodeAudioDataSpy;
            createGain = vi.fn(() => ({
                gain: { value: 1 },
                connect: vi.fn(),
                disconnect: vi.fn(),
            }));
            createBufferSource = vi.fn(() => {
                let connectedGain: { gain: { value: number } } | null = null;
                const source = {
                    buffer: null as unknown,
                    get gainValue() {
                        return connectedGain?.gain.value ?? 1;
                    },
                    connect: vi.fn((node: { gain: { value: number } }) => {
                        connectedGain = node;
                    }),
                    disconnect: vi.fn(),
                    start: vi.fn(),
                    stop: vi.fn(),
                    onended: null as (() => void) | null,
                };
                startedSources.push(source);
                return source;
            });
        }
        vi.stubGlobal('AudioContext', FakeAudioContext);

        const fetchSpy = vi.fn(async (url: string) => ({
            ok: url !== '/sounds/urgent.mp3',
            arrayBuffer: async () => new ArrayBuffer(16),
        }));
        vi.stubGlobal('fetch', fetchSpy);

        playNotificationSound('pop', { force: true });
        await new Promise((resolve) => setTimeout(resolve, 0));
        playNotificationSound('pop', { force: true });

        expect(fetchSpy).toHaveBeenCalledTimes(1);
        expect(fetchSpy).toHaveBeenCalledWith('/sounds/pop.mp3');
        expect(decodeAudioDataSpy).toHaveBeenCalledTimes(1);
        expect(startedSources).toHaveLength(2);
        expect(startedSources[0].start).toHaveBeenCalledWith(0);
        expect(startedSources[1].start).toHaveBeenCalledWith(0);
        expect(startedSources[0].gainValue).toBeCloseTo(0.72);
        expect(audioCtorSpy).not.toHaveBeenCalled();

        setActiveSoundMutedState('stu_1', true);
        expect(startedSources[0].stop).toHaveBeenCalledTimes(1);
        expect(startedSources[1].stop).toHaveBeenCalledTimes(1);

        playNotificationSound('urgent', { force: true });
        await new Promise((resolve) => setTimeout(resolve, 0));
        expect(audioCtorSpy).toHaveBeenCalledWith('/sounds/urgent.mp3');
    });

    it('decodes base64url VAPID key and manages Web Push subscription lifecycle', async () => {
        const bytes = urlBase64ToUint8Array('AQAB');
        expect(Array.from(bytes)).toEqual([1, 0, 1]);

        const unsubscribeMock = vi.fn().mockResolvedValue(true);
        const mockSub = {
            endpoint: 'https://push.example/sub/1',
            toJSON: () => ({
                keys: {
                    p256dh: 'BTestP256DH',
                    auth: 'AuthSecret123456',
                },
            }),
            getKey: () => null,
            unsubscribe: unsubscribeMock,
        };
        const getSubscriptionMock = vi
            .fn()
            .mockResolvedValueOnce(null)
            .mockResolvedValueOnce(mockSub);
        const subscribeMock = vi.fn().mockResolvedValue(mockSub);
        const fakeReg = {
            pushManager: {
                getSubscription: getSubscriptionMock,
                subscribe: subscribeMock,
            },
        };

        Object.defineProperty(window, 'Notification', {
            configurable: true,
            value: {
                permission: 'granted',
                requestPermission: vi.fn().mockResolvedValue('granted'),
            },
        });
        Object.defineProperty(window, 'PushManager', {
            configurable: true,
            value: function PushManager() {},
        });
        Object.defineProperty(navigator, 'serviceWorker', {
            configurable: true,
            value: {
                getRegistration: vi.fn().mockResolvedValue(fakeReg),
                register: vi.fn().mockResolvedValue(fakeReg),
            },
        });

        const fakeClient = {
            getVAPIDPublicKey: vi.fn().mockResolvedValue('BOrTestKeyForUnitTestsOnly0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef'),
            upsertPushSubscription: vi.fn().mockResolvedValue(undefined),
            deletePushSubscription: vi.fn().mockResolvedValue(undefined),
        } as never;

        const res = await ensureWebPushSubscribed(fakeClient);
        expect(res.ok).toBe(true);
        expect(subscribeMock).toHaveBeenCalledTimes(1);
        expect((fakeClient as { upsertPushSubscription: ReturnType<typeof vi.fn> }).upsertPushSubscription).toHaveBeenCalledWith({
            endpoint: 'https://push.example/sub/1',
            keys: { p256dh: 'BTestP256DH', auth: 'AuthSecret123456' },
        });

        await unsubscribeWebPush(fakeClient);
        expect((fakeClient as { deletePushSubscription: ReturnType<typeof vi.fn> }).deletePushSubscription).toHaveBeenCalledWith(
            'https://push.example/sub/1',
        );
        expect(unsubscribeMock).toHaveBeenCalledTimes(1);
    });

    it('connects student and school_staff case SSE endpoints cleanly', () => {
        const urls: string[] = [];
        const fetchMock = vi.fn().mockImplementation((input: string) => {
            urls.push(input);
            return Promise.resolve(new Response('', { status: 401 }));
        });
        const stopStudent = connectStudentCaseEvents('tok-1', () => {}, () => {}, { fetch: fetchMock });
        const stopSchool = connectSchoolCaseEvents('tok-2', () => {}, () => {}, { fetch: fetchMock });
        stopStudent();
        stopSchool();
        expect(urls[0]).toContain('/api/cases/events');
        expect(urls[1]).toContain('/api/school/events');
    });

    it('caches immutable /assets/* and static /sounds/* in sw.js without caching /api/*, HTML, or Range requests', async () => {
        const swSource = readFileSync(resolve(process.cwd(), 'public/sw.js'), 'utf8');
        const listeners = new Map<string, (event: unknown) => void>();
        const cacheStores = new Map<string, Map<string, unknown>>();
        cacheStores.set('keben-static-v0', new Map([['https://app.test/assets/old.js', {}]]));

        const openCache = async (name: string) => {
            let store = cacheStores.get(name);
            if (!store) {
                store = new Map<string, unknown>();
                cacheStores.set(name, store);
            }
            return {
                match: async (req: { url?: string } | string) => store.get(typeof req === 'string' ? req : req.url ?? ''),
                put: async (req: { url?: string } | string, resp: unknown) => {
                    store.set(typeof req === 'string' ? req : req.url ?? '', resp);
                },
                addAll: async (urls: string[]) => {
                    for (const item of urls) {
                        store.set(`https://app.test${item}`, { status: 200, type: 'basic', clone: () => ({ status: 200, type: 'basic' }) });
                    }
                },
                keys: async () => Array.from(store.keys()).map((url) => ({ url })),
                delete: async (req: { url?: string } | string) => store.delete(typeof req === 'string' ? req : req.url ?? ''),
            };
        };

        const mockCaches = {
            open: openCache,
            keys: async () => Array.from(cacheStores.keys()),
            delete: async (name: string) => cacheStores.delete(name),
        };

        const fetchSpy = vi.fn().mockImplementation(async (req: { url: string }) => ({
            status: 200,
            ok: true,
            type: 'basic',
            url: req.url,
            clone() {
                return { status: 200, ok: true, type: 'basic', url: req.url };
            },
        }));

        const mockSelf = {
            location: { origin: 'https://app.test' },
            skipWaiting: vi.fn().mockResolvedValue(undefined),
            clients: { claim: vi.fn().mockResolvedValue(undefined) },
            addEventListener: (type: string, cb: (event: unknown) => void) => {
                listeners.set(type, cb);
            },
        };

        const fn = new Function('self', 'caches', 'fetch', swSource);
        fn(mockSelf, mockCaches, fetchSpy);

        let activatePromise: Promise<unknown> = Promise.resolve();
        listeners.get('activate')?.({
            waitUntil: (p: Promise<unknown>) => {
                activatePromise = p;
            },
        });
        await activatePromise;
        expect(cacheStores.has('keben-static-v0')).toBe(false);

        const dispatchFetch = (url: string, init: { method?: string; mode?: string; range?: boolean } = {}) => {
            let responded: Promise<unknown> | null = null;
            const pending: Promise<unknown>[] = [];
            listeners.get('fetch')?.({
                request: {
                    url,
                    method: init.method ?? 'GET',
                    mode: init.mode ?? 'cors',
                    headers: { has: (h: string) => Boolean(init.range && h.toLowerCase() === 'range') },
                },
                respondWith: (p: Promise<unknown>) => {
                    responded = p;
                },
                waitUntil: (p: Promise<unknown>) => {
                    pending.push(p);
                },
            });
            return { responded, pending };
        };

        expect(dispatchFetch('https://app.test/api/friends').responded).toBeNull();
        expect(dispatchFetch('https://app.test/', { mode: 'navigate' }).responded).toBeNull();
        expect(dispatchFetch('https://app.test/sounds/notify.mp3', { range: true }).responded).toBeNull();
        expect(dispatchFetch('https://other.example/assets/x.js').responded).toBeNull();

        const firstAsset = dispatchFetch('https://app.test/assets/app-123.js');
        expect(firstAsset.responded).not.toBeNull();
        await firstAsset.responded;
        await Promise.all(firstAsset.pending);
        expect(fetchSpy).toHaveBeenCalledTimes(1);

        const secondAsset = dispatchFetch('https://app.test/assets/app-123.js');
        await secondAsset.responded;
        expect(fetchSpy).toHaveBeenCalledTimes(1);

        const soundFetch = dispatchFetch('https://app.test/sounds/notify.mp3');
        await soundFetch.responded;
        await Promise.all(soundFetch.pending);
        expect(fetchSpy).toHaveBeenCalledTimes(2);

        const cachedSoundFetch = dispatchFetch('https://app.test/sounds/notify.mp3');
        await cachedSoundFetch.responded;
        await Promise.all(cachedSoundFetch.pending);
        expect(fetchSpy).toHaveBeenCalledTimes(2);

        const themeInitFetch = dispatchFetch('https://app.test/theme-init.js');
        expect(themeInitFetch.responded).not.toBeNull();
        await themeInitFetch.responded;
        await Promise.all(themeInitFetch.pending);
        expect(fetchSpy).toHaveBeenCalledTimes(3);
    });

    it('sanitizes push and notificationclick URLs in sw.js against open redirects and protects precached sounds during FIFO eviction', async () => {
        const swSource = readFileSync(resolve(process.cwd(), 'public/sw.js'), 'utf8');
        const listeners = new Map<string, (event: unknown) => void>();
        const cacheStores = new Map<string, Map<string, unknown>>();

        const openCache = async (name: string) => {
            let store = cacheStores.get(name);
            if (!store) {
                store = new Map<string, unknown>();
                cacheStores.set(name, store);
            }
            return {
                match: async (req: { url?: string } | string) => store.get(typeof req === 'string' ? req : req.url ?? ''),
                put: async (req: { url?: string } | string, resp: unknown) => {
                    store.set(typeof req === 'string' ? req : req.url ?? '', resp);
                },
                addAll: async (urls: string[]) => {
                    for (const item of urls) {
                        store.set(`https://app.test${item}`, { status: 200, type: 'basic', clone: () => ({ status: 200, type: 'basic' }) });
                    }
                },
                keys: async () => Array.from(store.keys()).map((url) => ({ url })),
                delete: async (req: { url?: string } | string) => store.delete(typeof req === 'string' ? req : req.url ?? ''),
            };
        };

        const mockCaches = {
            open: openCache,
            keys: async () => Array.from(cacheStores.keys()),
            delete: async (name: string) => cacheStores.delete(name),
        };

        const fetchSpy = vi.fn().mockImplementation(async (req: { url: string }) => ({
            status: 200,
            ok: true,
            type: 'basic',
            url: req.url,
            clone() {
                return { status: 200, ok: true, type: 'basic', url: req.url };
            },
        }));

        const showNotificationSpy = vi.fn().mockResolvedValue(undefined);
        const openWindowSpy = vi.fn().mockResolvedValue(undefined);
        const mockSelf = {
            location: { origin: 'https://app.test' },
            skipWaiting: vi.fn().mockResolvedValue(undefined),
            registration: { showNotification: showNotificationSpy },
            clients: {
                claim: vi.fn().mockResolvedValue(undefined),
                matchAll: vi.fn().mockResolvedValue([]),
                openWindow: openWindowSpy,
            },
            addEventListener: (type: string, cb: (event: unknown) => void) => {
                listeners.set(type, cb);
            },
        };

        const executeSW = new Function('self', 'caches', 'fetch', swSource);
        executeSW(mockSelf, mockCaches, fetchSpy);

        let installPromise: Promise<unknown> = Promise.resolve();
        listeners.get('install')?.({
            waitUntil: (pending: Promise<unknown>) => {
                installPromise = pending;
            },
        });
        await installPromise;

        const maliciousUrls = [
            '//evil.example/phish',
            '/\\evil.example/phish',
            '/\t/evil.example/phish',
            'https://evil.example/phish',
        ];
        for (const badUrl of maliciousUrls) {
            let pushPromise: Promise<unknown> = Promise.resolve();
            listeners.get('push')?.({
                data: { json: () => ({ title: 'Test', body: 'Body', url: badUrl }) },
                waitUntil: (pending: Promise<unknown>) => {
                    pushPromise = pending;
                },
            });
            await pushPromise;
            const lastCall = showNotificationSpy.mock.calls[showNotificationSpy.mock.calls.length - 1];
            expect(lastCall[1].data.url).toBe('/');

            let clickPromise: Promise<unknown> = Promise.resolve();
            listeners.get('notificationclick')?.({
                notification: { close: vi.fn(), data: { url: badUrl } },
                waitUntil: (pending: Promise<unknown>) => {
                    clickPromise = pending;
                },
            });
            await clickPromise;
            expect(openWindowSpy).toHaveBeenLastCalledWith('/');
        }

        let safePushPromise: Promise<unknown> = Promise.resolve();
        listeners.get('push')?.({
            data: { json: () => ({ title: 'Safe', body: 'Body', url: '/?case=cas_1#top' }) },
            waitUntil: (pending: Promise<unknown>) => {
                safePushPromise = pending;
            },
        });
        await safePushPromise;
        expect(
            showNotificationSpy.mock.calls[showNotificationSpy.mock.calls.length - 1][1].data.url,
        ).toBe('/?case=cas_1#top');

        let safeClickPromise: Promise<unknown> = Promise.resolve();
        listeners.get('notificationclick')?.({
            notification: { close: vi.fn(), data: { url: '/?case=cas_1#top' } },
            waitUntil: (pending: Promise<unknown>) => {
                safeClickPromise = pending;
            },
        });
        await safeClickPromise;
        expect(openWindowSpy).toHaveBeenLastCalledWith('/?case=cas_1#top');

        for (let assetIndex = 0; assetIndex < 165; assetIndex += 1) {
            let assetResponse: Promise<unknown> = Promise.resolve();
            const pendingTasks: Promise<unknown>[] = [];
            listeners.get('fetch')?.({
                request: {
                    url: `https://app.test/assets/chunk-${assetIndex}.js`,
                    method: 'GET',
                    mode: 'cors',
                    headers: { has: () => false },
                },
                respondWith: (pending: Promise<unknown>) => {
                    assetResponse = pending;
                },
                waitUntil: (pending: Promise<unknown>) => {
                    pendingTasks.push(pending);
                },
            });
            await assetResponse;
            await Promise.all(pendingTasks);
        }

        const staticCache = cacheStores.get('keben-static-v3')!;
        expect(staticCache.size).toBe(160);
        expect(staticCache.has('https://app.test/sounds/notify.mp3')).toBe(true);
        expect(staticCache.has('https://app.test/sounds/pop.mp3')).toBe(true);
        expect(staticCache.has('https://app.test/sounds/send.mp3')).toBe(true);
        expect(staticCache.has('https://app.test/sounds/urgent.mp3')).toBe(true);
        expect(staticCache.has('https://app.test/assets/chunk-0.js')).toBe(false);
    });

    it('stores per-user sound mute keys in sessionStorage only, migrates and sweeps legacy localStorage keys, and clears on logout', () => {
        const localBacking = new Map<string, string>([
            ['keben:theme', 'dark'],
            ['keben:sound-muted:stu_legacy', '1'],
            ['keben:sound-muted:stu_other_legacy', '1'],
        ]);
        const sessionBacking = new Map<string, string>();
        const makeStorage = (backing: Map<string, string>) => ({
            get length() {
                return backing.size;
            },
            key: (index: number) => Array.from(backing.keys())[index] ?? null,
            getItem: (key: string) => backing.get(key) ?? null,
            setItem: (key: string, value: string) => {
                backing.set(key, value);
            },
            removeItem: (key: string) => {
                backing.delete(key);
            },
            clear: () => {
                backing.clear();
            },
        });
        vi.stubGlobal('localStorage', makeStorage(localBacking));
        vi.stubGlobal('sessionStorage', makeStorage(sessionBacking));

        expect(readWebSoundMuted('stu_legacy')).toBe(true);
        expect(sessionBacking.get('keben:sound-muted:stu_legacy')).toBe('1');
        expect(localBacking.has('keben:sound-muted:stu_legacy')).toBe(false);
        expect(localBacking.has('keben:sound-muted:stu_other_legacy')).toBe(false);
        expect(localBacking.get('keben:theme')).toBe('dark');

        setActiveSoundMutedState('stu_1', true);
        setActiveSoundMutedState('stu_2', true);
        expect(isActiveSoundMuted()).toBe(true);
        expect(sessionBacking.get('keben:sound-muted:stu_1')).toBe('1');
        expect(sessionBacking.get('keben:sound-muted:stu_2')).toBe('1');
        expect(localBacking.has('keben:sound-muted:stu_1')).toBe(false);
        expect(localBacking.has('keben:sound-muted:stu_2')).toBe(false);

        resetActiveSoundState('stu_1');
        expect(isActiveSoundMuted()).toBe(false);
        expect(sessionBacking.has('keben:sound-muted:stu_1')).toBe(false);
        expect(sessionBacking.has('keben:sound-muted:stu_2')).toBe(true);
        expect(localBacking.get('keben:theme')).toBe('dark');

        localBacking.set('keben:sound-muted:stu_stale', '1');
        clearStoredSoundMutedKeys('stu_legacy');
        expect(sessionBacking.has('keben:sound-muted:stu_legacy')).toBe(false);
        expect(sessionBacking.has('keben:sound-muted:stu_2')).toBe(true);
        expect(localBacking.has('keben:sound-muted:stu_stale')).toBe(false);
        expect(localBacking.get('keben:theme')).toBe('dark');

        setActiveSoundMutedState('stu_3', true);
        resetActiveSoundState(null);
        expect(isActiveSoundMuted()).toBe(false);
        expect(sessionBacking.has('keben:sound-muted:stu_2')).toBe(false);
        expect(sessionBacking.has('keben:sound-muted:stu_3')).toBe(false);
        expect(localBacking.get('keben:theme')).toBe('dark');
    });

    it('waits for navigator.serviceWorker.ready before subscribing a newly registered inactive worker and bounds timeout', async () => {
        const mockSub = {
            endpoint: 'https://push.example/sub/first-optin',
            toJSON: () => ({
                keys: {
                    p256dh: 'BFirstOptInKey',
                    auth: 'FirstOptInAuth123',
                },
            }),
            getKey: () => null,
            unsubscribe: vi.fn().mockResolvedValue(true),
        };
        const pendingSubscribeSpy = vi.fn();
        const activeSubscribeSpy = vi.fn().mockResolvedValue(mockSub);
        const pendingReg = {
            active: null,
            pushManager: {
                getSubscription: vi.fn().mockResolvedValue(null),
                subscribe: pendingSubscribeSpy,
            },
        };
        const activeReg = {
            active: { state: 'activated' },
            pushManager: {
                getSubscription: vi.fn().mockResolvedValue(null),
                subscribe: activeSubscribeSpy,
            },
        };

        let resolveReady!: (registration: typeof activeReg) => void;
        const readyPromise = new Promise<typeof activeReg>((resolve) => {
            resolveReady = resolve;
        });

        Object.defineProperty(window, 'Notification', {
            configurable: true,
            value: {
                permission: 'granted',
                requestPermission: vi.fn().mockResolvedValue('granted'),
            },
        });
        Object.defineProperty(window, 'PushManager', {
            configurable: true,
            value: function PushManager() {},
        });
        Object.defineProperty(navigator, 'serviceWorker', {
            configurable: true,
            value: {
                getRegistration: vi.fn().mockResolvedValue(undefined),
                register: vi.fn().mockResolvedValue(pendingReg),
                ready: readyPromise,
            },
        });

        const getVapidSpy = vi
            .fn()
            .mockResolvedValue('BOrTestKeyForUnitTestsOnly0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef');
        const upsertSpy = vi.fn().mockResolvedValue(undefined);
        const fakeClient = {
            getVAPIDPublicKey: getVapidSpy,
            upsertPushSubscription: upsertSpy,
            deletePushSubscription: vi.fn().mockResolvedValue(undefined),
        } as never;

        const subscribeTask = ensureWebPushSubscribed(fakeClient);
        await Promise.resolve();
        await Promise.resolve();
        expect(pendingSubscribeSpy).not.toHaveBeenCalled();
        expect(getVapidSpy).not.toHaveBeenCalled();

        resolveReady(activeReg);
        const outcome = await subscribeTask;
        expect(outcome).toEqual({ ok: true, permission: 'granted', reason: 'subscribed' });
        expect(pendingSubscribeSpy).not.toHaveBeenCalled();
        expect(activeSubscribeSpy).toHaveBeenCalledTimes(1);
        expect(upsertSpy).toHaveBeenCalledWith({
            endpoint: 'https://push.example/sub/first-optin',
            keys: { p256dh: 'BFirstOptInKey', auth: 'FirstOptInAuth123' },
        });

        vi.useFakeTimers();
        try {
            Object.defineProperty(navigator, 'serviceWorker', {
                configurable: true,
                value: {
                    getRegistration: vi.fn().mockResolvedValue(undefined),
                    register: vi.fn().mockResolvedValue(pendingReg),
                    ready: new Promise(() => {}),
                },
            });
            let timedOutSettled = false;
            const stalledTask = ensureWebPushSubscribed(fakeClient).then((result) => {
                timedOutSettled = true;
                return result;
            });
            await vi.advanceTimersByTimeAsync(4_999);
            expect(timedOutSettled).toBe(false);
            await vi.advanceTimersByTimeAsync(1);
            await expect(stalledTask).resolves.toEqual({
                ok: false,
                permission: 'granted',
                reason: 'subscribe_failed',
            });
            expect(pendingSubscribeSpy).not.toHaveBeenCalled();
        } finally {
            vi.useRealTimers();
        }
    });

    it('guards async web push subscribe/sync against session changes and propagates upsert failures', async () => {
        const mockSub = {
            endpoint: 'https://push.example/sub/session-guarded',
            toJSON: () => ({
                keys: {
                    p256dh: 'BGuardKey',
                    auth: 'GuardAuth123',
                },
            }),
            getKey: () => null,
            unsubscribe: vi.fn().mockResolvedValue(true),
        };
        const fakeReg = {
            active: { state: 'activated' },
            pushManager: {
                getSubscription: vi.fn().mockResolvedValue(mockSub),
                subscribe: vi.fn().mockResolvedValue(mockSub),
            },
        };

        let resolvePermission!: (value: NotificationPermission) => void;
        const requestPermissionMock = vi.fn(
            () =>
                new Promise<NotificationPermission>((resolve) => {
                    resolvePermission = resolve;
                }),
        );
        let resolveRegistration!: (value: typeof fakeReg) => void;
        const getRegistrationMock = vi.fn(
            () =>
                new Promise<typeof fakeReg>((resolve) => {
                    resolveRegistration = resolve;
                }),
        );

        Object.defineProperty(window, 'Notification', {
            configurable: true,
            value: {
                permission: 'default',
                requestPermission: requestPermissionMock,
            },
        });
        Object.defineProperty(window, 'PushManager', {
            configurable: true,
            value: function PushManager() {},
        });
        Object.defineProperty(navigator, 'serviceWorker', {
            configurable: true,
            value: {
                getRegistration: getRegistrationMock,
                register: vi.fn().mockResolvedValue(fakeReg),
            },
        });

        let sessionEpoch = 1;
        let activeToken: string | null = 'tok_user_a';
        const upsertSpy = vi.fn().mockResolvedValue(undefined);
        const guardedClient = {
            getSessionEpoch: () => sessionEpoch,
            getToken: () => activeToken,
            getVAPIDPublicKey: vi.fn().mockResolvedValue('AQAB'),
            upsertPushSubscription: upsertSpy,
        } as never;

        const subscribeTask = ensureWebPushSubscribed(guardedClient);
        sessionEpoch = 2;
        activeToken = 'tok_user_b';
        resolvePermission('granted');
        await expect(subscribeTask).resolves.toEqual({
            ok: false,
            permission: 'granted',
            reason: 'session_changed',
        });
        expect(upsertSpy).not.toHaveBeenCalled();

        Object.defineProperty(window, 'Notification', {
            configurable: true,
            value: {
                permission: 'granted',
                requestPermission: vi.fn().mockResolvedValue('granted'),
            },
        });

        const syncTask = syncExistingWebPushSubscription(guardedClient);
        sessionEpoch = 3;
        activeToken = null;
        resolveRegistration(fakeReg);
        await expect(syncTask).resolves.toBe(false);
        expect(upsertSpy).not.toHaveBeenCalled();

        sessionEpoch = 4;
        activeToken = 'tok_user_c';
        getRegistrationMock.mockResolvedValue(fakeReg);
        upsertSpy.mockRejectedValueOnce(new Error('server error'));
        await expect(ensureWebPushSubscribed(guardedClient)).resolves.toEqual({
            ok: false,
            permission: 'granted',
            reason: 'subscribe_failed',
        });
    });

    it('keeps sound unlock listeners attached across non-activating keys and rejected play attempts until unlock resolves', async () => {
        resetWebSoundStateForTests();
        const created: Array<{ play: ReturnType<typeof vi.fn>; pause: ReturnType<typeof vi.fn>; muted: boolean }> = [];
        let shouldReject = true;
        class FlakyUnlockAudio {
            preload = '';
            volume = 1;
            currentTime = 0;
            paused = true;
            ended = false;
            muted = false;
            play = vi.fn(() => (shouldReject ? Promise.reject(new DOMException('blocked', 'NotAllowedError')) : Promise.resolve()));
            pause = vi.fn();
            constructor() {
                created.push(this);
            }
        }
        vi.stubGlobal('Audio', FlakyUnlockAudio);

        const detach = initSoundUnlockListeners();
        try {
            window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }));
            window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
            window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Shift' }));
            expect(created).toHaveLength(0);

            window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter' }));
            await Promise.resolve();
            await Promise.resolve();
            expect(created).toHaveLength(4);
            expect(created.every((item) => item.play.mock.calls.length === 1)).toBe(true);

            shouldReject = false;
            window.dispatchEvent(new Event('pointerdown'));
            await Promise.resolve();
            await Promise.resolve();
            expect(created.every((item) => item.play.mock.calls.length === 2)).toBe(true);
            expect(created.every((item) => item.pause.mock.calls.length === 1)).toBe(true);

            window.dispatchEvent(new Event('pointerdown'));
            await Promise.resolve();
            expect(created.every((item) => item.play.mock.calls.length === 2)).toBe(true);
        } finally {
            detach();
        }
    });

    it('falls back to network and still claims clients when Cache Storage throws QuotaExceededError in sw.js', async () => {
        const swSource = readFileSync(resolve(process.cwd(), 'public/sw.js'), 'utf8');
        const listeners = new Map<string, (event: unknown) => void>();
        const quotaError = new DOMException('Quota exceeded', 'QuotaExceededError');

        const failingCaches = {
            open: vi.fn().mockRejectedValue(quotaError),
            keys: vi.fn().mockRejectedValue(quotaError),
            delete: vi.fn().mockRejectedValue(quotaError),
        };
        const fetchSpy = vi.fn().mockImplementation(async (req: { url: string }) => ({
            status: 200,
            ok: true,
            type: 'basic',
            url: req.url,
            clone() {
                return { status: 200, ok: true, type: 'basic', url: req.url };
            },
        }));
        const claimSpy = vi.fn().mockResolvedValue(undefined);
        const mockSelf = {
            location: { origin: 'https://app.test' },
            skipWaiting: vi.fn().mockResolvedValue(undefined),
            clients: { claim: claimSpy },
            addEventListener: (type: string, cb: (event: unknown) => void) => {
                listeners.set(type, cb);
            },
        };

        const runWorker = new Function('self', 'caches', 'fetch', swSource);
        runWorker(mockSelf, failingCaches, fetchSpy);

        let activatePromise: Promise<unknown> = Promise.resolve();
        listeners.get('activate')?.({
            waitUntil: (pending: Promise<unknown>) => {
                activatePromise = pending;
            },
        });
        await activatePromise;
        expect(claimSpy).toHaveBeenCalledTimes(1);

        const dispatchFetch = (url: string) => {
            let responded: Promise<unknown> | null = null;
            listeners.get('fetch')?.({
                request: {
                    url,
                    method: 'GET',
                    mode: 'cors',
                    headers: { has: () => false },
                },
                respondWith: (pending: Promise<unknown>) => {
                    responded = pending;
                },
                waitUntil: () => {},
            });
            return responded;
        };

        const immutableResponse = await dispatchFetch('https://app.test/assets/app-quota.js');
        expect(immutableResponse).toMatchObject({ status: 200, url: 'https://app.test/assets/app-quota.js' });

        const soundResponse = await dispatchFetch('https://app.test/sounds/notify.mp3');
        expect(soundResponse).toMatchObject({ status: 200, url: 'https://app.test/sounds/notify.mp3' });
        expect(fetchSpy).toHaveBeenCalledTimes(2);

        failingCaches.open.mockResolvedValue({
            match: vi.fn().mockResolvedValue(undefined),
            put: vi.fn().mockRejectedValue(quotaError),
            keys: vi.fn().mockResolvedValue([]),
            delete: vi.fn().mockResolvedValue(false),
        });
        const putFailResponse = await dispatchFetch('https://app.test/assets/app-put-fail.js');
        expect(putFailResponse).toMatchObject({ status: 200, url: 'https://app.test/assets/app-put-fail.js' });
        expect(fetchSpy).toHaveBeenCalledTimes(3);
    });

    it('renders UTF-16 surrogate-pair avatar initials intact in NotificationBanner and guards unsubscribeLocalWebPush', async () => {
        const { container } = render(
            createElement(NotificationBanner, {
                item: {
                    id: 'toast_emoji',
                    kind: 'friend',
                    targetId: 'fr_1',
                    title: '🌟 Minh',
                    body: 'Chào bạn!',
                    avatarInitial: ' 🌟 Minh ',
                },
                onOpen: vi.fn(),
                onDismiss: vi.fn(),
            }),
        );
        const avatar = container.querySelector('.notification-banner-avatar');
        expect(avatar?.textContent).toBe('🌟');

        const unsubscribeMock = vi.fn().mockResolvedValue(true);
        const originalSW = Object.getOwnPropertyDescriptor(navigator, 'serviceWorker');
        Object.defineProperty(navigator, 'serviceWorker', {
            configurable: true,
            value: {
                getRegistration: vi.fn().mockResolvedValue({
                    pushManager: {
                        getSubscription: vi.fn().mockResolvedValue({
                            endpoint: 'https://push.example/sub/local',
                            unsubscribe: unsubscribeMock,
                        }),
                    },
                }),
            },
        });
        try {
            let allowContinue = true;
            await unsubscribeLocalWebPush(() => {
                const current = allowContinue;
                allowContinue = false;
                return current;
            });
            expect(unsubscribeMock).not.toHaveBeenCalled();

            await unsubscribeLocalWebPush(() => true);
            expect(unsubscribeMock).toHaveBeenCalledTimes(1);
        } finally {
            if (originalSW) {
                Object.defineProperty(navigator, 'serviceWorker', originalSW);
            } else {
                Reflect.deleteProperty(navigator, 'serviceWorker');
            }
        }
    });
});
