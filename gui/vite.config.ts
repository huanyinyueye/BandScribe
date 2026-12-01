import { cp } from 'node:fs/promises';
import { resolve } from 'node:path';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { alphaTab } from '@coderline/alphatab-vite';

export default defineConfig({
  plugins: [react(), alphaTab(), {
    name: 'bundle-pdf-resources',
    apply: 'build',
    async writeBundle({ dir }) {
      await Promise.all(['cmaps', 'iccs', 'standard_fonts', 'wasm'].map((folder) =>
        cp(resolve('node_modules/pdfjs-dist', folder), resolve(dir ?? 'dist', 'pdf', folder), { recursive: true })));
    },
  }],
  server: {
    host: '127.0.0.1',
    port: 5173,
    proxy: { '/api': { target: 'http://127.0.0.1:8765', ws: true } },
  },
  build: {
    outDir: 'dist', emptyOutDir: true, chunkSizeWarningLimit: 4000,
    // pdf-render.html is the headless page behind `bandscribe-cli pdf`.
    rollupOptions: { input: { main: resolve('index.html'), 'pdf-render': resolve('pdf-render.html') } },
  },
});
