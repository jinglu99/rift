import { defineConfig } from 'vite';

// https://vitejs.dev/config
export default defineConfig({
  define: {
    __RIFT_VARIANT__: JSON.stringify(process.env.RIFT_APP_VARIANT ?? ''),
  },
});
