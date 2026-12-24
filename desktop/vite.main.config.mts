import { defineConfig } from 'vite';

// https://vitejs.dev/config
export default defineConfig({
  // Electron's own, which Forge does not list.
  build: { rollupOptions: { external: ['original-fs'] } },
  define: {
    __RIFT_VARIANT__: JSON.stringify(process.env.RIFT_APP_VARIANT ?? ''),
  },
});
