import { describe, expect, it, vi } from 'vitest';

const waitForFast: typeof vi.waitFor = (callback, options) =>
    vi.waitFor(
        callback,
        typeof options === 'number'
            ? { timeout: options, interval: 5 }
            : { interval: 5, ...options },
    );
import {
    SSEFrameParser,
    computeReconnectDelayMs,
    connectCounselorEvents,
    connectFriendEvents,
    parseCaseEvent,
    parseFriendEvent,
    type SSEConnectionStatus,
} from './sse';
import type { CaseSSEEvent, FriendSSEEvent } from '../types/api';

function streamFromChunks(chunks: Uint8Array[]): ReadableStream<Uint8Array> {
    let index = 0;
    return new ReadableStream<Uint8Array>({
        pull(controller) {
            if (index < chunks.length) {
                controller.enqueue(chunks[index]);
                index += 1;
                return;
            }
            controller.close();
        },
    });
}

function controlledStream(signal?: AbortSignal | null): {
    stream: ReadableStream<Uint8Array>;
    pushText: (text: string) => void;
    close: () => void;
} {
    let controllerRef: ReadableStreamDefaultController<Uint8Array> | null = null;
    const encoder = new TextEncoder();

    const abortSafely = () => {
        try {
            controllerRef?.error(new DOMException('Aborted', 'AbortError'));
        } catch {
        }
    };

    const stream = new ReadableStream<Uint8Array>({
        start(controller) {
            controllerRef = controller;
            if (signal?.aborted) {
                abortSafely();
            } else {
                signal?.addEventListener('abort', abortSafely, { once: true });
            }
        },
    });

    return {
        stream,
        pushText(text: string) {
            controllerRef?.enqueue(encoder.encode(text));
        },
        close() {
            try {
                controllerRef?.close();
            } catch {
            }
        },
    };
}

describe('SSEFrameParser', () => {
    it('parses multi-chunk frames, ignores keepalive comments, and handles CRLF + multi-line data', () => {
        const parser = new SSEFrameParser();

        expect(parser.push(': connected\r\n\r\n')).toEqual([]);
        expect(parser.push(': ping\n\n')).toEqual([]);

        const part1 = parser.push('event: red_case_created\r\ndata: {"case_id":"cas_1",');
        expect(part1).toEqual([]);

        const part2 = parser.push('"case_code":"KB-AB12CD"}\r\n\r\n');
        expect(part2).toEqual([
            {
                event: 'red_case_created',
                data: '{"case_id":"cas_1","case_code":"KB-AB12CD"}',
            },
        ]);

        const multiLine = parser.push('id: 42\nevent: case_message\ndata: line one\ndata: line two\n\n');
        expect(multiLine).toEqual([
            {
                id: '42',
                event: 'case_message',
                data: 'line one\nline two',
            },
        ]);
    });

    it('enforces frame buffer caps, resets cleanly on breach, and flushes via finish()', () => {
        const capped = new SSEFrameParser(64);
        expect(() => capped.push('data: ' + 'x'.repeat(70))).toThrow(
            'SSE frame buffer exceeded maximum size',
        );
        expect(capped.push('event: ok\ndata: recovered\n\n')).toEqual([
            { event: 'ok', data: 'recovered' },
        ]);

        expect(() =>
            capped.push('data: ' + 'a'.repeat(40) + '\ndata: ' + 'b'.repeat(40) + '\n'),
        ).toThrow('SSE frame buffer exceeded maximum size');

        expect(capped.push('event: trailing\ndata: partial')).toEqual([]);
        expect(capped.finish()).toEqual([{ event: 'trailing', data: 'partial' }]);
    });
});

