import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// Dev-only server for the UI against canned API answers (mock/main.ts).
export default defineConfig({
  root: 'mock',
  // The same Tailwind plugin and `@/` alias as vite.config.ts, or the UI does not load here.
  plugins: [react(), tailwindcss()],
  resolve: { alias: { '@': decodeURIComponent(new URL('./src', import.meta.url).pathname) } },
  // The mock reads the connector catalogue the gateway ships.
  server: { port: 5174, strictPort: true, fs: { allow: ['..', '../../internal/connectors/catalog'] } },
})
