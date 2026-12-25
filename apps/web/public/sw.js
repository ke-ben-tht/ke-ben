const STATIC_CACHE_NAME = 'keben-static-v3';
const MAX_STATIC_CACHE_ENTRIES = 160;
const PRECACHE_SOUND_URLS = [
    '/sounds/notify.mp3',
    '/sounds/pop.mp3',
    '/sounds/send.mp3',
    '/sounds/urgent.mp3',
];
const PRECACHE_SOUND_URL_SET = new Set(PRECACHE_SOUND_URLS);
const RUNTIME_STATIC_PREFIXES = [
    '/sounds/',
    '/theme-init.js',
    '/favicon',
    '/android-chrome-',
    '/apple-touch-icon',
    '/safari-pinned-tab',
    '/brand-',
];

function sanitizeNotificationUrl(rawUrl) {
    if (typeof rawUrl !== 'string') {
        return '/';
    }
    const trimmed = rawUrl.trim();
    if (!trimmed.startsWith('/') || trimmed.startsWith('//') || trimmed.startsWith('/\\')) {
        return '/';
    }
    try {
        const parsed = new URL(trimmed, self.location.origin);
        if (parsed.origin !== self.location.origin) {
            return '/';
        }
        if (!parsed.pathname.startsWith('/') || parsed.pathname.startsWith('//')) {
            return '/';
        }
        return `${parsed.pathname}${parsed.search}${parsed.hash}`;
    } catch {
        return '/';
    }
}

function isProtectedPrecacheRequest(cacheRequest) {
    try {
        const parsed = new URL(cacheRequest.url, self.location.origin);
        return parsed.origin === self.location.origin && PRECACHE_SOUND_URL_SET.has(parsed.pathname);
    } catch {
        return false;
    }
}

function isImmutableAssetPath(pathname) {
    return pathname.startsWith('/assets/');
}

function isRuntimeStaticPath(pathname) {
    return RUNTIME_STATIC_PREFIXES.some((prefix) => pathname.startsWith(prefix));
}

function isCacheableFullBasicResponse(response) {
    return Boolean(response && response.status === 200 && response.type === 'basic');
}

async function storeInStaticCache(request, response, enforceCap) {
    if (!isCacheableFullBasicResponse(response)) {
        return;
    }
    try {
        const cache = await caches.open(STATIC_CACHE_NAME);
        await cache.put(request, response);
        if (!enforceCap) {
            return;
        }
        const keys = await cache.keys();
        if (keys.length <= MAX_STATIC_CACHE_ENTRIES) {
            return;
        }
        let remainingExcess = keys.length - MAX_STATIC_CACHE_ENTRIES;
        const keysToDelete = [];
        for (let entryIndex = 0; entryIndex < keys.length && remainingExcess > 0; entryIndex += 1) {
            if (isProtectedPrecacheRequest(keys[entryIndex])) {
                continue;
            }
            keysToDelete.push(keys[entryIndex]);
            remainingExcess -= 1;
        }
        if (keysToDelete.length > 0) {
            await Promise.all(keysToDelete.map((key) => cache.delete(key)));
        }
    } catch {
    }
}

self.addEventListener('install', (event) => {
    const precacheSounds =
        typeof caches !== 'undefined'
            ? caches
                  .open(STATIC_CACHE_NAME)
                  .then((cache) => cache.addAll(PRECACHE_SOUND_URLS))
                  .catch(() => {})
            : Promise.resolve();
    event.waitUntil(Promise.all([self.skipWaiting(), precacheSounds]));
});

self.addEventListener('activate', (event) => {
    const pruneOldCaches =
        typeof caches !== 'undefined'
            ? caches
                  .keys()
                  .then((keys) =>
                      Promise.all(
                          keys
                              .filter((key) => key.startsWith('keben-') && key !== STATIC_CACHE_NAME)
                              .map((key) => caches.delete(key).catch(() => false)),
                      ),
                  )
                  .catch(() => {})
            : Promise.resolve();
    event.waitUntil(pruneOldCaches.then(() => self.clients.claim()));
});

