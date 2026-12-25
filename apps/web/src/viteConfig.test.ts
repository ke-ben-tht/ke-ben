import { readdirSync, readFileSync, statSync } from 'node:fs';
import type { IncomingMessage, OutgoingHttpHeaders, ServerResponse } from 'node:http';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it, vi } from 'vitest';
import {
    COMMON_SECURITY_HEADERS,
    PREVIEW_CONTENT_SECURITY_POLICY,
    previewCacheHeadersPlugin,
    resolveCacheControlHeader,
    themeInitPlugin,
    validateHostname,
} from '../vite.config';

const webRootDir = fileURLToPath(new URL('../', import.meta.url));

function collectSourceFiles(directory: string): string[] {
    const collected: string[] = [];
    for (const entry of readdirSync(directory)) {
        const fullPath = join(directory, entry);
        const stats = statSync(fullPath);
        if (stats.isDirectory()) {
            collected.push(...collectSourceFiles(fullPath));
        } else if (/\.(tsx?|jsx?|html)$/.test(entry) && !entry.includes('.test.')) {
            collected.push(fullPath);
        }
    }
    return collected;
}

type MiddlewareFn = (request: IncomingMessage, response: ServerResponse, next: () => void) => void;

function createPreviewMiddleware(): MiddlewareFn {
    const plugin = previewCacheHeadersPlugin();
    const middlewares: MiddlewareFn[] = [];
    const configurePreviewServer = plugin.configurePreviewServer as (server: {
        middlewares: { use: (handler: MiddlewareFn) => void };
    }) => void;
    configurePreviewServer({
        middlewares: {
            use: (handler) => {
                middlewares.push(handler);
            },
        },
    });
    expect(middlewares).toHaveLength(1);
    return middlewares[0];
}

function invokePreviewMiddleware(
    middleware: MiddlewareFn,
    url: string,
    respond: (response: ServerResponse) => void,
): { statusCode: number; headers: Map<string, string> } {
    const headers = new Map<string, string>();
    const mockResponse = {
        statusCode: 200,
        headersSent: false,
        setHeader(name: string, value: number | string | readonly string[]) {
            headers.set(name.toLowerCase(), Array.isArray(value) ? value.join(', ') : String(value));
            return mockResponse;
        },
        getHeader(name: string) {
            return headers.get(name.toLowerCase());
        },
        writeHead(
            statusCode: number,
            reasonOrHeaders?: string | OutgoingHttpHeaders | readonly string[],
            maybeHeaders?: OutgoingHttpHeaders | readonly string[],
        ) {
            mockResponse.statusCode = statusCode;
            const passed = typeof reasonOrHeaders === 'string' ? maybeHeaders : reasonOrHeaders;
            if (passed && !Array.isArray(passed)) {
                for (const [key, value] of Object.entries(passed)) {
                    if (value !== undefined) {
                        headers.set(
                            key.toLowerCase(),
                            Array.isArray(value) ? value.join(', ') : String(value),
                        );
                    }
                }
            }
            mockResponse.headersSent = true;
            return mockResponse;
        },
        end() {
            mockResponse.headersSent = true;
            return mockResponse;
        },
    };
    const response = mockResponse as unknown as ServerResponse;

    middleware({ url } as IncomingMessage, response, () => {
        respond(response);
    });

    return { statusCode: mockResponse.statusCode, headers };
}

