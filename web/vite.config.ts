/// <reference types="vitest/config" />
import { writeFileSync } from 'node:fs'
import { fileURLToPath, URL } from 'node:url'
import { defineConfig, type Plugin } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'

// The production build is embedded into the Go binary through
// internal/webassets (go:embed), so the output goes straight there.
const backend = process.env.TRACKCORE_DEV_BACKEND ?? 'http://127.0.0.1:8082'

const outDir = fileURLToPath(new URL('../internal/webassets/dist', import.meta.url))

/**
 * `emptyOutDir` wipes internal/webassets/dist, but the Go package embeds
 * `all:dist` and keeps a committed dist/.gitkeep so `go build` works before
 * the UI is built; recreate it after every build.
 */
function keepGitkeep(): Plugin {
  return {
    name: 'trackcore-keep-gitkeep',
    apply: 'build',
    closeBundle() {
      writeFileSync(`${outDir}/.gitkeep`, '')
    },
  }
}

export default defineConfig({
  plugins: [vue(), tailwindcss(), keepGitkeep()],
  resolve: {
    alias: { '@': fileURLToPath(new URL('./src', import.meta.url)) },
  },
  build: {
    outDir,
    emptyOutDir: true,
    sourcemap: false,
    chunkSizeWarningLimit: 1200,
    rollupOptions: {
      output: {
        manualChunks: {
          maplibre: ['maplibre-gl'],
          vendor: ['vue', 'vue-router', 'pinia', 'vue-i18n', 'reka-ui'],
        },
      },
    },
  },
  optimizeDeps: {
    include: ['maplibre-gl', 'echarts/core', 'echarts/charts', 'echarts/components', 'echarts/renderers', 'reka-ui', '@lucide/vue'],
  },
  server: {
    // E2E runs disable HMR so file edits never reload a page mid-test.
    hmr: process.env.TRACKCORE_E2E ? false : undefined,
    proxy: {
      '/api': { target: backend, changeOrigin: false },
      '/ws': { target: backend.replace(/^http/, 'ws'), ws: true },
    },
  },
  test: {
    environment: 'jsdom',
    globals: false,
    include: ['src/**/*.spec.ts'],
    setupFiles: ['src/test/setup.ts'],
    restoreMocks: true,
    css: false,
  },
})
