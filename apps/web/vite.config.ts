import { fileURLToPath } from 'node:url';
import { loadEnv, type Plugin } from 'vite';
import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';

const repoRoot = fileURLToPath(new URL('../../', import.meta.url));
const apiOrigin = process.env.VITE_API_ORIGIN || 'http://localhost:8080';

const commonSecurityHeaders: Record<string, string> = {
    'X-Content-Type-Options': 'nosniff',
    'X-Frame-Options': 'DENY',
    'Referrer-Policy': 'no-referrer',
    'Permissions-Policy': 'camera=(self), microphone=(), geolocation=()',
    'Cross-Origin-Opener-Policy': 'same-origin',
    'Cross-Origin-Resource-Policy': 'same-origin',
};

const previewContentSecurityPolicy = [
    "default-src 'self'",
    "script-src 'self'",
    "style-src 'self' 'unsafe-inline'",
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

const devContentSecurityPolicy = [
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

function previewCacheHeadersPlugin(): Plugin {
    return {
        name: 'keben-preview-cache-headers',
        configurePreviewServer(server) {
            server.middlewares.use((request, response, next) => {
                const urlPath = request.url?.split('?')[0] ?? '';
                if (urlPath.startsWith('/assets/')) {
                    response.setHeader('Cache-Control', 'public, max-age=31536000, immutable');
                } else if (urlPath === '/theme-init.js') {
                    response.setHeader('Cache-Control', 'public, max-age=3600, stale-while-revalidate=86400');
                } else if (urlPath === '/' || urlPath === '/sw.js' || urlPath.endsWith('.html') || !urlPath.includes('.')) {
                    response.setHeader('Cache-Control', 'no-cache');
                }
                next();
            });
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
    const { KEBEN_WEB_HOST } = loadEnv(mode, repoRoot, 'KEBEN_WEB_HOST');
    const allowedHosts = KEBEN_WEB_HOST ? [KEBEN_WEB_HOST] : [];

    return {
        plugins: [react(), previewCacheHeadersPlugin(), fontPreloadPlugin()],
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
                ...commonSecurityHeaders,
                'Content-Security-Policy': devContentSecurityPolicy,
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
                ...commonSecurityHeaders,
                'Content-Security-Policy': previewContentSecurityPolicy,
            },
        },
        test: {
            environment: 'jsdom',
        },
    };
});
