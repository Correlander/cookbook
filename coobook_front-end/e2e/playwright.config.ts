import { defineConfig } from '@playwright/test'
import { resolve } from 'node:path'

export default defineConfig({
  testDir: '.',
  testMatch: '**/*.spec.ts',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  reporter: resolve(process.cwd(), 'e2e/safe-reporter.ts'),
  outputDir: process.env.PLAYWRIGHT_OUTPUT_DIR ?? '/tmp/cookbook-playwright-output',
  use: {
    baseURL: process.env.PLAYWRIGHT_BASE_URL ?? 'http://127.0.0.1:4178',
    browserName: 'chromium',
    headless: true,
    // Fail on the stuck click or fill, not on the whole test's time limit.
    actionTimeout: 12_000,
    trace: 'off',
    screenshot: 'off',
    video: 'off',
  },
})
