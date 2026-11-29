import { test as teardown } from '@playwright/test';
import fs from 'node:fs';
import { desktopSocket, request, running } from '../support/handoff';
import { fixtureVault } from '../support/env';

teardown('stop the fixture atlas', async () => {
  if (fs.existsSync(fixtureVault) && (await running(desktopSocket(fixtureVault)))) {
    await request(desktopSocket(fixtureVault), 'stop');
  }
});
