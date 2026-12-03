import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'

// The dev server's port is fixed so the Tauri config's devUrl and the CSP's
// localhost entries stay true. strictPort makes a port clash fail loudly instead of
// silently moving to another port Tauri is not pointing at.
export default defineConfig({
  plugins: [react(), tailwindcss()],
  clearScreen: false,
  server: {
    port: 1420,
    strictPort: true,
    host: '127.0.0.1',
  },
  build: {
    // Tauri's webview is a current Edge, so the output does not need to carry
    // polyfills for older browsers.
    target: 'chrome120',
    sourcemap: false,
    // A single chunk keeps the first paint fast; the app is small.
    chunkSizeWarningLimit: 1200,
  },
})
