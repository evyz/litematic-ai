import { fileURLToPath } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

const api = process.env.API_URL ?? 'http://127.0.0.1:8080'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) } },
  // Same paths as nginx serves in production, so no CORS is needed.
  server: { proxy: { '/api': api, '/ws': { target: api, ws: true } } },
  // Textures stay separate files instead of being inlined into the bundle.
  build: { assetsInlineLimit: 0 },
})
