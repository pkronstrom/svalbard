import { defineConfig } from '@playwright/test';
import { proxyServer } from './linux/env';

// One worker: each suite's tests share one server and walk one vault
// through its life in order.
export default defineConfig({
  testDir: '.',
  globalSetup: './global-setup.ts',
  workers: 1,
  fullyParallel: false,
  retries: 0,
  timeout: 5 * 60_000,
  expect: { timeout: 15_000 },
  reporter: [['list'], ['html', { open: 'never', outputFolder: 'report' }]],
  outputDir: 'test-results',
  use: {
    // The installed Chrome: no browser download.
    channel: 'chrome',
    viewport: { width: 1440, height: 900 },
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [
    { name: 'configurator-setup', testMatch: 'configurator/configurator.setup.ts', teardown: 'configurator-teardown' },
    { name: 'configurator-teardown', testMatch: 'configurator/configurator.teardown.ts' },
    { name: 'configurator', testMatch: 'configurator/**/*.spec.ts', dependencies: ['configurator-setup'] },
    { name: 'launcher-setup', testMatch: 'launcher/launcher.setup.ts', teardown: 'launcher-teardown' },
    { name: 'launcher-teardown', testMatch: 'launcher/launcher.teardown.ts' },
    { name: 'launcher', testMatch: 'launcher/**/*.spec.ts', dependencies: ['launcher-setup'] },
    // The atlas of a linux-arm64 vault in a Docker container (linux/env.ts).
    { name: 'linux-setup', testMatch: 'linux/linux.setup.ts', teardown: 'linux-teardown' },
    { name: 'linux-teardown', testMatch: 'linux/linux.teardown.ts' },
    { name: 'linux', testMatch: 'linux/**/*.spec.ts', dependencies: ['linux-setup'], use: { proxy: { server: proxyServer } } },
  ],
});
