import vue from '@vitejs/plugin-vue';
import { defineConfig } from 'vite-plus';

import { mockApi } from './mock/api';

// nudge's web UI. `vp dev` proxies the API to a nudge server on localhost:8080
// (NUDGE_DEV_API to change it); `vp build` writes dist/, which `make web-build` and the
// Dockerfile copy into backend/internal/web/dist for embedding. NUDGE_DEV_MOCK=1 answers
// the API from fake data in mock/ instead (`make web-mock`).
const api = process.env.NUDGE_DEV_API ?? 'http://localhost:8080';
const mock = process.env.NUDGE_DEV_MOCK === '1';

export default defineConfig({
  plugins: [vue(), ...(mock ? [mockApi()] : [])],
  server: {
    proxy: mock ? {} : { '/api': { target: api, changeOrigin: false, ws: true } },
  },
  build: {
    outDir: 'dist',
    // The server's CSP allows no inline scripts; inline styles only for the terminal.
    assetsInlineLimit: 0,
  },
  test: {
    environment: 'jsdom',
    // One jsdom per worker instead of per file (it was ~60% of the run); files stay isolated.
    pool: 'vmThreads',
    // Vitest starts a worker per core it sees (availableParallelism - 1), but on CI the
    // runner shares its host with the Go -race, lint and image jobs and may have a CPU
    // quota node doesn't read. The tests only wait on fake timers and mocked fetches, so
    // they're CPU-bound: 15 workers on one core take twice as long overall and stretch
    // each test 10x, past the 5s timeout. Two workers keep every test near its local time.
    maxWorkers: process.env.CI ? 2 : undefined,
    include: ['src/**/*.test.ts'],
    // Settles every router navigation before the test ends (see the file).
    setupFiles: ['src/test-setup.ts'],
  },
  lint: {
    ignorePatterns: ['dist/**', 'node_modules/**'],
  },
  fmt: {
    ignorePatterns: ['dist/**', 'node_modules/**', 'package-lock.json'],
    singleQuote: true,
    semi: true,
    printWidth: 110,
  },
});