describe('Web Vite Config Security Headers & Host Validation', () => {
    it('validates KEBEN_WEB_HOST strictly against RFC-1123 and rejects wildcards, ports, whitespace, and CRLF', () => {
        expect(validateHostname(undefined)).toBeNull();
        expect(validateHostname('')).toBeNull();
        expect(validateHostname('   ')).toBeNull();
        expect(validateHostname('App.KeBen.VN')).toBe('app.keben.vn');
        expect(validateHostname('sub-1.example.org')).toBe('sub-1.example.org');

        const invalidHosts = [
            '.example.com',
            'host:8080',
            'bad host.com',
            'app.keben.vn\r\n',
            'app.keben.vn\r\nX-Injected: 1',
            'app.keben.vn\0.com',
            'localhost',
            'https://app.keben.vn',
            'app.keben.vn/path',
            '-leading.com',
            'trailing-.com',
        ];
        for (const host of invalidHosts) {
            expect(() => validateHostname(host)).toThrow();
        }
    });

    it('tightens preview CSP style directives and keeps zero inline style elements in index.html and src', () => {
        expect(PREVIEW_CONTENT_SECURITY_POLICY).toContain("style-src 'self'");
        expect(PREVIEW_CONTENT_SECURITY_POLICY).toContain("style-src-elem 'self'");
        expect(PREVIEW_CONTENT_SECURITY_POLICY).toContain("style-src-attr 'unsafe-inline'");
        expect(PREVIEW_CONTENT_SECURITY_POLICY).not.toContain("style-src 'self' 'unsafe-inline'");

        const inspectedFiles = [
            join(webRootDir, 'index.html'),
            ...collectSourceFiles(join(webRootDir, 'src')),
        ];
        for (const filePath of inspectedFiles) {
            const content = readFileSync(filePath, 'utf8');
            expect(content).not.toMatch(/<style[\s>]/i);
        }
    });

    it('gates immutable caching on 200 non-HTML normalized /assets/ responses and applies security headers + no-store on 404s', () => {
        expect(resolveCacheControlHeader('/assets/../sw.js', 200, 'application/javascript')).toBe(
            'no-cache',
        );
        expect(resolveCacheControlHeader('/assets/%2e%2e/index.html', 200, 'text/html')).toBe(
            'no-cache',
        );
        expect(resolveCacheControlHeader('/assets/%E0%A4%A/index.js', 200, 'application/javascript')).toBeNull();

        const middleware = createPreviewMiddleware();

        const validAsset = invokePreviewMiddleware(middleware, '/assets/app-abc123.js', (res) => {
            res.writeHead(200, { 'Content-Type': 'application/javascript; charset=utf-8' });
            res.end();
        });
        expect(validAsset.headers.get('cache-control')).toBe('public, max-age=31536000, immutable');

        const traversalSw = invokePreviewMiddleware(middleware, '/assets/../sw.js', (res) => {
            res.writeHead(200, { 'Content-Type': 'application/javascript; charset=utf-8' });
            res.end();
        });
        expect(traversalSw.headers.get('cache-control')).toBe('no-cache');

        const encodedTraversal = invokePreviewMiddleware(
            middleware,
            '/assets/%2e%2e/index.html',
            (res) => {
                res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
                res.end();
            },
        );
        expect(encodedTraversal.headers.get('cache-control')).toBe('no-cache');

        const spaFallbackUnderAssets = invokePreviewMiddleware(
            middleware,
            '/assets/missing',
            (res) => {
                res.writeHead(200, {
                    'Content-Type': 'text/html; charset=utf-8',
                    'Cache-Control': 'public, max-age=31536000, immutable',
                });
                res.end();
            },
        );
        expect(spaFallbackUnderAssets.headers.get('cache-control')).toBe('no-cache');

        const notFoundResponse = invokePreviewMiddleware(
            middleware,
            '/assets/does-not-exist.js',
            (res) => {
                res.statusCode = 404;
                res.setHeader('Content-Type', 'text/plain; charset=utf-8');
                res.end('Not Found');
            },
        );
        expect(notFoundResponse.headers.get('cache-control')).toBe('no-store');
        expect(notFoundResponse.headers.get('content-security-policy')).toBe(
            PREVIEW_CONTENT_SECURITY_POLICY,
        );
        expect(notFoundResponse.headers.get('x-frame-options')).toBe(
            COMMON_SECURITY_HEADERS['X-Frame-Options'],
        );
        expect(notFoundResponse.headers.get('x-content-type-options')).toBe(
            COMMON_SECURITY_HEADERS['X-Content-Type-Options'],
        );
        expect(notFoundResponse.headers.get('referrer-policy')).toBe(
            COMMON_SECURITY_HEADERS['Referrer-Policy'],
        );
        expect(notFoundResponse.headers.get('permissions-policy')).toBe(
            COMMON_SECURITY_HEADERS['Permissions-Policy'],
        );
        expect(notFoundResponse.headers.get('cross-origin-opener-policy')).toBe(
            COMMON_SECURITY_HEADERS['Cross-Origin-Opener-Policy'],
        );
        expect(notFoundResponse.headers.get('cross-origin-resource-policy')).toBe(
            COMMON_SECURITY_HEADERS['Cross-Origin-Resource-Policy'],
        );
    });

    it('emits content-hashed immutable theme-init asset and rewrites index.html script tag on build', () => {
        const plugin = themeInitPlugin();
        const addWatchFile = vi.fn();
        const buildStart = plugin.buildStart as unknown as (this: { addWatchFile: typeof addWatchFile }) => void;
        buildStart.call({ addWatchFile });
        expect(addWatchFile).toHaveBeenCalledWith(expect.stringMatching(/src[/\\]theme-init\.js$/));

        const emitted: Array<{ type: string; fileName: string; source: string }> = [];
        const generateBundle = plugin.generateBundle as unknown as (this: {
            emitFile: (file: { type: string; fileName: string; source: string }) => void;
        }) => void;
        generateBundle.call({
            emitFile: (file) => emitted.push(file),
        });

        expect(emitted).toHaveLength(1);
        expect(emitted[0].fileName).toMatch(/^assets\/theme-init-[0-9a-f]{8}\.js$/);
        expect(emitted[0].source.length).toBeGreaterThan(0);

        const transform = plugin.transformIndexHtml as {
            handler: (html: string, ctx: { bundle?: Record<string, unknown> }) => string;
        };
        const rawHtml = readFileSync(join(webRootDir, 'index.html'), 'utf8');
        const builtHtml = transform.handler(rawHtml, { bundle: {} });
        expect(builtHtml).toContain(`<script src="/${emitted[0].fileName}"></script>`);
        expect(builtHtml).not.toContain('<script src="/theme-init.js"></script>');

        const devHtml = transform.handler(rawHtml, {});
        expect(devHtml).toContain('<script src="/theme-init.js"></script>');
    });
});
