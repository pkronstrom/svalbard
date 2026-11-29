import { test as teardown } from '@playwright/test';
import fs from 'node:fs';
import { desktopSocket, request, running } from '../support/handoff';
import { fixtureVault } from '../support/env';
import { detachStick, stickVault } from './stick';

teardown('stop the fixture atlas', async () => {
  if (fs.existsSync(fixtureVault) && (await running(desktopSocket(fixtureVault)))) {
    await request(desktopSocket(fixtureVault), 'stop');
  }
});

// The stick spec detaches its image; this catches a run that stopped first.
teardown('detach the test stick', async () => {
  if (fs.existsSync(stickVault) && (await running(desktopSocket(stickVault)))) {
    await request(desktopSocket(stickVault), 'stop');
  }
  detachStick();
});
