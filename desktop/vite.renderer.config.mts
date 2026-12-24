import path from 'node:path';
import { defineConfig, searchForWorkspaceRoot, type Plugin } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

// Only in builds: the dev server needs inline scripts for hot reload.
const csp: Plugin = {
  name: 'rift-csp',
  apply: 'build',
  transformIndexHtml: () => [
    {
      tag: 'meta',
      attrs: {
        'http-equiv': 'Content-Security-Policy',
        content:
          "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'",
      },
      injectTo: 'head-prepend',
    },
  ],
};

export default defineConfig({
  plugins: [react(), tailwindcss(), csp],
  define: {
    __RIFT_VARIANT__: JSON.stringify(process.env.RIFT_APP_VARIANT ?? ''),
  },
  // shared/ sits outside the desktop project; the dev server refuses it otherwise.
  server: {
    fs: {
      allow: [
        searchForWorkspaceRoot(process.cwd()),
        path.resolve(import.meta.dirname, '../shared'),
      ],
    },
  },
});
