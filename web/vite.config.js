import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  // host: true -> reachable from the phone on the LAN
  server: { host: true, port: 5173 },
  preview: { host: true, port: 4173 },
})
