import { svelte } from '@sveltejs/vite-plugin-svelte'
import { defineConfig } from 'vite'

export default defineConfig({
  plugins: [svelte()],
  build: {
    outDir: '../internal/web/dist',
    emptyOutDir: false, // .gitkeep must stay. "make web" cleans up.
    assetsInlineLimit: 0,
    modulePreload: { polyfill: false },
  },
  // "npm run dev" works with a service on this port.
  server: { proxy: { '/api': 'http://127.0.0.1:8080' } },
})