self.addEventListener('fetch', (event) => {
    if (typeof caches === 'undefined') {
        return;
    }
    const request = event.request;
    if (!request || request.method !== 'GET' || request.mode === 'navigate') {
        return;
    }
    if (request.headers && request.headers.has('range')) {
        return;
    }
    let url;
    try {
        url = new URL(request.url);
    } catch {
        return;
    }
    if (url.origin !== self.location.origin) {
        return;
    }
    const pathname = url.pathname;
    if (
        pathname === '/' ||
        pathname.endsWith('.html') ||
        pathname === '/sw.js' ||
        pathname === '/site.webmanifest' ||
        pathname.startsWith('/api/') ||
        pathname === '/healthz'
    ) {
        return;
    }

    const immutable = isImmutableAssetPath(pathname);
    const precachedSound = PRECACHE_SOUND_URL_SET.has(pathname);
    if (!immutable && !precachedSound && !isRuntimeStaticPath(pathname)) {
        return;
    }

    if (immutable || precachedSound) {
        event.respondWith(
            (async () => {
                try {
                    const cache = await caches.open(STATIC_CACHE_NAME);
                    const cached = await cache.match(request);
                    if (cached) {
                        return cached;
                    }
                } catch {
                }
                const response = await fetch(request);
                if (isCacheableFullBasicResponse(response)) {
                    event.waitUntil(storeInStaticCache(request, response.clone(), immutable));
                }
                return response;
            })(),
        );
        return;
    }

    event.respondWith(
        (async () => {
            let cached;
            try {
                const cache = await caches.open(STATIC_CACHE_NAME);
                cached = await cache.match(request);
            } catch {
                cached = undefined;
            }
            const networkUpdate = fetch(request).then((response) => {
                if (isCacheableFullBasicResponse(response)) {
                    event.waitUntil(storeInStaticCache(request, response.clone(), false));
                }
                return response;
            });
            if (cached) {
                event.waitUntil(networkUpdate.catch(() => {}));
                return cached;
            }
            return networkUpdate;
        })(),
    );
});

self.addEventListener('push', (event) => {
    let payload = {};
    if (event.data) {
        try {
            payload = event.data.json() || {};
        } catch {
            try {
                payload = { body: event.data.text() };
            } catch {
                payload = {};
            }
        }
    }

    const title = typeof payload.title === 'string' && payload.title.trim() ? payload.title.trim() : 'Kề Bên';
    const body = typeof payload.body === 'string' && payload.body.trim() ? payload.body.trim() : 'Bạn có thông báo mới.';
    const tag = typeof payload.tag === 'string' && payload.tag.trim() ? payload.tag.trim() : 'keben-notification';
    const url = sanitizeNotificationUrl(payload.url);
    const urgent = Boolean(payload.urgent);

    event.waitUntil(
        self.registration.showNotification(title, {
            body,
            tag,
            icon: '/android-chrome-192x192.png',
            badge: '/android-chrome-192x192.png',
            renotify: true,
            requireInteraction: urgent,
            data: {
                url,
                thread_id: typeof payload.thread_id === 'string' ? payload.thread_id : '',
                case_id: typeof payload.case_id === 'string' ? payload.case_id : '',
                urgent,
            },
        }),
    );
});

self.addEventListener('notificationclick', (event) => {
    event.notification.close();
    const data = event.notification.data || {};
    const targetUrl = sanitizeNotificationUrl(data.url);
    const origin = self.location.origin;

    event.waitUntil(
        self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then((clientsList) => {
            for (const client of clientsList) {
                if (typeof client.url === 'string' && client.url.startsWith(origin) && 'focus' in client) {
                    return client.focus().then((focused) => {
                        const target = focused || client;
                        target.postMessage({
                            type: 'keben-push-navigate',
                            url: targetUrl,
                            thread_id: typeof data.thread_id === 'string' ? data.thread_id : '',
                            case_id: typeof data.case_id === 'string' ? data.case_id : '',
                        });
                        return target;
                    });
                }
            }
            if (self.clients.openWindow) {
                return self.clients.openWindow(targetUrl);
            }
            return undefined;
        }),
    );
});
