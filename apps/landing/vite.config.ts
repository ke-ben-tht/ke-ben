import { fileURLToPath } from 'node:url';
import { loadEnv } from 'vite';
import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';

const repoRoot = fileURLToPath(new URL('../../', import.meta.url));

export default defineConfig(({ mode }) => {
    const { KEBEN_LANDING_HOST } = loadEnv(mode, repoRoot, 'KEBEN_LANDING_HOST');
    const allowedHosts = KEBEN_LANDING_HOST ? [KEBEN_LANDING_HOST] : [];

    return {
        plugins: [react()],
        build: {
            rollupOptions: {
                output: {
                    manualChunks(id) {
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
        },
        preview: {
            port: 4174,
            allowedHosts,
        },
        test: {
            environment: 'jsdom',
        },
    };
});
