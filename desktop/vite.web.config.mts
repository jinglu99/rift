import fs from 'node:fs';
import path from 'node:path';
import { defineConfig, searchForWorkspaceRoot } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import { webIcons } from './webicons';

// The web app rift-server hosts (decision 0077); its CSP comes from the server's response headers.
const pkg = JSON.parse(
  fs.readFileSync(path.resolve(import.meta.dirname, 'package.json'), 'utf8'),
) as { version: string };

export default defineConfig({
  plugins: [
    react(),
    tailwindcss(),
    {
      name: 'rift-web-icons',
      transformIndexHtml: {
        order: 'pre',
        handler: (html) => webIcons(html, process.env.RIFT_APP_VARIANT),
      },
    },
  ],
  define: {
    __RIFT_VERSION__: JSON.stringify(process.env.VERSION || pkg.version),
    __RIFT_VARIANT__: JSON.stringify(process.env.RIFT_APP_VARIANT ?? ''),
  },
  build: {
    outDir: 'out/web',
    emptyOutDir: true,
    // Small files become data: URLs otherwise, which not every browser and home screen takes for an icon.
    assetsInlineLimit: (file) =>
      file.includes('/assets/web/') ? false : undefined,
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
