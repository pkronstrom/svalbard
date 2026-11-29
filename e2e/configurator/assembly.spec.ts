import { test, expect } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { configuratorSocket, openIn } from '../support/handoff';
import { svalbard, svalbardEnv } from '../support/env';

test('the configurator opens through the launcher handoff', async ({ page }) => {
  execFileSync(svalbard, ['launch', '--no-open'], { env: svalbardEnv() });
  await openIn(page, configuratorSocket());
  await expect(page).toHaveTitle(/Assembly Room/);
});
