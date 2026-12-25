import type { ApiClient } from '../api/client';

export type WebPushPermissionState = NotificationPermission | 'unsupported';

export type WebPushSubscribeReason =
    | 'subscribed'
    | 'desktop_only'
    | 'unsupported'
    | 'permission_dismissed'
    | 'permission_denied'
    | 'vapid_unconfigured'
    | 'session_changed'
    | 'subscribe_failed';

export interface WebPushSubscribeResult {
    ok: boolean;
    permission: WebPushPermissionState;
    reason: WebPushSubscribeReason;
}

const SW_SCRIPT_PATH = '/sw.js';
const SW_READY_TIMEOUT_MS = 5_000;

export function isWebPushSupported(): boolean {
    return (
        typeof window !== 'undefined' &&
        typeof navigator !== 'undefined' &&
        'serviceWorker' in navigator &&
        'PushManager' in window &&
        typeof Notification !== 'undefined'
    );
}

export function isDesktopNotificationSupported(): boolean {
    return typeof window !== 'undefined' && typeof Notification !== 'undefined';
}

export function getWebNotificationPermission(): WebPushPermissionState {
    if (!isDesktopNotificationSupported()) {
        return 'unsupported';
    }
    return Notification.permission;
}

export function urlBase64ToUint8Array(base64String: string): Uint8Array {
    const cleaned = base64String.trim();
    const padding = '='.repeat((4 - (cleaned.length % 4)) % 4);
    const base64 = (cleaned + padding).replace(/-/g, '+').replace(/_/g, '/');
    const raw = window.atob(base64);
    const output = new Uint8Array(raw.length);
    for (let i = 0; i < raw.length; i += 1) {
        output[i] = raw.charCodeAt(i);
    }
    return output;
}

