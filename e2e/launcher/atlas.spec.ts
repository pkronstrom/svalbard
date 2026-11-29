import { test, expect } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import path from 'node:path';
import { desktopSocket, openIn } from '../support/handoff';
import { fixtureVault, launcherEnv } from '../support/env';

test('the atlas opens through the launcher handoff', async ({ page }) => {
  execFileSync(path.join(fixtureVault, 'run'), ['launch', '--no-open'], { env: launcherEnv() });
  await openIn(page, desktopSocket(fixtureVault));
  await expect(page).toHaveTitle(/Svalbard/);
});
