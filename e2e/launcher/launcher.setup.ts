// Makes sure the fixture vault is applied. It is kept between runs, so only
// the first run downloads its items (about 10 MB; kiwix-serve comes from the
// shared test vault through SVALBARD_CACHE_DIRS).
import { test as setup } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { desktopSocket, request, running } from '../support/handoff';
import { fixtureItems, fixtureVault, hostPlatform, launcherHome, svalbard, svalbardEnv } from '../support/env';

setup('apply the fixture vault', async () => {
  setup.setTimeout(10 * 60_000);
  fs.mkdirSync(launcherHome, { recursive: true });
  if (fs.existsSync(fixtureVault) && (await running(desktopSocket(fixtureVault)))) {
    await request(desktopSocket(fixtureVault), 'stop');
  }
  const run = (args: string[]) => execFileSync(svalbard, args, { env: svalbardEnv({ HOME: launcherHome }), stdio: 'inherit' });
  if (!fs.existsSync(path.join(fixtureVault, 'manifest.yaml'))) {
    run(['init', fixtureVault, '--add', fixtureItems.join(','), '--platform', hostPlatform()]);
  }
  // A no-op once complete; it also installs a rebuilt drive runtime.
  run(['apply', '--vault', fixtureVault]);
});
