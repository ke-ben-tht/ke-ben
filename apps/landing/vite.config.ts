import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import type { IncomingMessage, OutgoingHttpHeaders, ServerResponse } from 'node:http';
import { posix } from 'node:path';
import { fileURLToPath } from 'node:url';
import { transformSync } from 'esbuild';
import { loadEnv, type HtmlTagDescriptor, type Plugin } from 'vite';
import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';
import { HERO_MESSAGES } from './src/i18n/hero';
import { SECTION_MESSAGES_VI } from './src/i18n/sections.vi';

const repoRoot = fileURLToPath(new URL('../../', import.meta.url));
const themeInitScriptPath = fileURLToPath(new URL('./src/theme-init.js', import.meta.url));

export const DEFAULT_LANDING_ORIGIN = 'https://keben.vn';

const RFC1123_HOSTNAME_PATTERN =
    /^(?=.{1,253}$)[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$/i;

export const COMMON_SECURITY_HEADERS: Record<string, string> = {
    'X-Content-Type-Options': 'nosniff',
    'X-Frame-Options': 'DENY',
    'Referrer-Policy': 'no-referrer',
    'Permissions-Policy': 'camera=(), microphone=(), geolocation=()',
    'Cross-Origin-Opener-Policy': 'same-origin',
};

export const PREVIEW_CONTENT_SECURITY_POLICY = [
    "default-src 'self'",
    "script-src 'self'",
    "style-src 'self'",
    "style-src-attr 'none'",
    "font-src 'self'",
    "img-src 'self'",
    "media-src 'self'",
    "connect-src 'self'",
    "worker-src 'self'",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'none'",
    "frame-ancestors 'none'",
].join('; ');

export const DEV_CONTENT_SECURITY_POLICY = [
    "default-src 'self'",
    "script-src 'self' 'unsafe-inline'",
    "style-src 'self' 'unsafe-inline'",
    "font-src 'self'",
    "img-src 'self' data:",
    "media-src 'self'",
    "connect-src 'self' ws: wss:",
    "worker-src 'self'",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'none'",
    "frame-ancestors 'none'",
].join('; ');

type NormalizedRequestPathResult =
    | { kind: 'valid'; path: string }
    | { kind: 'traversal' }
    | { kind: 'invalid' };

function normalizeRequestPath(rawUrl: string | undefined): NormalizedRequestPathResult {
    if (!rawUrl) {
        return { kind: 'invalid' };
    }
    const pathOnly = rawUrl.split(/[?#]/, 1)[0] ?? '';
    if (!pathOnly.startsWith('/') || pathOnly.startsWith('//') || pathOnly.includes('\\') || pathOnly.includes('\0')) {
        return { kind: 'invalid' };
    }
    let decoded = pathOnly;
    for (let pass = 0; pass < 2; pass += 1) {
        let nextDecoded: string;
        try {
            nextDecoded = decodeURIComponent(decoded);
        } catch {
            return { kind: 'invalid' };
        }
        if (nextDecoded.includes('\\') || nextDecoded.includes('\0')) {
            return { kind: 'invalid' };
        }
        if (nextDecoded.startsWith('//')) {
            return { kind: 'invalid' };
        }
        if (nextDecoded.split('/').includes('..')) {
            return { kind: 'traversal' };
        }
        if (nextDecoded === decoded) {
            break;
        }
        decoded = nextDecoded;
    }
    const normalized = posix.normalize(decoded);
    if (!normalized.startsWith('/') || normalized.startsWith('//')) {
        return { kind: 'invalid' };
    }
    return { kind: 'valid', path: normalized };
}

export function validateLandingHost(rawHost: string | undefined): string | null {
    if (!rawHost) {
        return null;
    }
    if (/[\r\n\0]/.test(rawHost)) {
        throw new Error(`Invalid KEBEN_LANDING_HOST: ${JSON.stringify(rawHost)}`);
    }
    const trimmed = rawHost.trim();
    if (trimmed.length === 0) {
        return null;
    }
    if (!RFC1123_HOSTNAME_PATTERN.test(trimmed)) {
        throw new Error(`Invalid KEBEN_LANDING_HOST: ${JSON.stringify(rawHost)}`);
    }
    return trimmed.toLowerCase();
}

export function resolveLandingOrigin(rawHost: string | undefined): string {
    const validatedHost = validateLandingHost(rawHost);
    return validatedHost ? `https://${validatedHost}` : DEFAULT_LANDING_ORIGIN;
}

export function resolveCrossOriginResourcePolicyHeader(
    rawUrl: string | undefined,
): 'cross-origin' | 'same-origin' {
    const normalized = normalizeRequestPath(rawUrl);
    if (normalized.kind !== 'valid') {
        return 'same-origin';
    }
    const urlPath = normalized.path;
    if (
        urlPath === '/og-image.png' ||
        urlPath === '/apple-touch-icon.png' ||
        urlPath.startsWith('/favicon')
    ) {
        return 'cross-origin';
    }
    return 'same-origin';
}

type HeaderValue = number | string | readonly string[];

function isHtmlContentType(contentType: HeaderValue | undefined): boolean {
    if (contentType === undefined) {
        return false;
    }
    const raw = Array.isArray(contentType) ? String(contentType[0] ?? '') : String(contentType);
    return raw.trim().toLowerCase().startsWith('text/html');
}

function extractHeaderCaseInsensitive(
    headers: OutgoingHttpHeaders | readonly string[] | undefined,
    targetName: string,
): HeaderValue | undefined {
    if (!headers) {
        return undefined;
    }
    const lowerTarget = targetName.toLowerCase();
    if (Array.isArray(headers)) {
        for (let index = 0; index + 1 < headers.length; index += 2) {
            if (String(headers[index]).toLowerCase() === lowerTarget) {
                return headers[index + 1];
            }
        }
        return undefined;
    }
    for (const [key, value] of Object.entries(headers)) {
        if (key.toLowerCase() === lowerTarget) {
            return value as HeaderValue | undefined;
        }
    }
    return undefined;
}

function stripHeaderCaseInsensitive(
    headers: OutgoingHttpHeaders | readonly string[] | undefined,
    targetName: string,
): OutgoingHttpHeaders | string[] | undefined {
    if (!headers) {
        return undefined;
    }
    const lowerTarget = targetName.toLowerCase();
    if (Array.isArray(headers)) {
        const filtered: string[] = [];
        for (let index = 0; index + 1 < headers.length; index += 2) {
            if (String(headers[index]).toLowerCase() !== lowerTarget) {
                filtered.push(String(headers[index]), String(headers[index + 1]));
            }
        }
        return filtered;
    }
    const cloned: OutgoingHttpHeaders = {};
    for (const [key, value] of Object.entries(headers)) {
        if (key.toLowerCase() !== lowerTarget) {
            cloned[key] = value;
        }
    }
    return cloned;
}

export function resolveCacheControlHeader(
    rawUrl: string | undefined,
    statusCode = 200,
    contentType?: HeaderValue,
): string | null {
    if (statusCode >= 400) {
        return 'no-store';
    }
    if (isHtmlContentType(contentType)) {
        return 'no-cache';
    }
    const normalized = normalizeRequestPath(rawUrl);
    if (normalized.kind === 'traversal') {
        return 'no-cache';
    }
    if (normalized.kind !== 'valid') {
        return null;
    }
    const urlPath = normalized.path;
    if (urlPath.startsWith('/assets/')) {
        return statusCode === 200 ? 'public, max-age=31536000, immutable' : null;
    }
    if (urlPath.startsWith('/media/')) {
        return statusCode === 200 ? 'public, max-age=604800, stale-while-revalidate=86400' : null;
    }
    if (
        urlPath === '/robots.txt' ||
        urlPath === '/sitemap.xml' ||
        urlPath === '/og-image.png' ||
        urlPath === '/apple-touch-icon.png' ||
        urlPath.startsWith('/favicon')
    ) {
        return statusCode === 200 ? 'public, max-age=3600, stale-while-revalidate=86400' : null;
    }
    if (urlPath === '/' || urlPath.endsWith('.html') || !urlPath.includes('.')) {
        return 'no-cache';
    }
    return null;
}

function buildThemeInitAsset(rawSource: string): { code: string; fileName: string } {
    const minified = transformSync(rawSource, {
        loader: 'js',
        minify: true,
        target: 'es2020',
    }).code.trim();
    const digest = createHash('sha256').update(minified).digest('hex').slice(0, 8);
    return {
        code: minified,
        fileName: `assets/theme-init-${digest}.js`,
    };
}

export function compactGlslTemplates(source: string): string {
    return source.replace(/`#version 300 es\r?\n[\s\S]*?`/g, (block) => {
        const inner = block.slice(1, -1);
        const compacted = inner
            .split(/\r?\n/)
            .map((line) => line.trim())
            .filter((line) => line.length > 0)
            .join('\n');
        return `\`${compacted}\``;
    });
}

export function buildLandingJsonLd(origin: string): string {
    const graph = {
        '@context': 'https://schema.org',
        '@graph': [
            {
                '@type': 'SoftwareApplication',
                name: 'Kề Bên',
                applicationCategory: 'EducationalApplication',
                operatingSystem: 'iOS, Android, Web',
                inLanguage: ['vi', 'en'],
                url: `${origin}/`,
                description: HERO_MESSAGES.vi.meta.description,
                offers: {
                    '@type': 'Offer',
                    price: '0',
                    priceCurrency: 'VND',
                },
            },
            {
                '@type': 'FAQPage',
                mainEntity: SECTION_MESSAGES_VI.faq.items.map((item) => ({
                    '@type': 'Question',
                    name: item.question,
                    acceptedAnswer: {
                        '@type': 'Answer',
                        text: item.answer,
                    },
                })),
            },
        ],
    };
    return JSON.stringify(graph).replace(/</g, '\\u003c');
}

function buildRobotsTxt(origin: string): string {
    return `User-agent: *\nAllow: /\nSitemap: ${origin}/sitemap.xml\n`;
}

function buildSitemapXml(origin: string): string {
    return [
        '<?xml version="1.0" encoding="UTF-8"?>',
        '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:xhtml="http://www.w3.org/1999/xhtml">',
        '    <url>',
        `        <loc>${origin}/</loc>`,
        `        <xhtml:link rel="alternate" hreflang="vi" href="${origin}/" />`,
        `        <xhtml:link rel="alternate" hreflang="en" href="${origin}/?lang=en" />`,
        `        <xhtml:link rel="alternate" hreflang="x-default" href="${origin}/" />`,
        '    </url>',
        '    <url>',
        `        <loc>${origin}/?lang=en</loc>`,
        `        <xhtml:link rel="alternate" hreflang="vi" href="${origin}/" />`,
        `        <xhtml:link rel="alternate" hreflang="en" href="${origin}/?lang=en" />`,
        `        <xhtml:link rel="alternate" hreflang="x-default" href="${origin}/" />`,
        '    </url>',
        '    <url>',
        `        <loc>${origin}/devlogs</loc>`,
        `        <xhtml:link rel="alternate" hreflang="vi" href="${origin}/devlogs" />`,
        `        <xhtml:link rel="alternate" hreflang="en" href="${origin}/devlogs?lang=en" />`,
        `        <xhtml:link rel="alternate" hreflang="x-default" href="${origin}/devlogs" />`,
        '    </url>',
        '    <url>',
        `        <loc>${origin}/devlogs?lang=en</loc>`,
        `        <xhtml:link rel="alternate" hreflang="vi" href="${origin}/devlogs" />`,
        `        <xhtml:link rel="alternate" hreflang="en" href="${origin}/devlogs?lang=en" />`,
        `        <xhtml:link rel="alternate" hreflang="x-default" href="${origin}/devlogs" />`,
        '    </url>',
        '</urlset>',
        '',
    ].join('\n');
}

function applyLandingPreviewHeaders(request: IncomingMessage, response: ServerResponse): void {
    for (const [headerName, headerValue] of Object.entries(COMMON_SECURITY_HEADERS)) {
        response.setHeader(headerName, headerValue);
    }
    response.setHeader('Content-Security-Policy', PREVIEW_CONTENT_SECURITY_POLICY);
    response.setHeader(
        'Cross-Origin-Resource-Policy',
        resolveCrossOriginResourcePolicyHeader(request.url),
    );

    let cacheControlApplied = false;
    const originalWriteHead = response.writeHead.bind(response);
    const originalEnd = response.end.bind(response);

    const applyCacheControl = (
        statusCode: number,
        passedHeaders?: OutgoingHttpHeaders | readonly string[],
    ): OutgoingHttpHeaders | string[] | undefined => {
        if (cacheControlApplied || response.headersSent) {
            return passedHeaders as OutgoingHttpHeaders | string[] | undefined;
        }
        cacheControlApplied = true;
        if (statusCode >= 400) {
            response.setHeader('Cross-Origin-Resource-Policy', 'same-origin');
        }
        const contentType =
            extractHeaderCaseInsensitive(passedHeaders, 'content-type') ??
            response.getHeader('content-type');
        const cacheControl = resolveCacheControlHeader(request.url, statusCode, contentType);
        if (cacheControl !== null) {
            response.setHeader('Cache-Control', cacheControl);
            return stripHeaderCaseInsensitive(passedHeaders, 'cache-control');
        }
        return passedHeaders as OutgoingHttpHeaders | string[] | undefined;
    };

    response.writeHead = ((
        statusCode: number,
        reasonOrHeaders?: string | OutgoingHttpHeaders | readonly string[],
        maybeHeaders?: OutgoingHttpHeaders | readonly string[],
    ) => {
        if (typeof reasonOrHeaders === 'string') {
            const nextHeaders = applyCacheControl(statusCode, maybeHeaders);
            if (nextHeaders !== undefined) {
                return originalWriteHead(statusCode, reasonOrHeaders, nextHeaders);
            }
            return originalWriteHead(statusCode, reasonOrHeaders);
        }
        const nextHeaders = applyCacheControl(statusCode, reasonOrHeaders);
        if (nextHeaders !== undefined) {
            return originalWriteHead(statusCode, nextHeaders);
        }
        return originalWriteHead(statusCode);
    }) as typeof response.writeHead;

    response.end = ((...args: Parameters<typeof response.end>) => {
        applyCacheControl(response.statusCode);
        return originalEnd(...args);
    }) as typeof response.end;
}

export function createPreviewCacheHeadersPlugin(): Plugin {
    return {
        name: 'keben-landing-preview-cache-headers',
        configureServer(server) {
            server.middlewares.use((request, response, next) => {
                response.setHeader(
                    'Cross-Origin-Resource-Policy',
                    resolveCrossOriginResourcePolicyHeader(request.url),
                );
                next();
            });
        },
        configurePreviewServer(server) {
            server.middlewares.use((request, response, next) => {
                applyLandingPreviewHeaders(request, response);
                next();
            });
        },
    };
}

export function createLandingHtmlPlugin(
    landingHost: string | undefined,
    themeInitSourceOverride?: string,
): Plugin {
    const origin = resolveLandingOrigin(landingHost);
    let cachedThemeAsset: { code: string; fileName: string } | null = null;

    const getThemeInitAsset = () => {
        if (!cachedThemeAsset) {
            const rawSource = themeInitSourceOverride ?? readFileSync(themeInitScriptPath, 'utf8');
            cachedThemeAsset = buildThemeInitAsset(rawSource);
        }
        return cachedThemeAsset;
    };

    return {
        name: 'keben-landing-html',
        buildStart() {
            cachedThemeAsset = null;
            if (!themeInitSourceOverride && typeof this.addWatchFile === 'function') {
                this.addWatchFile(themeInitScriptPath);
            }
        },
        configureServer(server) {
            server.middlewares.use((request, response, next) => {
                const urlPath = request.url?.split('?')[0] ?? '';
                if (urlPath === '/theme-init.js') {
                    const source = themeInitSourceOverride ?? readFileSync(themeInitScriptPath, 'utf8');
                    response.setHeader('Content-Type', 'application/javascript; charset=utf-8');
                    response.setHeader('Cache-Control', 'no-cache');
                    response.end(source);
                    return;
                }
                next();
            });
        },
        transform(code, id) {
            const normalizedId = id.replace(/\\/g, '/');
            if (!normalizedId.endsWith('asciiBackdrop/shaders.ts') && !normalizedId.endsWith('AsciiBackdrop.tsx')) {
                return null;
            }
            const compacted = compactGlslTemplates(code);
            if (compacted === code) {
                return null;
            }
            return { code: compacted, map: null };
        },
        generateBundle() {
            const themeInitAsset = getThemeInitAsset();
            this.emitFile({
                type: 'asset',
                fileName: themeInitAsset.fileName,
                source: themeInitAsset.code,
            });
            this.emitFile({
                type: 'asset',
                fileName: 'robots.txt',
                source: buildRobotsTxt(origin),
            });
            this.emitFile({
                type: 'asset',
                fileName: 'sitemap.xml',
                source: buildSitemapXml(origin),
            });
        },
        transformIndexHtml: {
            order: 'post',
            handler(html, context) {
                let transformed = html
                    .replace('<link rel="canonical" href="/" />', () => `<link rel="canonical" href="${origin}/" />`)
                    .replace(
                        '<link rel="alternate" hreflang="vi" href="/" />',
                        () => `<link rel="alternate" hreflang="vi" href="${origin}/" />`,
                    )
                    .replace(
                        '<link rel="alternate" hreflang="en" href="/?lang=en" />',
                        () => `<link rel="alternate" hreflang="en" href="${origin}/?lang=en" />`,
                    )
                    .replace(
                        '<link rel="alternate" hreflang="x-default" href="/" />',
                        () => `<link rel="alternate" hreflang="x-default" href="${origin}/" />`,
                    )
                    .replace(
                        '<meta property="og:url" content="/" />',
                        () => `<meta property="og:url" content="${origin}/" />`,
                    )
                    .replace(
                        '<meta property="og:image" content="/og-image.png" />',
                        () => `<meta property="og:image" content="${origin}/og-image.png" />`,
                    )
                    .replace(
                        '<meta name="twitter:image" content="/og-image.png" />',
                        () => `<meta name="twitter:image" content="${origin}/og-image.png" />`,
                    );

                const jsonLdScriptPattern = /<script type="application\/ld\+json">[\s\S]*?<\/script>/;
                if (jsonLdScriptPattern.test(transformed)) {
                    transformed = transformed.replace(
                        jsonLdScriptPattern,
                        () => `<script type="application/ld+json">${buildLandingJsonLd(origin)}</script>`,
                    );
                } else {
                    transformed = transformed.replace('"url": "/"', () => `"url": "${origin}/"`);
                }

                const themeScriptTag = context.bundle
                    ? `<script src="/${getThemeInitAsset().fileName}"></script>`
                    : '<script src="/theme-init.js"></script>';

                if (transformed.includes('<script src="/theme-init.js"></script>')) {
                    transformed = transformed.replace('<script src="/theme-init.js"></script>', () => themeScriptTag);
                } else {
                    transformed = transformed.replace(
                        '<link rel="apple-touch-icon" sizes="180x180" href="/apple-touch-icon.png" />',
                        () =>
                            `<link rel="apple-touch-icon" sizes="180x180" href="/apple-touch-icon.png" />\n        ${themeScriptTag}`,
                    );
                }

                const tags: HtmlTagDescriptor[] = [];

                if (context.bundle) {
                    const fontAssetPaths = Object.keys(context.bundle)
                        .filter((fileName) => fileName.endsWith('.woff2') && fileName.includes('google-sans'))
                        .sort((left, right) => {
                            const leftPriority = left.includes('vietnamese') ? 0 : 1;
                            const rightPriority = right.includes('vietnamese') ? 0 : 1;
                            if (leftPriority !== rightPriority) {
                                return leftPriority - rightPriority;
                            }
                            return left.localeCompare(right);
                        });

                    for (const fileName of fontAssetPaths) {
                        tags.push({
                            tag: 'link',
                            attrs: {
                                rel: 'preload',
                                href: `/${fileName}`,
                                as: 'font',
                                type: 'font/woff2',
                                crossorigin: '',
                            },
                            injectTo: 'head',
                        });
                    }
                }

                return { html: transformed, tags };
            },
        },
    };
}

export default defineConfig(({ mode }) => {
    const env = loadEnv(mode, repoRoot, 'KEBEN_LANDING_');
    const rawHost = env.KEBEN_LANDING_HOST || process.env.KEBEN_LANDING_HOST;
    const validatedHost = validateLandingHost(rawHost);
    const allowedHosts = validatedHost ? [validatedHost] : [];

    return {
        plugins: [react(), createLandingHtmlPlugin(validatedHost ?? undefined), createPreviewCacheHeadersPlugin()],
        build: {
            assetsInlineLimit: 0,
            rollupOptions: {
                output: {
                    manualChunks(id) {
                        if (id.includes('vite/preload-helper')) {
                            return 'vendor-react';
                        }
                        if (!id.includes('node_modules')) {
                            return undefined;
                        }
                        if (id.includes('/react/') || id.includes('/react-dom/') || id.includes('/scheduler/')) {
                            return 'vendor-react';
                        }
                        if (id.includes('/lenis/')) {
                            return 'vendor-lenis';
                        }
                        return undefined;
                    },
                },
            },
        },
        server: {
            port: 5174,
            allowedHosts,
            headers: {
                ...COMMON_SECURITY_HEADERS,
                'Content-Security-Policy': DEV_CONTENT_SECURITY_POLICY,
            },
        },
        preview: {
            port: 4174,
            allowedHosts,
            headers: {
                ...COMMON_SECURITY_HEADERS,
                'Content-Security-Policy': PREVIEW_CONTENT_SECURITY_POLICY,
            },
        },
        test: {
            projects: [
                {
                    extends: true,
                    test: {
                        name: 'dom',
                        environment: 'jsdom',
                        setupFiles: ['./src/test/setup.ts'],
                        include: ['src/**/*.test.tsx'],
                    },
                },
                {
                    extends: true,
                    test: {
                        name: 'node',
                        environment: 'node',
                        include: ['src/**/*.test.ts'],
                    },
                },
            ],
        },
    };
});
