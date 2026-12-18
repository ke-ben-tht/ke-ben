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
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self'",
    "frame-ancestors 'none'",
].join('; ');

function previewCacheHeadersPlugin(): Plugin {
    return {
        name: 'keben-preview-cache-headers',
        configurePreviewServer(server) {
            server.middlewares.use((req, res, next) => {
                const urlPath = req.url?.split('?')[0] ?? '';
                if (urlPath.startsWith('/assets/')) {
                    res.setHeader('Cache-Control', 'public, max-age=31536000, immutable');
                } else if (urlPath === '/' || urlPath === '/sw.js' || urlPath.endsWith('.html') || !urlPath.includes('.')) {
                    res.setHeader('Cache-Control', 'no-cache');
                }
                next();
            });
        },
    };
}

export default defineConfig(({ mode }) => {
    const { KEBEN_WEB_HOST } = loadEnv(mode, repoRoot, 'KEBEN_WEB_HOST');
    const allowedHosts = KEBEN_WEB_HOST ? [KEBEN_WEB_HOST] : [];

    return {
        plugins: [react(), previewCacheHeadersPlugin()],
        build: {
            rollupOptions: {
                output: {
                    manualChunks(id) {
                        if (
                            id.includes('/src/shared/components/KeBenShieldStatic') ||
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
                        if (id.includes('/gsap/')) {
                            return 'vendor-gsap';
                        }
                        if (id.includes('/motion/') || id.includes('/framer-motion/')) {
                            return 'vendor-motion';
                        }
                        if (id.includes('/lucide-react/')) {
                            return 'vendor-lucide';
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
            headers: commonSecurityHeaders,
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