function arrayBufferToBase64Url(buf: ArrayBuffer | null): string {
    if (!buf) {
        return '';
    }
    const bytes = new Uint8Array(buf);
    let binary = '';
    for (let i = 0; i < bytes.length; i += 1) {
        binary += String.fromCharCode(bytes[i]);
    }
    return window.btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

async function waitForActiveServiceWorker(
    registration: ServiceWorkerRegistration,
): Promise<ServiceWorkerRegistration | null> {
    if (registration.active) {
        return registration;
    }
    const readyPromise = navigator.serviceWorker.ready;
    if (!readyPromise || typeof readyPromise.then !== 'function') {
        return registration;
    }
    let readyTimeoutId: ReturnType<typeof setTimeout> | null = null;
    try {
        const readyOrFallback = readyPromise
            .then((activeRegistration) => activeRegistration || (registration.active ? registration : null))
            .catch(() => (registration.active ? registration : null));
        const timeoutFallback = new Promise<ServiceWorkerRegistration | null>((resolve) => {
            readyTimeoutId = setTimeout(
                () => resolve(registration.active ? registration : null),
                SW_READY_TIMEOUT_MS,
            );
        });
        return await Promise.race([readyOrFallback, timeoutFallback]);
    } finally {
        if (readyTimeoutId !== null) {
            clearTimeout(readyTimeoutId);
        }
    }
}

async function getOrRegisterServiceWorker(): Promise<ServiceWorkerRegistration | null> {
    if (typeof navigator === 'undefined' || !('serviceWorker' in navigator)) {
        return null;
    }
    try {
        const existing = await navigator.serviceWorker.getRegistration('/');
        const registration =
            existing ?? (await navigator.serviceWorker.register(SW_SCRIPT_PATH, { scope: '/' }));
        if (!registration) {
            return null;
        }
        return await waitForActiveServiceWorker(registration);
    } catch {
        return null;
    }
}

function captureSessionGuard(client: ApiClient): () => boolean {
    const hasEpoch = typeof client.getSessionEpoch === 'function';
    const hasToken = typeof client.getToken === 'function';
    const startEpoch = hasEpoch ? client.getSessionEpoch() : null;
    const startToken = hasToken ? client.getToken() : null;
    return () => {
        if (hasEpoch && client.getSessionEpoch() !== startEpoch) {
            return false;
        }
        if (hasToken) {
            const currentToken = client.getToken();
            if (!currentToken || currentToken !== startToken) {
                return false;
            }
        }
        return true;
    };
}

async function syncPushSubscriptionWithServer(
    client: ApiClient,
    registration: ServiceWorkerRegistration,
    isSameSession: () => boolean,
): Promise<'subscribed' | 'vapid_unconfigured' | 'session_changed' | 'subscribe_failed'> {
    if (!registration.pushManager || !isSameSession()) {
        return !isSameSession() ? 'session_changed' : 'subscribe_failed';
    }
    let subscription = await registration.pushManager.getSubscription();
    if (!isSameSession()) {
        return 'session_changed';
    }
    if (!subscription) {
        const publicKey = await client.getVAPIDPublicKey();
        if (!isSameSession()) {
            return 'session_changed';
        }
        if (!publicKey) {
            return 'vapid_unconfigured';
        }
        const keyBytes = urlBase64ToUint8Array(publicKey);
        const applicationServerKey = new Uint8Array(keyBytes.length);
        applicationServerKey.set(keyBytes);
        subscription = await registration.pushManager.subscribe({
            userVisibleOnly: true,
            applicationServerKey,
        });
        if (!isSameSession()) {
            await subscription.unsubscribe().catch(() => {});
            return 'session_changed';
        }
    }
    const json = typeof subscription.toJSON === 'function' ? subscription.toJSON() : null;
    const p256dh = json?.keys?.p256dh || arrayBufferToBase64Url(subscription.getKey('p256dh'));
    const auth = json?.keys?.auth || arrayBufferToBase64Url(subscription.getKey('auth'));
    if (!isSameSession()) {
        return 'session_changed';
    }
    if (!subscription.endpoint || !p256dh || !auth) {
        return 'subscribe_failed';
    }
    await client.upsertPushSubscription({
        endpoint: subscription.endpoint,
        keys: { p256dh, auth },
    });
    return 'subscribed';
}

export async function ensureWebPushSubscribed(
    client: ApiClient,
): Promise<WebPushSubscribeResult> {
    if (!isDesktopNotificationSupported()) {
        return { ok: false, permission: 'unsupported', reason: 'unsupported' };
    }
    const isSameSession = captureSessionGuard(client);
    let permission: NotificationPermission = Notification.permission;
    if (permission === 'default') {
        try {
            permission = await Notification.requestPermission();
        } catch {
            permission = Notification.permission;
        }
    }
    if (!isSameSession()) {
        return { ok: false, permission, reason: 'session_changed' };
    }
    if (permission === 'denied') {
        return { ok: false, permission, reason: 'permission_denied' };
    }
    if (permission !== 'granted') {
        return { ok: false, permission, reason: 'permission_dismissed' };
    }
    if (!isWebPushSupported()) {
        return { ok: true, permission, reason: 'desktop_only' };
    }
    try {
        const registration = await getOrRegisterServiceWorker();
        if (!isSameSession()) {
            return { ok: false, permission, reason: 'session_changed' };
        }
        if (!registration) {
            return { ok: false, permission, reason: 'subscribe_failed' };
        }
        const reason = await syncPushSubscriptionWithServer(client, registration, isSameSession);
        return { ok: reason === 'subscribed', permission, reason };
    } catch {
        return { ok: false, permission, reason: 'subscribe_failed' };
    }
}

export async function syncExistingWebPushSubscription(client: ApiClient): Promise<boolean> {
    if (!isWebPushSupported() || Notification.permission !== 'granted') {
        return false;
    }
    const isSameSession = captureSessionGuard(client);
    if (!isSameSession()) {
        return false;
    }
    try {
        const registration = await getOrRegisterServiceWorker();
        if (!registration || !isSameSession()) {
            return false;
        }
        return (await syncPushSubscriptionWithServer(client, registration, isSameSession)) === 'subscribed';
    } catch {
        return false;
    }
}

export interface UnsubscribeWebPushOptions {
    suppressUnauthorizedCallback?: boolean;
    timeoutMs?: number;
    authToken?: string;
    shouldContinue?: () => boolean;
}

export async function unsubscribeWebPush(
    client: ApiClient,
    options?: UnsubscribeWebPushOptions,
): Promise<void> {
    if (typeof navigator === 'undefined' || !('serviceWorker' in navigator)) {
        return;
    }
    if (options?.shouldContinue && !options.shouldContinue()) {
        return;
    }
    try {
        const registration = await navigator.serviceWorker.getRegistration('/');
        const subscription = await registration?.pushManager?.getSubscription();
        if (!subscription) {
            return;
        }
        if (options?.shouldContinue && !options.shouldContinue()) {
            return;
        }
        try {
            const hasDeleteOptions =
                options?.suppressUnauthorizedCallback !== undefined ||
                options?.timeoutMs !== undefined ||
                options?.authToken !== undefined;
            if (hasDeleteOptions && options) {
                await client.deletePushSubscription(subscription.endpoint, {
                    suppressUnauthorizedCallback: options.suppressUnauthorizedCallback,
                    timeoutMs: options.timeoutMs,
                    authToken: options.authToken,
                });
            } else {
                await client.deletePushSubscription(subscription.endpoint);
            }
        } catch {
        }
        if (options?.shouldContinue && !options.shouldContinue()) {
            return;
        }
        try {
            await subscription.unsubscribe();
        } catch {
        }
    } catch {
    }
}

export async function unsubscribeLocalWebPush(
    shouldContinue?: () => boolean,
): Promise<void> {
    if (typeof navigator === 'undefined' || !('serviceWorker' in navigator)) {
        return;
    }
    if (shouldContinue && !shouldContinue()) {
        return;
    }
    try {
        const registration = await navigator.serviceWorker.getRegistration('/');
        const subscription = await registration?.pushManager?.getSubscription();
        if (!subscription) {
            return;
        }
        if (shouldContinue && !shouldContinue()) {
            return;
        }
        try {
            await subscription.unsubscribe();
        } catch {
        }
    } catch {
    }
}

export function showDesktopNotification(
    title: string,
    options: {
        body: string;
        tag: string;
        requireInteraction?: boolean;
        onClick?: () => void;
    },
): void {
    if (!isDesktopNotificationSupported() || Notification.permission !== 'granted') {
        return;
    }
    if (typeof document !== 'undefined' && document.visibilityState === 'visible') {
        return;
    }
    try {
        const notification = new Notification(title, {
            body: options.body,
            tag: options.tag,
            icon: '/android-chrome-192x192.png',
            requireInteraction: options.requireInteraction,
        });
        notification.onclick = () => {
            try {
                window.focus();
            } catch {
            }
            notification.close();
            options.onClick?.();
        };
    } catch {
    }
}
