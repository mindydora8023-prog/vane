import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import path from 'node:path';

export default defineConfig({
  root: path.resolve(__dirname, '.'),
  base: './',
  plugins: [
    react(),
    {
      name: 'android-classic-script',
      transformIndexHtml(html) {
        // Android WebView loads from file:///android_asset; classic IIFE script
        // avoids module/CORS restrictions on that origin.
        return html
          .replace(' type="module" crossorigin', ' defer')
          .replace(/ crossorigin/g, '');
      },
    },
  ],
  build: {
    outDir: path.resolve(__dirname, '../../android/app/src/main/assets/rule-table'),
    emptyOutDir: true,
    target: 'es2020',
    sourcemap: false,
    modulePreload: false,
    rollupOptions: {
      input: { index: path.resolve(__dirname, 'rule-table.html') },
      output: {
        format: 'iife',
        inlineDynamicImports: true,
        entryFileNames: 'assets/rule-table.js',
        assetFileNames: 'assets/rule-table.[ext]',
      },
    },
  },
});
