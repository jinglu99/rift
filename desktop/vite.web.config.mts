import fs from 'node:fs';
import path from 'node:path';
import { defineConfig, searchForWorkspaceRoot } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';

// The web app rift-server hosts (decision 0077); its CSP comes from the server's response headers.
const pkg = JSON.parse(
  fs.readFileSync(path.resolve(import.meta.dirname, 'package.json'), 'utf8'),
) as { version: string };

export default defineConfig({
  plugins: [react(), tailwindcss()],
  define: {
    __RIFT_VERSION__: JSON.stringify(process.env.VERSION || pkg.version),
    __RIFT_VARIANT__: JSON.stringify(process.env.RIFT_APP_VARIANT ?? ''),
  },
  build: {
    outDir: 'out/web',
    emptyOutDir: true,
    rollupOptions: {
      input: { index: path.resolve(import.meta.dirname, 'web.html') },
    },
  },
  server: {
    fs: {
      allow: [
        searchForWorkspaceRoot(process.cwd()),
        path.resolve(import.meta.dirname, '../shared'),
      ],
    },
    proxy: { '/web/api': { target: 'http://127.0.0.1:8080', ws: true } },
  },
});
