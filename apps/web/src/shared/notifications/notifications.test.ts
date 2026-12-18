import '@testing-library/jest-dom/vitest';
import { createElement } from 'react';
import { cleanup, render } from '@testing-library/react';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest';
import {
    isActiveSoundMuted,
    playNotificationSound,
    resetActiveSoundState,
    resetWebSoundStateForTests,
    setActiveSoundMutedState,
    syncActiveSoundPreferences,
} from './sound';
import {
    urlBase64ToUint8Array,
    ensureWebPushSubscribed,
    unsubscribeLocalWebPush,
    unsubscribeWebPush,
} from './webPush';
import { NotificationBanner } from './NotificationBanner';
import { connectSchoolCaseEvents, connectStudentCaseEvents } from '../api/sse';

describe('web notifications audio and push', () => {
    beforeEach(() => {
        resetWebSoundStateForTests();
        const storage = new Map<string, string>();
        vi.stubGlobal('localStorage', {
            getItem: (key: string) => storage.get(key) ?? null,
            setItem: (key: string, val: string) => {
                storage.set(key, val);
            },
            removeItem: (key: string) => {
                storage.delete(key);
            },
            clear: () => {
                storage.clear();
            },
        });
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
        expect(playedUrls).toEqual(['/sounds/notify.wav']);

        setActiveSoundMutedState('stu_1', true);
        expect(isActiveSoundMuted()).toBe(true);
        playNotificationSound('pop');
        expect(playedUrls).toEqual(['/sounds/notify.wav']);

        playNotificationSound('notify', { force: true });
        expect(playedUrls).toEqual(['/sounds/notify.wav', '/sounds/notify.wav']);
    });

    it('overlaps active tails without synth AudioContext fallback on autoplay rejection', async () => {
        const audioContextCtor = vi.fn();
        vi.stubGlobal('AudioContext', audioContextCtor);
        const instances: Array<{ url: string; paused: boolean; ended: boolean }> = [];
        class PlayingFakeAudio {
            preload = '';
            volume = 1;
            currentTime = 0;
            paused = true;
            ended = false;
            readonly url: string;
            constructor(url: string) {
                this.url = url;
                instances.push(this);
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
        const stopStudent = connectStudentCaseEvents('tok-1', () => {}, () => {}, { fetchFn: fetchMock });
        const stopSchool = connectSchoolCaseEvents('tok-2', () => {}, () => {}, { fetchFn: fetchMock });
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
        expect(dispatchFetch('https://app.test/sounds/notify.wav', { range: true }).responded).toBeNull();
        expect(dispatchFetch('https://other.example/assets/x.js').responded).toBeNull();

        const firstAsset = dispatchFetch('https://app.test/assets/app-123.js');
        expect(firstAsset.responded).not.toBeNull();
        await firstAsset.responded;
        expect(fetchSpy).toHaveBeenCalledTimes(1);

        const secondAsset = dispatchFetch('https://app.test/assets/app-123.js');
        await secondAsset.responded;
        expect(fetchSpy).toHaveBeenCalledTimes(1);

        const soundFetch = dispatchFetch('https://app.test/sounds/notify.wav');
        await soundFetch.responded;
        await Promise.all(soundFetch.pending);
        expect(fetchSpy).toHaveBeenCalledTimes(2);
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

        for (let assetIndex = 0; assetIndex < 85; assetIndex += 1) {
            let assetResponse: Promise<unknown> = Promise.resolve();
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
                waitUntil: () => {},
            });
            await assetResponse;
        }

        const staticCache = cacheStores.get('keben-static-v2')!;
        expect(staticCache.size).toBe(80);
        expect(staticCache.has('https://app.test/sounds/notify.wav')).toBe(true);
        expect(staticCache.has('https://app.test/sounds/pop.wav')).toBe(true);
        expect(staticCache.has('https://app.test/sounds/send.wav')).toBe(true);
        expect(staticCache.has('https://app.test/sounds/urgent.wav')).toBe(true);
        expect(staticCache.has('https://app.test/assets/chunk-0.js')).toBe(false);
    });

    it('resets active sound mute state and sweeps per-user or all sound-muted storage keys on logout', () => {
        const backing = new Map<string, string>();
        vi.stubGlobal('localStorage', {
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

        backing.set('keben:theme', 'dark');
        setActiveSoundMutedState('stu_1', true);
        setActiveSoundMutedState('stu_2', true);
        expect(isActiveSoundMuted()).toBe(true);

        resetActiveSoundState('stu_1');
        expect(isActiveSoundMuted()).toBe(false);
        expect(backing.has('keben:sound-muted:stu_1')).toBe(false);
        expect(backing.has('keben:sound-muted:stu_2')).toBe(true);
        expect(backing.get('keben:theme')).toBe('dark');

        setActiveSoundMutedState('stu_3', true);
        resetActiveSoundState(null);
        expect(isActiveSoundMuted()).toBe(false);
        expect(backing.has('keben:sound-muted:stu_2')).toBe(false);
        expect(backing.has('keben:sound-muted:stu_3')).toBe(false);
        expect(backing.get('keben:theme')).toBe('dark');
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
        expect(outcome).toEqual({ ok: true, permission: 'granted' });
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
            await expect(stalledTask).resolves.toEqual({ ok: true, permission: 'granted' });
            expect(pendingSubscribeSpy).not.toHaveBeenCalled();
        } finally {
            vi.useRealTimers();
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

        const soundResponse = await dispatchFetch('https://app.test/sounds/notify.wav');
        expect(soundResponse).toMatchObject({ status: 200, url: 'https://app.test/sounds/notify.wav' });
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
        const avatar = container.querySelector('.kb-toast-avatar');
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
