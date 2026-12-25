import { readdirSync, readFileSync, statSync } from 'node:fs';
import type { IncomingMessage, OutgoingHttpHeaders, ServerResponse } from 'node:http';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it, vi } from 'vitest';
import {
    buildLandingJsonLd,
    COMMON_SECURITY_HEADERS,
    compactGlslTemplates,
    createLandingHtmlPlugin,
    createPreviewCacheHeadersPlugin,
    DEFAULT_LANDING_ORIGIN,
    PREVIEW_CONTENT_SECURITY_POLICY,
    resolveCacheControlHeader,
    resolveCrossOriginResourcePolicyHeader,
    resolveLandingOrigin,
    validateLandingHost,
} from '../vite.config';
import { SECTION_MESSAGES_VI } from './i18n/sections.vi';

const landingRootDir = fileURLToPath(new URL('../', import.meta.url));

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

describe('Landing Vite HTML Plugin & Security Headers', () => {
    it('validates KEBEN_LANDING_HOST strictly against RFC-1123 boundaries and falls back to default origin', () => {
        expect(resolveLandingOrigin(undefined)).toBe(DEFAULT_LANDING_ORIGIN);
        expect(resolveLandingOrigin('')).toBe(DEFAULT_LANDING_ORIGIN);
        expect(resolveLandingOrigin('   ')).toBe(DEFAULT_LANDING_ORIGIN);
        expect(resolveLandingOrigin('Landing.Example.COM')).toBe('https://landing.example.com');

        const maxLabel = 'a'.repeat(63);
        const tooLongLabel = 'a'.repeat(64);
        const valid253 = `${maxLabel}.${maxLabel}.${maxLabel}.${'a'.repeat(61)}`;
        const invalid254 = `${maxLabel}.${maxLabel}.${maxLabel}.${'a'.repeat(62)}`;
        expect(valid253.length).toBe(253);
        expect(invalid254.length).toBe(254);

        const validHosts = [
            'a.b',
            `${maxLabel}.example.com`,
            valid253,
            'xn--k-bn-1qa.vn',
            '127.0.0.1',
            'a-1.b-2.example.org',
        ];
        for (const host of validHosts) {
            expect(validateLandingHost(host)).toBe(host.toLowerCase());
        }

        const invalidHosts = [
            tooLongLabel + '.com',
            invalid254,
            '-leading.com',
            'trailing-.com',
            'a.-bad.com',
            'keben.vn.',
            'localhost',
            'evil.com"><script>',
            'evil.com/path',
            'bad host.com',
            'https://evil.com',
            'keben.vn:443',
            '.example.com',
            'keben.vn\r\n',
            'keben.vn\r\nX-Injected: 1',
            'keben.vn\0.com',
            'keben\tvn.com',
        ];
        for (const host of invalidHosts) {
            expect(() => validateLandingHost(host)).toThrow();
        }
    });

    it('enforces strict CSP, per-route CORP, path-normalized cache headers, and zero inline style attributes', () => {
        expect(COMMON_SECURITY_HEADERS['X-Frame-Options']).toBe('DENY');
        expect(COMMON_SECURITY_HEADERS['X-Content-Type-Options']).toBe('nosniff');
        expect(COMMON_SECURITY_HEADERS['Referrer-Policy']).toBe('no-referrer');
        expect(COMMON_SECURITY_HEADERS['Cross-Origin-Opener-Policy']).toBe('same-origin');
        expect(COMMON_SECURITY_HEADERS['Cross-Origin-Resource-Policy']).toBeUndefined();

        expect(resolveCrossOriginResourcePolicyHeader('/og-image.png')).toBe('cross-origin');
        expect(resolveCrossOriginResourcePolicyHeader('/og-image.png?v=2')).toBe('cross-origin');
        expect(resolveCrossOriginResourcePolicyHeader('/apple-touch-icon.png')).toBe('cross-origin');
        expect(resolveCrossOriginResourcePolicyHeader('/favicon.svg')).toBe('cross-origin');
        expect(resolveCrossOriginResourcePolicyHeader('/favicon-32x32.png')).toBe('cross-origin');
        expect(resolveCrossOriginResourcePolicyHeader('/favicon-tinted.ico')).toBe('cross-origin');
        expect(resolveCrossOriginResourcePolicyHeader('/')).toBe('same-origin');
        expect(resolveCrossOriginResourcePolicyHeader('/index.html')).toBe('same-origin');
        expect(resolveCrossOriginResourcePolicyHeader('/assets/index-abc.js')).toBe('same-origin');
        expect(resolveCrossOriginResourcePolicyHeader('/media/ios-intro.mp4')).toBe('same-origin');
        expect(resolveCrossOriginResourcePolicyHeader('/favicon/../assets/index.js')).toBe('same-origin');
        expect(resolveCrossOriginResourcePolicyHeader('//evil.com/og-image.png')).toBe('same-origin');

        expect(PREVIEW_CONTENT_SECURITY_POLICY).toContain("script-src 'self'");
        expect(PREVIEW_CONTENT_SECURITY_POLICY).toContain("style-src 'self'");
        expect(PREVIEW_CONTENT_SECURITY_POLICY).toContain("style-src-attr 'none'");
        expect(PREVIEW_CONTENT_SECURITY_POLICY).toContain("frame-ancestors 'none'");
        expect(PREVIEW_CONTENT_SECURITY_POLICY).not.toContain('unsafe-inline');

        const cacheCases: Array<[string | undefined, string | null]> = [
            ['/assets/index-abc.js', 'public, max-age=31536000, immutable'],
            ['/assets/index-abc.js?v=1', 'public, max-age=31536000, immutable'],
            ['/media/ios-intro.mp4', 'public, max-age=604800, stale-while-revalidate=86400'],
            ['/media/foo.mp4?x=1', 'public, max-age=604800, stale-while-revalidate=86400'],
            ['/og-image.png?v=1', 'public, max-age=3600, stale-while-revalidate=86400'],
            ['/robots.txt', 'public, max-age=3600, stale-while-revalidate=86400'],
            ['/sitemap.xml', 'public, max-age=3600, stale-while-revalidate=86400'],
            ['/', 'no-cache'],
            ['/index.html', 'no-cache'],
            ['/assets/../index.html', 'no-cache'],
            ['/assets/%2e%2e/index.html', 'no-cache'],
            ['/assets/%252e%252e/index.html', 'no-cache'],
            ['/assets/nested/../index.js', 'no-cache'],
            ['//evil.com/assets/x.js', null],
            ['/assets\\..\\index.html', null],
            ['/assets/%E0%A4%A/index.js', null],
            [undefined, null],
        ];
        for (const [url, expected] of cacheCases) {
            expect(resolveCacheControlHeader(url)).toBe(expected);
        }

        const inspectedFiles = [join(landingRootDir, 'index.html'), ...collectSourceFiles(join(landingRootDir, 'src'))];
        for (const filePath of inspectedFiles) {
            const content = readFileSync(filePath, 'utf8');
            expect(content).not.toMatch(/\bstyle\s*=\s*["'{]/);
            expect(content).not.toMatch(/setAttribute\(\s*['"]style['"]/);
            expect(content).not.toMatch(/\.cssText\b/);
        }
    });

    it('compacts GLSL templates safely with defines, comments, and interpolations and watches theme-init.js', () => {
        const shaderModuleSource = [
            'const RATE = 2.0;',
            'const SHADER = `#version 300 es',
            '    #define MAX_STEPS 8',
            '',
            '    // comment line',
            '    precision mediump float;',
            '    float scale = ${RATE.toFixed(1)};',
            '    void main() {',
            '        gl_Position = vec4(scale);',
            '    }',
            '`;',
        ].join('\n');

        const compacted = compactGlslTemplates(shaderModuleSource);
        expect(compacted).toContain('`#version 300 es\n#define MAX_STEPS 8\n// comment line\nprecision mediump float;\nfloat scale = ${RATE.toFixed(1)};\nvoid main() {\ngl_Position = vec4(scale);\n}`');

        const plugin = createLandingHtmlPlugin('keben.example.org');
        const addWatchFileSpy = vi.fn();
        const buildStart = plugin.buildStart as unknown as (this: { addWatchFile: (id: string) => void }) => void;
        buildStart.call({ addWatchFile: addWatchFileSpy });
        expect(addWatchFileSpy).toHaveBeenCalledWith(expect.stringMatching(/src[/\\]theme-init\.js$/));

        const transform = plugin.transform as unknown as (
            code: string,
            id: string,
        ) => { code: string; map: null } | null;
        const transformed = transform(shaderModuleSource, '/repo/src/components/asciiBackdrop/shaders.ts');
        expect(transformed).not.toBeNull();
        expect(transformed!.code).toBe(compacted);
        expect(transform(shaderModuleSource, '/repo/src/App.tsx')).toBeNull();
    });

    it('transforms HTML with absolute URLs, synchronized FAQPage JSON-LD, SoftwareApplication offers, and emits sitemap/robots', () => {
        const plugin = createLandingHtmlPlugin('keben.example.org', '(() => { window.__k = "$$&$&"; })();');
        const hook = plugin.transformIndexHtml;
        expect(hook && typeof hook === 'object' && 'handler' in hook).toBe(true);
        const handler = (
            hook as unknown as {
                handler: (
                    html: string,
                    ctx: { path: string; filename: string; bundle: Record<string, unknown> },
                ) => { html: string; tags: Array<{ tag: string; attrs?: Record<string, string> }> };
            }
        ).handler;

        const actualIndexHtml = readFileSync(join(landingRootDir, 'index.html'), 'utf8');
        const rawJsonLdMatch = actualIndexHtml.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/);
        expect(rawJsonLdMatch).not.toBeNull();
        const sourceGraph = JSON.parse(rawJsonLdMatch![1])['@graph'] as Array<Record<string, unknown>>;
        const sourceAppNode = sourceGraph.find((entry) => entry['@type'] === 'SoftwareApplication')!;
        const sourceFaqNode = sourceGraph.find((entry) => entry['@type'] === 'FAQPage')!;
        expect(sourceAppNode.offers).toEqual({
            '@type': 'Offer',
            price: '0',
            priceCurrency: 'VND',
        });
        expect(sourceFaqNode.mainEntity).toEqual(
            SECTION_MESSAGES_VI.faq.items.map((item) => ({
                '@type': 'Question',
                name: item.question,
                acceptedAnswer: {
                    '@type': 'Answer',
                    text: item.answer,
                },
            })),
        );

        const result = handler(actualIndexHtml, {
            path: '/index.html',
            filename: 'index.html',
            bundle: {
                'assets/google-sans-latin-aaa.woff2': {},
                'assets/google-sans-vietnamese-bbb.woff2': {},
            },
        });

        expect(result.html).toContain('<link rel="canonical" href="https://keben.example.org/" />');
        expect(result.html).toContain('<link rel="alternate" hreflang="en" href="https://keben.example.org/?lang=en" />');
        expect(result.html).toContain('<meta property="og:url" content="https://keben.example.org/" />');
        expect(result.html).toContain('<meta property="og:image" content="https://keben.example.org/og-image.png" />');
        expect(result.html).toContain('<meta name="twitter:image" content="https://keben.example.org/og-image.png" />');
        expect(result.html).toContain(buildLandingJsonLd('https://keben.example.org'));
        expect(result.html).toMatch(/<script src="\/assets\/theme-init-[0-9a-f]{8}\.js"><\/script>/);
        expect(result.html).not.toContain('window.__k');
        expect(result.tags.map((tag) => tag.attrs?.href)).toEqual([
            '/assets/google-sans-vietnamese-bbb.woff2',
            '/assets/google-sans-latin-aaa.woff2',
        ]);

        const emitted: Array<{ fileName: string; source: string }> = [];
        const generateBundle = plugin.generateBundle as unknown as (
            this: { emitFile: (file: { type: string; fileName: string; source: string }) => void },
        ) => void;
        generateBundle.call({
            emitFile: (file) => emitted.push({ fileName: file.fileName, source: file.source }),
        });

        const emittedTheme = emitted.find((file) => file.fileName.startsWith('assets/theme-init-'));
        expect(emittedTheme).toBeDefined();
        expect(emittedTheme!.source).toContain('$$&$&');
        const robots = emitted.find((file) => file.fileName === 'robots.txt');
        expect(robots?.source).toContain('Sitemap: https://keben.example.org/sitemap.xml');
        const sitemap = emitted.find((file) => file.fileName === 'sitemap.xml');
        expect(sitemap?.source).toContain('<loc>https://keben.example.org/</loc>');
        expect(sitemap?.source).toContain('<loc>https://keben.example.org/?lang=en</loc>');
    });

    it('removes the parabolic CSS fallback gradient and ships high-resolution seamless grain tiles', () => {
        const tokensCss = readFileSync(join(landingRootDir, 'src/styles/tokens.css'), 'utf8');
        const heroCss = readFileSync(join(landingRootDir, 'src/components/HeroSection.css'), 'utf8');

        expect(tokensCss).not.toContain('--hero-fallback-base');
        expect(tokensCss).not.toContain('--hero-fallback-glow');
        expect(heroCss).not.toContain('.hero-backdrop::before');
        expect(heroCss).not.toContain('--hero-fallback-');

        for (const grainAsset of [
            'src/styles/grain-light.png',
            'src/styles/grain-dark.png',
            'src/styles/grain-wordmark.png',
        ]) {
            const bytes = readFileSync(join(landingRootDir, grainAsset));
            expect(bytes.subarray(0, 8).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]))).toBe(true);
            const width = bytes.readUInt32BE(16);
            const height = bytes.readUInt32BE(20);
            expect(width).toBeGreaterThanOrEqual(256);
            expect(height).toBeGreaterThanOrEqual(256);
        }
    });

    it('emits no-cache for HTML SPA fallbacks under /assets/ and no-store with full security headers on 404 responses', () => {
        expect(resolveCacheControlHeader('/assets/missing', 200, 'text/html; charset=utf-8')).toBe(
            'no-cache',
        );
        expect(resolveCacheControlHeader('/assets/missing.js', 404, 'text/plain')).toBe('no-store');

        type MiddlewareFn = (
            request: IncomingMessage,
            response: ServerResponse,
            next: () => void,
        ) => void;
        const plugin = createPreviewCacheHeadersPlugin();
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
        const middleware = middlewares[0];

        const runRequest = (url: string, respond: (response: ServerResponse) => void) => {
            const headers = new Map<string, string>();
            const mockResponse = {
                statusCode: 200,
                headersSent: false,
                setHeader(name: string, value: number | string | readonly string[]) {
                    headers.set(
                        name.toLowerCase(),
                        Array.isArray(value) ? value.join(', ') : String(value),
                    );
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
                    const passed =
                        typeof reasonOrHeaders === 'string' ? maybeHeaders : reasonOrHeaders;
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
            return headers;
        };

        const assetHeaders = runRequest('/assets/index-abc.js', (res) => {
            res.writeHead(200, { 'Content-Type': 'application/javascript; charset=utf-8' });
            res.end();
        });
        expect(assetHeaders.get('cache-control')).toBe('public, max-age=31536000, immutable');

        const htmlFallbackHeaders = runRequest('/assets/missing', (res) => {
            res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
            res.end();
        });
        expect(htmlFallbackHeaders.get('cache-control')).toBe('no-cache');

        const traversalHeaders = runRequest('/assets/%2e%2e/index.html', (res) => {
            res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
            res.end();
        });
        expect(traversalHeaders.get('cache-control')).toBe('no-cache');

        const notFoundHeaders = runRequest('/assets/missing.js', (res) => {
            res.statusCode = 404;
            res.setHeader('Content-Type', 'text/plain; charset=utf-8');
            res.end('Not Found');
        });
        expect(notFoundHeaders.get('cache-control')).toBe('no-store');
        expect(notFoundHeaders.get('content-security-policy')).toBe(
            PREVIEW_CONTENT_SECURITY_POLICY,
        );
        expect(notFoundHeaders.get('x-frame-options')).toBe('DENY');
        expect(notFoundHeaders.get('x-content-type-options')).toBe('nosniff');
        expect(notFoundHeaders.get('referrer-policy')).toBe('no-referrer');
        expect(notFoundHeaders.get('cross-origin-opener-policy')).toBe('same-origin');
        expect(notFoundHeaders.get('cross-origin-resource-policy')).toBe('same-origin');
    });
});
