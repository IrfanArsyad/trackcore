/// <reference types="vitest/config" />
import { readdirSync, readFileSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath, URL } from 'node:url'
import { brotliCompressSync, constants as zlib, gzipSync } from 'node:zlib'
import { defineConfig, searchForWorkspaceRoot, type Plugin } from 'vite'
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

/**
 * Writes `<file>.br` and `<file>.gz` next to every text asset so the Go
 * handler (internal/webassets: precompressed siblings) can send them to
 * browsers that accept the encoding; without them the ~1 MB map chunk went
 * over the wire uncompressed. index.html stays uncompressed (it is tiny and
 * revalidated on every load). A variant is only kept when it saves ≥ 10 %.
 */
function precompress(): Plugin {
  const text = /\.(js|css|svg|json|txt|webmanifest)$/
  return {
    name: 'trackcore-precompress',
    apply: 'build',
    closeBundle() {
      const walk = (dir: string): string[] => readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)]))
      for (const file of walk(outDir)) {
        if (!text.test(file)) continue
        const raw = readFileSync(file)
        if (raw.length < 1024) continue
        const variants: [string, Buffer][] = [
          ['.br', brotliCompressSync(raw, { params: { [zlib.BROTLI_PARAM_QUALITY]: 11, [zlib.BROTLI_PARAM_SIZE_HINT]: raw.length } })],
          ['.gz', gzipSync(raw, { level: 9 })],
        ]
        for (const [ext, buf] of variants) {
          if (buf.length <= raw.length * 0.9) writeFileSync(file + ext, buf)
        }
      }
    },
  }
}

export default defineConfig({
  plugins: [vue(), tailwindcss(), keepGitkeep(), precompress()],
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
    // the in-app user guide imports ../docs/manual (Markdown and screenshots)
    fs: { allow: [searchForWorkspaceRoot(process.cwd()), fileURLToPath(new URL('../docs/manual', import.meta.url))] },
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
    // tokens.css is read raw by the contrast test (src/styles/tokens.spec.ts)
    css: { include: [/tokens\.css/] },
  },
})
