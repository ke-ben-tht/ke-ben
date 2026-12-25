import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import type { IncomingMessage, OutgoingHttpHeaders, ServerResponse } from 'node:http';
import { posix } from 'node:path';
import { fileURLToPath } from 'node:url';
import { transformSync } from 'esbuild';
import { loadEnv, type Plugin } from 'vite';
import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';

const repoRoot = fileURLToPath(new URL('../../', import.meta.url));
const themeInitScriptPath = fileURLToPath(new URL('./src/theme-init.js', import.meta.url));
const apiOrigin = process.env.VITE_API_ORIGIN || 'http://localhost:8080';

const RFC1123_HOSTNAME_PATTERN =
    /^(?=.{1,253}$)[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+$/i;

export const COMMON_SECURITY_HEADERS: Record<string, string> = {
    'X-Content-Type-Options': 'nosniff',
    'X-Frame-Options': 'DENY',
    'Referrer-Policy': 'no-referrer',
    'Permissions-Policy': 'camera=(self), microphone=(), geolocation=()',
    'Cross-Origin-Opener-Policy': 'same-origin',
    'Cross-Origin-Resource-Policy': 'same-origin',
};

export const PREVIEW_CONTENT_SECURITY_POLICY = [
    "default-src 'self'",
    "script-src 'self'",
    "style-src 'self'",
    "style-src-elem 'self'",
    "style-src-attr 'unsafe-inline'",
    "font-src 'self'",
    "img-src 'self' blob: data:",
    "media-src 'self' blob:",
    "connect-src 'self'",
    "worker-src 'self'",
    "manifest-src 'self'",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self'",
    "frame-ancestors 'none'",
].join('; ');

export const DEV_CONTENT_SECURITY_POLICY = [
    "default-src 'self'",
    "script-src 'self' 'unsafe-inline'",
    "style-src 'self' 'unsafe-inline'",
    "font-src 'self'",
    "img-src 'self' blob: data:",
    "media-src 'self' blob:",
    "connect-src 'self' ws: wss:",
    "worker-src 'self'",
    "manifest-src 'self'",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self'",
    "frame-ancestors 'none'",
].join('; ');

type HeaderValue = number | string | readonly string[];

type NormalizedRequestPathResult =
    | { kind: 'valid'; path: string }
    | { kind: 'traversal' }
    | { kind: 'invalid' };

export function normalizeRequestPath(rawUrl: string | undefined): NormalizedRequestPathResult {
    if (!rawUrl) {
        return { kind: 'invalid' };
    }
    const pathOnly = rawUrl.split(/[?#]/, 1)[0] ?? '';
    if (
        !pathOnly.startsWith('/') ||
        pathOnly.startsWith('//') ||
        pathOnly.includes('\\') ||
        pathOnly.includes('\0')
    ) {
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
        if (nextDecoded.includes('\\') || nextDecoded.includes('\0') || nextDecoded.startsWith('//')) {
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

export function validateHostname(rawHost: string | undefined): string | null {
    if (!rawHost) {
        return null;
    }
    if (/[\r\n\0]/.test(rawHost)) {
        throw new Error(`Invalid KEBEN_WEB_HOST: ${JSON.stringify(rawHost)}`);
    }
    const trimmed = rawHost.trim();
    if (trimmed.length === 0) {
        return null;
    }
    if (!RFC1123_HOSTNAME_PATTERN.test(trimmed)) {
        throw new Error(`Invalid KEBEN_WEB_HOST: ${JSON.stringify(rawHost)}`);
    }
    return trimmed.toLowerCase();
}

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
    if (urlPath === '/theme-init.js') {
        return statusCode === 200 ? 'public, max-age=3600, stale-while-revalidate=86400' : null;
    }
    if (urlPath === '/' || urlPath === '/sw.js' || urlPath.endsWith('.html') || !urlPath.includes('.')) {
        return 'no-cache';
    }
    return null;
}

function applyPreviewSecurityAndCacheHeaders(request: IncomingMessage, response: ServerResponse): void {
    for (const [headerName, headerValue] of Object.entries(COMMON_SECURITY_HEADERS)) {
        response.setHeader(headerName, headerValue);
    }
    response.setHeader('Content-Security-Policy', PREVIEW_CONTENT_SECURITY_POLICY);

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

export function previewCacheHeadersPlugin(): Plugin {
    return {
        name: 'keben-preview-cache-headers',
        configurePreviewServer(server) {
            server.middlewares.use((request, response, next) => {
                applyPreviewSecurityAndCacheHeaders(request, response);
                next();
            });
        },
    };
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

export function themeInitPlugin(themeInitSourceOverride?: string): Plugin {
    let cachedThemeAsset: { code: string; fileName: string } | null = null;

    const getThemeInitAsset = () => {
        if (!cachedThemeAsset) {
            const rawSource = themeInitSourceOverride ?? readFileSync(themeInitScriptPath, 'utf8');
            cachedThemeAsset = buildThemeInitAsset(rawSource);
        }
        return cachedThemeAsset;
    };

    return {
        name: 'keben-theme-init',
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
        generateBundle() {
            const themeInitAsset = getThemeInitAsset();
            this.emitFile({
                type: 'asset',
                fileName: themeInitAsset.fileName,
                source: themeInitAsset.code,
            });
        },
        transformIndexHtml: {
            order: 'post',
            handler(html, context) {
                const themeScriptTag = context.bundle
                    ? `<script src="/${getThemeInitAsset().fileName}"></script>`
                    : '<script src="/theme-init.js"></script>';
                if (html.includes('<script src="/theme-init.js"></script>')) {
                    return html.replace('<script src="/theme-init.js"></script>', () => themeScriptTag);
                }
                return html.replace(
                    '<link rel="manifest" href="/site.webmanifest" />',
                    () => `<link rel="manifest" href="/site.webmanifest" />\n        ${themeScriptTag}`,
                );
            },
        },
    };
}

function fontPreloadPlugin(): Plugin {
    return {
        name: 'keben-font-preload',
        transformIndexHtml: {
            order: 'post',
            handler(_html, context) {
                if (!context.bundle) {
                    return [];
                }
                const preloadFontFileNames = Object.values(context.bundle)
                    .filter((item) => {
                        if (item.type !== 'asset') {
                            return false;
                        }
                        const fileName = item.fileName;
                        return (
                            fileName.endsWith('.woff2') &&
                            !fileName.includes('latin-ext') &&
                            (fileName.includes('google-sans-vietnamese-') ||
                                fileName.includes('google-sans-latin-'))
                        );
                    })
                    .map((item) => item.fileName)
                    .sort((left, right) => {
                        const leftIsVietnamese = left.includes('vietnamese');
                        const rightIsVietnamese = right.includes('vietnamese');
                        if (leftIsVietnamese !== rightIsVietnamese) {
                            return leftIsVietnamese ? -1 : 1;
                        }
                        return left.localeCompare(right);
                    });

                return preloadFontFileNames.map((fileName) => ({
                    tag: 'link',
                    attrs: {
                        rel: 'preload',
                        as: 'font',
                        type: 'font/woff2',
                        href: `/${fileName}`,
                        crossorigin: '',
                    },
                    injectTo: 'head',
                }));
            },
        },
    };
}

export default defineConfig(({ mode }) => {
    const env = loadEnv(mode, repoRoot, 'KEBEN_WEB_');
    const rawHost = env.KEBEN_WEB_HOST || process.env.KEBEN_WEB_HOST;
    const validatedHost = validateHostname(rawHost);
    const allowedHosts = validatedHost ? [validatedHost] : [];

    return {
        plugins: [react(), previewCacheHeadersPlugin(), themeInitPlugin(), fontPreloadPlugin()],
        build: {
            rollupOptions: {
                output: {
                    manualChunks(id) {
                        if (id.includes('vite/preload-helper')) {
                            return 'vendor-react';
                        }
                        if (
                            id.includes('/src/shared/components/KeBenShield.tsx') ||
                            id.includes('/src/shared/components/KeBenBrandIcon')
                        ) {
                            return 'brand-shield';
                        }
                        if (
                            id.includes('/src/features/student/shared/CompanionAvatar') ||
                            id.includes('/src/features/student/shared/friendCode')
                        ) {
                            return 'student-shared';
                        }
                        if (!id.includes('node_modules')) {
                            return undefined;
                        }
                        if (id.includes('/react/') || id.includes('/react-dom/') || id.includes('/scheduler/')) {
                            return 'vendor-react';
                        }
                        if (id.includes('/lucide-react/')) {
                            return 'vendor-icons';
                        }
                        return undefined;
                    },
                },
            },
        },
        worker: {
            format: 'es',
        },
        server: {
            port: 5173,
            allowedHosts,
            headers: {
                ...COMMON_SECURITY_HEADERS,
                'Content-Security-Policy': DEV_CONTENT_SECURITY_POLICY,
            },
            proxy: {
                '/api': {
                    target: apiOrigin,
                    changeOrigin: true,
                },
                '/healthz': {
                    target: apiOrigin,
                    changeOrigin: true,
                },
            },
        },
        preview: {
            port: 4173,
            allowedHosts,
            headers: {
                ...COMMON_SECURITY_HEADERS,
                'Content-Security-Policy': PREVIEW_CONTENT_SECURITY_POLICY,
            },
        },
        test: {
            pool: 'threads',
            projects: [
                {
                    extends: true,
                    test: {
                        name: 'dom',
                        environment: 'jsdom',
                        setupFiles: ['./src/test/setup.ts'],
                        include: ['src/**/*.test.{ts,tsx}'],
                        exclude: ['src/viteConfig.test.ts'],
                    },
                },
                {
                    extends: true,
                    test: {
                        name: 'node',
                        environment: 'node',
                        include: ['src/viteConfig.test.ts'],
                    },
                },
            ],
        },
    };
});