describe('connectCounselorEvents', () => {
    it('sends bearer header (not URL token), parses UTF-8 split chunks, and skips keepalive comments', async () => {
        const encoder = new TextEncoder();
        const rawPayload =
            ': connected\n\n' +
            'event: red_case_created\n' +
            'data: {"type":"red_case_created","case_id":"cas_9","case_code":"KB-999AAA","school_id":"sch_1","lane":"red","created_at":"2026-12-03T09:00:00Z"}\n\n' +
            ': ping\n\n' +
            'event: case_message\n' +
            'data: {"type":"case_message","case_id":"cas_9","case_code":"KB-999AAA","school_id":"sch_1","lane":"red","sender_role":"student","created_at":"2026-12-03T09:01:00Z"}\n\n';

        const bytes = encoder.encode(rawPayload);
        const chunks: Uint8Array[] = [];
        for (let offset = 0; offset < bytes.length; offset += 11) {
            chunks.push(bytes.slice(offset, offset + 11));
        }

        const controlled = controlledStream();
        let callCount = 0;
        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            callCount += 1;
            const url = typeof input === 'string' ? input : input.toString();
            expect(url).toBe('/api/counselor/events');
            expect(url).not.toContain('secret-token');

            const headers = new Headers(init?.headers);
            expect(headers.get('Authorization')).toBe('Bearer secret-token');
            expect(headers.get('Accept')).toBe('text/event-stream');

            if (callCount === 1) {
                return new Response(streamFromChunks(chunks), {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            return new Response(controlled.stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const events: CaseSSEEvent[] = [];
        const statuses: SSEConnectionStatus[] = [];

        const disconnect = connectCounselorEvents(
            'secret-token',
            (event) => events.push(event),
            (status) => statuses.push(status),
            { fetch: fetchMock, baseDelayMs: 5, maxDelayMs: 10, jitterRatio: 0 },
        );

        await waitForFast(() => {
            expect(events).toHaveLength(2);
        });

        expect(events[0]).toMatchObject({
            type: 'red_case_created',
            case_id: 'cas_9',
            case_code: 'KB-999AAA',
            school_id: 'sch_1',
            lane: 'red',
        });
        expect(events[1]).toMatchObject({
            type: 'case_message',
            case_id: 'cas_9',
            sender_role: 'student',
        });

        disconnect();
        expect(statuses).toContain('connecting');
        expect(statuses).toContain('connected');
        expect(statuses[statuses.length - 1]).toBe('disconnected');
    });

    it('stops without reconnecting on 401 and emits forbidden without unauthorized on 403', async () => {
        const fetchMock401 = vi.fn<typeof fetch>(async () => {
            return new Response(JSON.stringify({ error: 'unauthorized' }), {
                status: 401,
                headers: { 'Content-Type': 'application/json' },
            });
        });

        const statuses401: SSEConnectionStatus[] = [];
        const disconnect401 = connectCounselorEvents(
            'expired-token',
            () => {},
            (status) => statuses401.push(status),
            { fetch: fetchMock401, baseDelayMs: 5, jitterRatio: 0 },
        );

        await waitForFast(() => {
            expect(statuses401).toContain('unauthorized');
        });

        await new Promise((resolve) => setTimeout(resolve, 25));
        expect(fetchMock401).toHaveBeenCalledTimes(1);
        expect(statuses401).toEqual(['connecting', 'unauthorized']);

        disconnect401();
        expect(statuses401).toEqual(['connecting', 'unauthorized']);

        const fetchMock403 = vi.fn<typeof fetch>(async () => {
            return new Response(JSON.stringify({ error: 'forbidden' }), {
                status: 403,
                headers: { 'Content-Type': 'application/json' },
            });
        });

        const statuses403: SSEConnectionStatus[] = [];
        const disconnect403 = connectCounselorEvents(
            'forbidden-token',
            () => {},
            (status) => statuses403.push(status),
            { fetch: fetchMock403, baseDelayMs: 5, jitterRatio: 0 },
        );

        await waitForFast(() => {
            expect(statuses403).toContain('forbidden');
        });
        await new Promise((resolve) => setTimeout(resolve, 25));
        expect(fetchMock403).toHaveBeenCalledTimes(1);
        expect(statuses403).toEqual(['connecting', 'forbidden']);

        disconnect403();
        expect(statuses403).toEqual(['connecting', 'forbidden']);
    });

    it('reconnects with backoff after transient failure and cleans up cleanly', async () => {
        let attempts = 0;
        const controlled = controlledStream();

        const fetchMock = vi.fn<typeof fetch>(async () => {
            attempts += 1;
            if (attempts === 1) {
                return new Response('service unavailable', { status: 503 });
            }
            return new Response(controlled.stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const events: CaseSSEEvent[] = [];
        const statuses: SSEConnectionStatus[] = [];
        const disconnect = connectCounselorEvents(
            'counselor-token',
            (event) => events.push(event),
            (status) => statuses.push(status),
            { fetch: fetchMock, baseDelayMs: 5, maxDelayMs: 20, jitterRatio: 0 },
        );

        await waitForFast(() => {
            expect(attempts).toBe(2);
            expect(statuses).toContain('connected');
        });

        controlled.pushText(
            'event: red_case_escalated\ndata: {"case_id":"cas_2","case_code":"KB-ESC001","school_id":"sch_2","lane":"red","created_at":"2026-12-03T09:05:00Z"}\n\n',
        );

        await waitForFast(() => {
            expect(events).toHaveLength(1);
        });

        expect(events[0].type).toBe('red_case_escalated');
        expect(statuses).toContain('reconnecting');

        disconnect();
        expect(statuses[statuses.length - 1]).toBe('disconnected');
    });

    it('emits reconnecting only once on clean EOF, parses case_updated, and ignores invalid JSON or arrays', async () => {
        const encoder = new TextEncoder();
        let calls = 0;
        const controlled = controlledStream();

        const fetchMock = vi.fn<typeof fetch>(async () => {
            calls += 1;
            if (calls === 1) {
                return new Response(
                    streamFromChunks([
                        encoder.encode(
                            'event: case_updated\ndata: {"case_id":"cas_7","case_code":"KB-UPD007","school_id":"sch_1","lane":"orange","created_at":"2026-12-03T10:00:00Z"}\n\n' +
                                'event: case_updated\ndata: []\n\n' +
                                'event: case_updated\ndata: {bad-json\n\n',
                        ),
                    ]),
                    { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
                );
            }
            return new Response(controlled.stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const events: CaseSSEEvent[] = [];
        const statuses: SSEConnectionStatus[] = [];
        const disconnect = connectCounselorEvents(
            'counselor-token',
            (event) => events.push(event),
            (status) => statuses.push(status),
            { fetch: fetchMock, baseDelayMs: 5, maxDelayMs: 10, jitterRatio: 0 },
        );

        await waitForFast(() => {
            expect(calls).toBe(2);
            expect(statuses).toEqual(['connecting', 'connected', 'reconnecting', 'connected']);
        });

        expect(events).toHaveLength(1);
        expect(events[0]).toMatchObject({ type: 'case_updated', case_id: 'cas_7', lane: 'orange' });
        disconnect();
    });

    it('emits disconnected when offline or after prolonged failures and wakes immediately on online event', async () => {
        const originalOnLine = Object.getOwnPropertyDescriptor(Navigator.prototype, 'onLine');
        let onlineValue = false;
        Object.defineProperty(navigator, 'onLine', {
            configurable: true,
            get: () => onlineValue,
        });

        let attempts = 0;
        const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            attempts += 1;
            if (attempts <= 3) {
                return new Response('down', { status: 503 });
            }
            return new Response(controlledStream(init?.signal).stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const statuses: SSEConnectionStatus[] = [];
        let disconnect = () => {};
        try {
            disconnect = connectCounselorEvents(
                'counselor-token',
                () => {},
                (status) => statuses.push(status),
                { fetch: fetchMock, baseDelayMs: 5, maxDelayMs: 10, jitterRatio: 0, offlineAfterAttempts: 2 },
            );

            await waitForFast(() => {
                expect(statuses).toEqual(['disconnected']);
            });
            expect(fetchMock).toHaveBeenCalledTimes(0);

            onlineValue = true;
            window.dispatchEvent(new Event('online'));

            await waitForFast(() => {
                expect(attempts).toBe(4);
                expect(statuses).toContain('reconnecting');
                expect(statuses).toContain('disconnected');
                expect(statuses[statuses.length - 1]).toBe('connected');
            });

            onlineValue = false;
            window.dispatchEvent(new Event('offline'));
            await waitForFast(() => {
                expect(statuses[statuses.length - 1]).toBe('disconnected');
            });

            onlineValue = true;
            window.dispatchEvent(new Event('online'));
            await waitForFast(() => {
                expect(attempts).toBe(5);
                expect(statuses[statuses.length - 1]).toBe('connected');
            });
        } finally {
            disconnect();
            if (originalOnLine) {
                Object.defineProperty(navigator, 'onLine', originalOnLine);
            } else {
                Reflect.deleteProperty(navigator, 'onLine');
            }
        }
    });

    it('reconnects immediately without backoff delay on rapid offline -> online flap during pending fetch', async () => {
        const originalOnLine = Object.getOwnPropertyDescriptor(Navigator.prototype, 'onLine');
        let onlineValue = true;
        Object.defineProperty(navigator, 'onLine', {
            configurable: true,
            get: () => onlineValue,
        });

        let calls = 0;
        const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            calls += 1;
            if (calls === 1) {
                return new Promise<Response>((_resolve, reject) => {
                    init?.signal?.addEventListener(
                        'abort',
                        () => reject(new DOMException('Aborted', 'AbortError')),
                        { once: true },
                    );
                });
            }
            return new Response(controlledStream(init?.signal).stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const statuses: SSEConnectionStatus[] = [];
        let disconnect = () => {};
        const startedAt = Date.now();
        try {
            disconnect = connectCounselorEvents(
                'counselor-token',
                () => {},
                (status) => statuses.push(status),
                { fetch: fetchMock, baseDelayMs: 5000, maxDelayMs: 10000, jitterRatio: 0 },
            );

            await waitForFast(() => {
                expect(calls).toBe(1);
            });

            onlineValue = false;
            window.dispatchEvent(new Event('offline'));
            onlineValue = true;
            window.dispatchEvent(new Event('online'));

            await waitForFast(
                () => {
                    expect(calls).toBe(2);
                    expect(statuses[statuses.length - 1]).toBe('connected');
                },
                { timeout: 150 },
            );

            expect(Date.now() - startedAt).toBeLessThan(150);
            expect(statuses).toEqual(['connecting', 'disconnected', 'connecting', 'connected']);
        } finally {
            disconnect();
            if (originalOnLine) {
                Object.defineProperty(navigator, 'onLine', originalOnLine);
            } else {
                Reflect.deleteProperty(navigator, 'onLine');
            }
        }
    });

    it('ignores empty or malformed SSE frames with missing type/case_id or non-string fields', async () => {
        expect(parseCaseEvent({ event: 'message', data: '{}' })).toBeNull();
        expect(parseCaseEvent({ event: 'case_updated', data: '{}' })).toBeNull();
        expect(
            parseCaseEvent({
                event: 'message',
                data: '{"type":"case_message","case_id":"cas_1","case_code":{"bad":1}}',
            }),
        ).toBeNull();
        expect(
            parseCaseEvent({
                event: 'message',
                data: '{"type":"case_message","case_id":"cas_1","school_id":123}',
            }),
        ).toBeNull();
        expect(
            parseCaseEvent({
                event: 'message',
                data: '{"type":"case_message","case_id":"cas_1","lane":"purple"}',
            }),
        ).toBeNull();

        const encoder = new TextEncoder();
        const payload =
            'data: {}\n\n' +
            'event: case_updated\ndata: {"case_id":""}\n\n' +
            'event: case_message\ndata: {"type":"case_message","case_id":"cas_1","case_code":{"bad":1}}\n\n' +
            'event: case_message\ndata: {"type":"case_message","case_id":"cas_1","case_code":"KB-OK1","school_id":"sch_1","lane":"orange","created_at":"2026-12-03T10:00:00Z"}\n\n';

        const controlled = controlledStream();
        let calls = 0;
        const fetchMock = vi.fn<typeof fetch>(async () => {
            calls += 1;
            if (calls === 1) {
                return new Response(streamFromChunks([encoder.encode(payload)]), {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            return new Response(controlled.stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const events: CaseSSEEvent[] = [];
        const disconnect = connectCounselorEvents(
            'counselor-token',
            (event) => events.push(event),
            () => {},
            { fetch: fetchMock, baseDelayMs: 5, maxDelayMs: 10, jitterRatio: 0 },
        );

        await waitForFast(() => {
            expect(calls).toBe(2);
        });
        expect(events).toHaveLength(1);
        expect(events[0]).toMatchObject({
            type: 'case_message',
            case_id: 'cas_1',
            case_code: 'KB-OK1',
            school_id: 'sch_1',
            lane: 'orange',
        });

        disconnect();
    });

    it('sends Last-Event-ID header when reconnecting after receiving an event id', async () => {
        const encoder = new TextEncoder();
        const firstPayload =
            ': connected\n\n' +
            'id: 42\n' +
            'event: red_case_created\n' +
            'data: {"type":"red_case_created","case_id":"cas_42","case_code":"KB-042","school_id":"sch_1","lane":"red","created_at":"2026-12-03T09:00:00Z"}\n\n';
        const controlled = controlledStream();
        const seenLastIds: (string | null)[] = [];
        let calls = 0;

        const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            calls += 1;
            const headers = new Headers(init?.headers);
            seenLastIds.push(headers.get('Last-Event-ID'));
            if (calls === 1) {
                return new Response(streamFromChunks([encoder.encode(firstPayload)]), {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            return new Response(controlled.stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const disconnect = connectCounselorEvents(
            'counselor-token',
            () => {},
            () => {},
            { fetch: fetchMock, baseDelayMs: 5, maxDelayMs: 10, jitterRatio: 0 },
        );

        await waitForFast(() => {
            expect(calls).toBe(2);
        });
        expect(seenLastIds).toEqual([null, '42']);

        disconnect();
    });

    it('emits unauthorized on 403 account disabled so the session logs out', async () => {
        const fetchMock = vi.fn<typeof fetch>(async () => {
            return new Response(JSON.stringify({ error: 'account disabled' }), {
                status: 403,
                headers: { 'Content-Type': 'application/json' },
            });
        });

        const statuses: SSEConnectionStatus[] = [];
        const disconnect = connectCounselorEvents(
            'disabled-token',
            () => {},
            (status) => statuses.push(status),
            { fetch: fetchMock, baseDelayMs: 5, jitterRatio: 0 },
        );

        await waitForFast(() => {
            expect(statuses).toContain('unauthorized');
        });
        expect(statuses).toEqual(['connecting', 'unauthorized']);
        expect(fetchMock).toHaveBeenCalledTimes(1);
        disconnect();
    });

    it('parses counselor resync frames without case_id and honors 503 Retry-After delay', async () => {
        expect(
            parseCaseEvent({
                id: 'boot1-9',
                event: 'resync',
                data: '{"type":"resync","created_at":"2026-12-09T07:00:00Z"}',
            }),
        ).toEqual({
            type: 'resync',
            case_id: '',
            case_code: '',
            school_id: '',
            lane: 'green',
            created_at: '2026-12-09T07:00:00Z',
        });
        expect(parseCaseEvent({ event: 'resync', data: '{}' })).toEqual({
            type: 'resync',
            case_id: '',
            case_code: '',
            school_id: '',
            lane: 'green',
            created_at: '',
        });
        expect(
            parseCaseEvent({
                event: 'resync',
                data: '{"type":"resync","created_at":123}',
            }),
        ).toBeNull();

        vi.useFakeTimers();
        let disconnect = () => {};
        try {
            const encoder = new TextEncoder();
            const seenLastIds: Array<string | null> = [];
            let calls = 0;

            const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
                calls += 1;
                const headers = new Headers(init?.headers);
                seenLastIds.push(headers.get('Last-Event-ID'));
                if (calls === 1) {
                    return new Response('shutting down', {
                        status: 503,
                        headers: { 'Retry-After': '5' },
                    });
                }
                if (calls === 2) {
                    const resyncPayload =
                        'id: boot1-9\n' +
                        'event: resync\n' +
                        'data: {"type":"resync","created_at":"2026-12-09T07:00:00Z"}\n\n';
                    return new Response(streamFromChunks([encoder.encode(resyncPayload)]), {
                        status: 200,
                        headers: { 'Content-Type': 'text/event-stream' },
                    });
                }
                return new Response(controlledStream(init?.signal).stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            });

            const events: CaseSSEEvent[] = [];
            const statuses: SSEConnectionStatus[] = [];
            disconnect = connectCounselorEvents(
                'counselor-token',
                (event) => events.push(event),
                (status) => statuses.push(status),
                { fetch: fetchMock, baseDelayMs: 50, maxDelayMs: 100, jitterRatio: 0 },
            );

            await vi.advanceTimersByTimeAsync(0);
            expect(calls).toBe(1);
            expect(statuses).toEqual(['connecting', 'reconnecting']);

            await vi.advanceTimersByTimeAsync(4999);
            expect(calls).toBe(1);

            await vi.advanceTimersByTimeAsync(1);
            expect(calls).toBe(2);
            expect(events).toEqual([
                {
                    type: 'resync',
                    case_id: '',
                    case_code: '',
                    school_id: '',
                    lane: 'green',
                    created_at: '2026-12-09T07:00:00Z',
                },
            ]);

            await vi.advanceTimersByTimeAsync(50);
            expect(calls).toBe(2);
            await vi.advanceTimersByTimeAsync(50);
            expect(calls).toBe(3);
            expect(seenLastIds).toEqual([null, null, 'boot1-9']);
        } finally {
            disconnect();
            vi.useRealTimers();
        }
    });

    it('isolates onEvent throws, keeps backoff on instant single-event drops, and skips invalid-frame or unterminated ids', async () => {
        vi.useFakeTimers();
        const encoder = new TextEncoder();
        const seenLastIds: Array<string | null> = [];
        let calls = 0;

        const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            calls += 1;
            const headers = new Headers(init?.headers);
            seenLastIds.push(headers.get('Last-Event-ID'));
            if (calls === 1) {
                const payload =
                    'id: 40\n' +
                    'event: resync\n' +
                    'data: {"type":"resync","created_at":"2026-12-09T07:00:00Z"}\n\n' +
                    'id: 41\n' +
                    'event: case_updated\n' +
                    'data: {broken-json\n\n' +
                    'id: 42\n' +
                    'event: case_updated\n' +
                    'data: {"case_id":"cas_ok","case_code":"KB-OK","school_id":"sch_1","lane":"orange","created_at":"2026-12-09T07:01:00Z"}\n\n' +
                    'id: 43\n' +
                    'event: case_updated\n' +
                    'data: {"case_id":"cas_truncated","lane":"orange"}';
                return new Response(streamFromChunks([encoder.encode(payload)]), {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (calls === 2) {
                const payload =
                    'id: 44\n' +
                    'event: case_updated\n' +
                    'data: {still-broken\n\n';
                return new Response(streamFromChunks([encoder.encode(payload)]), {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            return new Response(controlledStream(init?.signal).stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const received: CaseSSEEvent[] = [];
        let threwOnce = false;
        const disconnect = connectCounselorEvents(
            'counselor-token',
            (event) => {
                received.push(event);
                if (!threwOnce) {
                    threwOnce = true;
                    throw new Error('consumer failure');
                }
            },
            () => {},
            {
                fetch: fetchMock,
                baseDelayMs: 100,
                maxDelayMs: 1000,
                jitterRatio: 0,
                healthyConnectionMs: 5000,
            },
        );

        try {
            await vi.advanceTimersByTimeAsync(0);
            expect(calls).toBe(1);
            expect(received.map((item) => item.type)).toEqual(['resync', 'case_updated']);
            expect(received[1].case_id).toBe('cas_ok');

            await vi.advanceTimersByTimeAsync(99);
            expect(calls).toBe(1);
            await vi.advanceTimersByTimeAsync(1);
            expect(calls).toBe(2);
            expect(seenLastIds[1]).toBe('42');

            await vi.advanceTimersByTimeAsync(199);
            expect(calls).toBe(2);
            await vi.advanceTimersByTimeAsync(1);
            expect(calls).toBe(3);
            expect(seenLastIds[2]).toBe('42');
        } finally {
            disconnect();
            vi.useRealTimers();
        }
    });
});

describe('connectFriendEvents', () => {
    it('streams /api/friends/events, parses all friend event types, skips malformed frames, and forwards Last-Event-ID', async () => {
        expect(parseFriendEvent({ event: 'friend_typing', data: '{"friendship_id":"fr_1"}' })).toBeNull();
        expect(
            parseFriendEvent({
                event: 'friend_message_recalled',
                data: '{"friendship_id":"fr_1"}',
            }),
        ).toBeNull();
        expect(
            parseFriendEvent({
                event: 'friendship_updated',
                data: '{"action":"unknown","friendship_id":"fr_1"}',
            }),
        ).toBeNull();

        const encoder = new TextEncoder();
        const payload =
            ': connected\n\n' +
            'id: 101\n' +
            'event: friend_message\n' +
            'data: {"type":"friend_message","friendship_id":"fr_1","message":{"id":"fmsg_10","friendship_id":"fr_1","is_mine":false,"sender_name":"Lan Chi","body":"Tin mới","created_at":"2026-12-08T05:00:00Z"},"created_at":"2026-12-08T05:00:00Z"}\n\n' +
            'id: 102\n' +
            'event: friend_reaction\n' +
            'data: {"type":"friend_reaction","friendship_id":"fr_1","message_id":"fmsg_10","reactions":[{"emoji":"❤️","count":1,"reacted_by_me":false}],"created_at":"2026-12-08T05:00:02Z"}\n\n' +
            'id: 103\n' +
            'event: friend_typing\n' +
            'data: {"type":"friend_typing","friendship_id":"fr_1","is_typing":true,"expires_in_ms":4500,"created_at":"2026-12-08T05:00:03Z"}\n\n' +
            'id: 104\n' +
            'event: friendship_updated\n' +
            'data: {"type":"friendship_updated","action":"removed","friendship_id":"fr_2","created_at":"2026-12-08T05:00:04Z"}\n\n' +
            'id: 105\n' +
            'event: friend_message_recalled\n' +
            'data: {"type":"friend_message_recalled","friendship_id":"fr_1","message_id":"fmsg_10","message":{"id":"fmsg_10","friendship_id":"fr_1","is_mine":false,"sender_name":"Lan Chi","body":"","created_at":"2026-12-08T05:00:00Z","recalled":true,"recalled_at":"2026-12-08T05:01:00Z"},"is_latest_message":true,"recalled_at":"2026-12-08T05:01:00Z","created_at":"2026-12-08T05:01:00Z"}\n\n' +
            'id: 106\n' +
            'event: resync\n' +
            'data: {"type":"resync","created_at":"2026-12-08T05:00:05Z"}\n\n' +
            'event: friend_message\n' +
            'data: {"friendship_id":"fr_1","message":{"id":""}}\n\n';

        const controlled = controlledStream();
        const seenUrls: string[] = [];
        const seenLastIds: (string | null)[] = [];
        let calls = 0;

        const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
            calls += 1;
            seenUrls.push(typeof input === 'string' ? input : input.toString());
            const headers = new Headers(init?.headers);
            expect(headers.get('Authorization')).toBe('Bearer friend-token');
            seenLastIds.push(headers.get('Last-Event-ID'));
            if (calls === 1) {
                return new Response(streamFromChunks([encoder.encode(payload)]), {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            return new Response(controlled.stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const events: FriendSSEEvent[] = [];
        const statuses: SSEConnectionStatus[] = [];
        const disconnect = connectFriendEvents(
            'friend-token',
            (event) => events.push(event),
            (status) => statuses.push(status),
            { fetch: fetchMock, baseDelayMs: 5, maxDelayMs: 10, jitterRatio: 0 },
        );

        await waitForFast(() => {
            expect(calls).toBe(2);
            expect(events).toHaveLength(6);
        });

        expect(seenUrls).toEqual(['/api/friends/events', '/api/friends/events']);
        expect(seenLastIds).toEqual([null, '106']);
        expect(events.map((item) => item.type)).toEqual([
            'friend_message',
            'friend_reaction',
            'friend_typing',
            'friendship_updated',
            'friend_message_recalled',
            'resync',
        ]);
        expect(events[4]).toMatchObject({
            type: 'friend_message_recalled',
            friendship_id: 'fr_1',
            message_id: 'fmsg_10',
            is_latest_message: true,
            recalled_at: '2026-12-08T05:01:00Z',
            message: { id: 'fmsg_10', recalled: true, body: '' },
        });
        expect(statuses).toContain('connected');

        disconnect();
        expect(statuses[statuses.length - 1]).toBe('disconnected');
    });

    it('suspends stream when tab remains hidden and resumes automatically when visible again', async () => {
        const originalHidden = Object.getOwnPropertyDescriptor(document, 'hidden');
        let isHidden = false;
        Object.defineProperty(document, 'hidden', {
            configurable: true,
            get: () => isHidden,
        });

        let calls = 0;
        const abortedCalls: boolean[] = [];
        const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            const index = calls;
            calls += 1;
            abortedCalls[index] = false;
            init?.signal?.addEventListener('abort', () => {
                abortedCalls[index] = true;
            });
            return new Response(controlledStream(init?.signal).stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const statuses: SSEConnectionStatus[] = [];
        let disconnect = () => {};
        try {
            disconnect = connectCounselorEvents(
                'counselor-token',
                () => {},
                (status) => statuses.push(status),
                {
                    fetch: fetchMock,
                    baseDelayMs: 5,
                    maxDelayMs: 10,
                    jitterRatio: 0,
                    hiddenSuspendDelayMs: 25,
                },
            );

            await waitForFast(() => {
                expect(calls).toBe(1);
                expect(statuses[statuses.length - 1]).toBe('connected');
            });

            isHidden = true;
            document.dispatchEvent(new Event('visibilitychange'));

            await waitForFast(() => {
                expect(abortedCalls[0]).toBe(true);
            });
            await new Promise((resolve) => setTimeout(resolve, 40));
            expect(calls).toBe(1);

            isHidden = false;
            document.dispatchEvent(new Event('visibilitychange'));

            await waitForFast(() => {
                expect(calls).toBe(2);
                expect(statuses[statuses.length - 1]).toBe('connected');
            });
            expect(statuses).toEqual(['connecting', 'connected', 'reconnecting', 'connected']);
        } finally {
            disconnect();
            if (originalHidden) {
                Object.defineProperty(document, 'hidden', originalHidden);
            } else {
                Reflect.deleteProperty(document, 'hidden');
            }
        }
    });

    it('aborts and reconnects stalled streams when inactivity watchdog expires', async () => {
        let calls = 0;
        const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            calls += 1;
            return new Response(controlledStream(init?.signal).stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const statuses: SSEConnectionStatus[] = [];
        const disconnect = connectFriendEvents(
            'friend-token',
            () => {},
            (status) => statuses.push(status),
            {
                fetch: fetchMock,
                baseDelayMs: 5,
                maxDelayMs: 10,
                jitterRatio: 0,
                inactivityTimeoutMs: 30,
            },
        );

        try {
            await waitForFast(() => {
                expect(calls).toBeGreaterThanOrEqual(2);
                expect(statuses).toContain('reconnecting');
            });
        } finally {
            disconnect();
        }
    });

    it('preserves connected status on spurious online, validates Content-Type, discards unterminated EOF frames, stops on disconnect inside onEvent, and handles 403 reasons', async () => {
        const encoder = new TextEncoder();
        let calls = 0;
        const liveStream = controlledStream();
        const fetchMock = vi.fn<typeof fetch>(async () => {
            calls += 1;
            if (calls === 1) {
                return new Response('<html>proxy error</html>', {
                    status: 200,
                    headers: { 'Content-Type': 'text/html' },
                });
            }
            if (calls === 2) {
                return new Response(
                    JSON.stringify({ error: 'counselor school assignments changed' }),
                    {
                        status: 403,
                        headers: { 'Content-Type': 'application/json' },
                    },
                );
            }
            if (calls === 3) {
                return new Response(
                    streamFromChunks([
                        encoder.encode(
                            'event: case_updated\ndata: {"type":"case_updated","case_id":"cas_partial","lane":"orange"}',
                        ),
                    ]),
                    {
                        status: 200,
                        headers: { 'Content-Type': 'text/event-stream; charset=utf-8' },
                    },
                );
            }
            return new Response(liveStream.stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const events: CaseSSEEvent[] = [];
        const statuses: SSEConnectionStatus[] = [];
        let disconnect = () => {};
        disconnect = connectCounselorEvents(
            'counselor-token',
            (event) => {
                events.push(event);
                if (event.case_id === 'cas_stop') {
                    disconnect();
                }
            },
            (status) => statuses.push(status),
            { fetch: fetchMock, baseDelayMs: 5, maxDelayMs: 10, jitterRatio: 0 },
        );

        await waitForFast(() => {
            expect(calls).toBe(4);
            expect(statuses[statuses.length - 1]).toBe('connected');
        });

        expect(events).toHaveLength(0);

        const statusCountBeforeOnline = statuses.length;
        window.dispatchEvent(new Event('online'));
        expect(statuses).toHaveLength(statusCountBeforeOnline);
        expect(statuses[statuses.length - 1]).toBe('connected');

        liveStream.pushText(
            'event: case_updated\ndata: {"type":"case_updated","case_id":"cas_stop","lane":"red"}\n\n' +
                'event: case_updated\ndata: {"type":"case_updated","case_id":"cas_after_stop","lane":"orange"}\n\n',
        );
        await waitForFast(() => {
            expect(events).toHaveLength(1);
        });
        expect(events[0].case_id).toBe('cas_stop');
        expect(statuses[statuses.length - 1]).toBe('disconnected');

        const disabledReasons: Array<string | undefined> = [];
        const disabledFetch = vi.fn<typeof fetch>(async () => {
            return new Response(JSON.stringify({ error: 'account disabled' }), {
                status: 403,
                headers: { 'Content-Type': 'application/json' },
            });
        });
        const disconnectDisabled = connectCounselorEvents(
            'disabled-tok',
            () => {},
            (_status, reason) => disabledReasons.push(reason),
            { fetch: disabledFetch, baseDelayMs: 5, jitterRatio: 0 },
        );
        await waitForFast(() => {
            expect(disabledReasons).toContain('account_disabled');
        });
        disconnectDisabled();
    });

    it('recovers without deadlocking when offline and hidden-suspend overlap before returning online and visible', async () => {
        const originalOnLine = Object.getOwnPropertyDescriptor(Navigator.prototype, 'onLine');
        const originalHidden = Object.getOwnPropertyDescriptor(document, 'hidden');
        let onlineValue = false;
        let isHidden = false;
        Object.defineProperty(navigator, 'onLine', {
            configurable: true,
            get: () => onlineValue,
        });
        Object.defineProperty(document, 'hidden', {
            configurable: true,
            get: () => isHidden,
        });

        let calls = 0;
        const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            calls += 1;
            return new Response(controlledStream(init?.signal).stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const statuses: SSEConnectionStatus[] = [];
        let disconnect = () => {};
        try {
            disconnect = connectCounselorEvents(
                'counselor-token',
                () => {},
                (status) => statuses.push(status),
                {
                    fetch: fetchMock,
                    baseDelayMs: 5,
                    maxDelayMs: 10,
                    jitterRatio: 0,
                    hiddenSuspendDelayMs: 15,
                },
            );

            await waitForFast(() => {
                expect(statuses).toEqual(['disconnected']);
            });

            isHidden = true;
            document.dispatchEvent(new Event('visibilitychange'));
            await new Promise((resolve) => setTimeout(resolve, 35));

            onlineValue = true;
            window.dispatchEvent(new Event('online'));
            await new Promise((resolve) => setTimeout(resolve, 20));
            expect(calls).toBe(0);

            isHidden = false;
            document.dispatchEvent(new Event('visibilitychange'));

            await waitForFast(() => {
                expect(calls).toBe(1);
                expect(statuses[statuses.length - 1]).toBe('connected');
            });
        } finally {
            disconnect();
            if (originalOnLine) {
                Object.defineProperty(navigator, 'onLine', originalOnLine);
            } else {
                Reflect.deleteProperty(navigator, 'onLine');
            }
            if (originalHidden) {
                Object.defineProperty(document, 'hidden', originalHidden);
            } else {
                Reflect.deleteProperty(document, 'hidden');
            }
        }
    });

    it('does not emit forbidden when a 403 body read is aborted by disconnect or offline', async () => {
        const originalOnLine = Object.getOwnPropertyDescriptor(Navigator.prototype, 'onLine');
        let onlineValue = true;
        Object.defineProperty(navigator, 'onLine', {
            configurable: true,
            get: () => onlineValue,
        });

        const createPending403 = (signal?: AbortSignal | null) =>
            ({
                status: 403,
                ok: false,
                headers: new Headers({ 'Content-Type': 'application/json' }),
                body: { cancel: vi.fn().mockResolvedValue(undefined) },
                json: () =>
                    new Promise((_resolve, reject) => {
                        signal?.addEventListener(
                            'abort',
                            () => reject(new DOMException('Aborted', 'AbortError')),
                            { once: true },
                        );
                    }),
            }) as unknown as Response;

        let disconnectA = () => {};
        let disconnectB = () => {};
        try {
            const statusesA: SSEConnectionStatus[] = [];
            let callsA = 0;
            const fetchA = vi.fn<typeof fetch>(async (_input, init) => {
                callsA += 1;
                return createPending403(init?.signal);
            });
            disconnectA = connectCounselorEvents(
                'tok-a',
                () => {},
                (status) => statusesA.push(status),
                { fetch: fetchA, baseDelayMs: 5, jitterRatio: 0 },
            );
            await waitForFast(() => {
                expect(callsA).toBe(1);
            });
            disconnectA();
            await new Promise((resolve) => setTimeout(resolve, 20));
            expect(statusesA).not.toContain('forbidden');

            const statusesB: SSEConnectionStatus[] = [];
            let callsB = 0;
            const fetchB = vi.fn<typeof fetch>(async (_input, init) => {
                callsB += 1;
                if (callsB === 1) {
                    return createPending403(init?.signal);
                }
                return new Response(controlledStream(init?.signal).stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            });
            disconnectB = connectCounselorEvents(
                'tok-b',
                () => {},
                (status) => statusesB.push(status),
                { fetch: fetchB, baseDelayMs: 5, jitterRatio: 0 },
            );
            await waitForFast(() => {
                expect(callsB).toBe(1);
            });

            onlineValue = false;
            window.dispatchEvent(new Event('offline'));
            await new Promise((resolve) => setTimeout(resolve, 20));
            expect(statusesB).not.toContain('forbidden');

            onlineValue = true;
            window.dispatchEvent(new Event('online'));
            await waitForFast(() => {
                expect(callsB).toBe(2);
                expect(statusesB[statusesB.length - 1]).toBe('connected');
            });
            expect(statusesB).not.toContain('forbidden');
        } finally {
            disconnectA();
            disconnectB();
            if (originalOnLine) {
                Object.defineProperty(navigator, 'onLine', originalOnLine);
            } else {
                Reflect.deleteProperty(navigator, 'onLine');
            }
        }
    });

    it('aborts stalled connect handshakes, reconnects on parser buffer breach, and jitters visibility resume', async () => {
        let connectCalls = 0;
        const connectFetch = vi.fn<typeof fetch>(async (_input, init) => {
            connectCalls += 1;
            if (connectCalls === 1) {
                return new Promise<Response>((_resolve, reject) => {
                    init?.signal?.addEventListener(
                        'abort',
                        () => reject(new DOMException('Aborted', 'AbortError')),
                        { once: true },
                    );
                });
            }
            if (connectCalls === 2) {
                const oversized = new TextEncoder().encode('data: ' + 'z'.repeat(256));
                return new Response(streamFromChunks([oversized]), {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            return new Response(controlledStream(init?.signal).stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const statuses: SSEConnectionStatus[] = [];
        const disconnect = connectFriendEvents(
            'friend-token',
            () => {},
            (status) => statuses.push(status),
            {
                fetch: connectFetch,
                baseDelayMs: 5,
                maxDelayMs: 10,
                jitterRatio: 0,
                connectTimeoutMs: 25,
                maxFrameBufferLength: 64,
            },
        );
        try {
            await waitForFast(() => {
                expect(connectCalls).toBe(3);
                expect(statuses[statuses.length - 1]).toBe('connected');
            });
            expect(statuses).toContain('reconnecting');
        } finally {
            disconnect();
        }

        const originalHidden = Object.getOwnPropertyDescriptor(document, 'hidden');
        let isHidden = false;
        Object.defineProperty(document, 'hidden', {
            configurable: true,
            get: () => isHidden,
        });

        let jitterCalls = 0;
        const jitterFetch = vi.fn<typeof fetch>(async (_input, init) => {
            jitterCalls += 1;
            return new Response(controlledStream(init?.signal).stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        let disconnectJitter = () => {};
        try {
            disconnectJitter = connectCounselorEvents(
                'counselor-token',
                () => {},
                () => {},
                {
                    fetch: jitterFetch,
                    baseDelayMs: 5,
                    maxDelayMs: 10,
                    jitterRatio: 0.2,
                    hiddenSuspendDelayMs: 15,
                    visibilityJitterMinMs: 45,
                    visibilityJitterMaxMs: 45,
                },
            );
            await waitForFast(() => {
                expect(jitterCalls).toBe(1);
            });

            isHidden = true;
            document.dispatchEvent(new Event('visibilitychange'));
            await new Promise((resolve) => setTimeout(resolve, 35));

            isHidden = false;
            document.dispatchEvent(new Event('visibilitychange'));
            await new Promise((resolve) => setTimeout(resolve, 15));
            expect(jitterCalls).toBe(1);

            await waitForFast(() => {
                expect(jitterCalls).toBe(2);
            });
        } finally {
            disconnectJitter();
            if (originalHidden) {
                Object.defineProperty(document, 'hidden', originalHidden);
            } else {
                Reflect.deleteProperty(document, 'hidden');
            }
        }
    });

    it('clamps computeReconnectDelayMs exponents so large attempts never overflow or produce NaN', () => {
        expect(computeReconnectDelayMs(2000, 0, 30_000, 0)).toBe(0);
        expect(computeReconnectDelayMs(2000, 1000, 30_000, 0)).toBe(30_000);
        expect(computeReconnectDelayMs(-5, 1000, 30_000, 0)).toBe(1000);
    });

    it('backs off exponentially and transitions to disconnected on repeated empty EOF streams', async () => {
        vi.useFakeTimers();
        let calls = 0;
        const fetchMock = vi.fn<typeof fetch>(async () => {
            calls += 1;
            return new Response(streamFromChunks([]), {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const statuses: SSEConnectionStatus[] = [];
        const disconnect = connectCounselorEvents(
            'counselor-token',
            () => {},
            (status) => statuses.push(status),
            {
                fetch: fetchMock,
                baseDelayMs: 100,
                maxDelayMs: 1000,
                jitterRatio: 0,
                offlineAfterAttempts: 3,
            },
        );

        try {
            await vi.advanceTimersByTimeAsync(0);
            expect(calls).toBe(1);
            expect(statuses[statuses.length - 1]).toBe('reconnecting');

            await vi.advanceTimersByTimeAsync(99);
            expect(calls).toBe(1);
            await vi.advanceTimersByTimeAsync(1);
            expect(calls).toBe(2);
            expect(statuses[statuses.length - 1]).toBe('reconnecting');

            await vi.advanceTimersByTimeAsync(199);
            expect(calls).toBe(2);
            await vi.advanceTimersByTimeAsync(1);
            expect(calls).toBe(3);
            expect(statuses[statuses.length - 1]).toBe('disconnected');

            await vi.advanceTimersByTimeAsync(399);
            expect(calls).toBe(3);
            await vi.advanceTimersByTimeAsync(1);
            expect(calls).toBe(4);
        } finally {
            disconnect();
            vi.useRealTimers();
        }
    });

    it('backs off on oversized-frame breaches and inactivity blackholes, and resets after a healthy stream', async () => {
        vi.useFakeTimers();
        const encoder = new TextEncoder();
        let calls = 0;
        let healthyStream: ReturnType<typeof controlledStream> | null = null;

        const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
            calls += 1;
            if (calls === 1) {
                return new Response(
                    streamFromChunks([encoder.encode('data: ' + 'z'.repeat(80))]),
                    {
                        status: 200,
                        headers: { 'Content-Type': 'text/event-stream' },
                    },
                );
            }
            if (calls === 2 || calls === 3) {
                return new Response(controlledStream(init?.signal).stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            if (calls === 4) {
                healthyStream = controlledStream(init?.signal);
                return new Response(healthyStream.stream, {
                    status: 200,
                    headers: { 'Content-Type': 'text/event-stream' },
                });
            }
            return new Response(controlledStream(init?.signal).stream, {
                status: 200,
                headers: { 'Content-Type': 'text/event-stream' },
            });
        });

        const statuses: SSEConnectionStatus[] = [];
        const disconnect = connectFriendEvents(
            'friend-token',
            () => {},
            (status) => statuses.push(status),
            {
                fetch: fetchMock,
                baseDelayMs: 100,
                maxDelayMs: 1000,
                jitterRatio: 0,
                offlineAfterAttempts: 3,
                maxFrameBufferLength: 32,
                inactivityTimeoutMs: 500,
                healthyConnectionMs: 1000,
            },
        );

        try {
            await vi.advanceTimersByTimeAsync(0);
            expect(calls).toBe(1);
            expect(statuses[statuses.length - 1]).toBe('reconnecting');

            await vi.advanceTimersByTimeAsync(99);
            expect(calls).toBe(1);
            await vi.advanceTimersByTimeAsync(1);
            expect(calls).toBe(2);

            await vi.advanceTimersByTimeAsync(500);
            expect(statuses[statuses.length - 1]).toBe('reconnecting');
            await vi.advanceTimersByTimeAsync(199);
            expect(calls).toBe(2);
            await vi.advanceTimersByTimeAsync(1);
            expect(calls).toBe(3);

            await vi.advanceTimersByTimeAsync(500);
            expect(statuses[statuses.length - 1]).toBe('disconnected');
            await vi.advanceTimersByTimeAsync(399);
            expect(calls).toBe(3);
            await vi.advanceTimersByTimeAsync(1);
            expect(calls).toBe(4);
            expect(statuses[statuses.length - 1]).toBe('connected');

            await vi.advanceTimersByTimeAsync(400);
            healthyStream!.pushText(': ping\n\n');
            await vi.advanceTimersByTimeAsync(400);
            healthyStream!.pushText(': ping\n\n');
            await vi.advanceTimersByTimeAsync(300);
            healthyStream!.pushText(': ping\n\n');
            await vi.advanceTimersByTimeAsync(0);
            healthyStream!.close();
            await vi.advanceTimersByTimeAsync(0);
            expect(statuses[statuses.length - 1]).toBe('reconnecting');

            await vi.advanceTimersByTimeAsync(99);
            expect(calls).toBe(4);
            await vi.advanceTimersByTimeAsync(1);
            expect(calls).toBe(5);
        } finally {
            disconnect();
            vi.useRealTimers();
        }
    });
});
