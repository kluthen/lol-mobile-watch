import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  // host: true -> reachable from the phone on the LAN
  server: {
    host: true,
    port: 5173,
    // Relay API (cd api && go run ./cmd/api)
    proxy: { '/api': 'http://localhost:8091' },
  },
  preview: { host: true, port: 4173, proxy: { '/api': 'http://localhost:8091' } },
})
