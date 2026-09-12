import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'
import path from 'node:path'

// During `pnpm dev` the UI runs on your PC while the API stays on the phone.
// Point this at the device so you can iterate on the frontend without the
// build-and-upload cycle:
//
//   PANEL_DEV_TARGET=http://192.168.1.100:8080 pnpm dev
const target = process.env.PANEL_DEV_TARGET ?? 'http://127.0.0.1:8080'

export default defineConfig({
  base: '/',
  plugins: [vue(), tailwindcss()],
  resolve: {
    alias: {
      '@': path.resolve(import.meta.dirname, './src'),
    },
  },
  server: {
    proxy: {
      // ws is required: the terminal endpoint upgrades to a WebSocket.
      '/api': { target, changeOrigin: true, ws: true },
    },
  },
  build: {
    // The whole bundle is embedded in the Go binary, so a couple of larger
    // chunks beat many small ones.
    chunkSizeWarningLimit: 1200,
  },
})
