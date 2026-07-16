import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'

// La SPA est buildée vers internal/web/dist et embarquée dans le binaire Go
// (go:embed). base relative pour être servie à la racine par le binaire.
export default defineConfig({
  plugins: [vue()],
  base: '/',
  build: {
    outDir: '../internal/web/dist',
    emptyOutDir: true,
  },
  server: {
    // En dev (npm run dev), proxifie l'API vers le binaire Go local.
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/healthz': 'http://127.0.0.1:8080',
    },
  },
})
