// Starts the configurator suite from nothing: no server, no drafts, no
// vaults from an earlier run.
import { test as setup } from '@playwright/test';
import fs from 'node:fs';
import { configuratorSocket, request, running } from '../support/handoff';
import { configuratorHome, workVaults } from '../support/env';

setup('reset the configurator', async () => {
  if (await running(configuratorSocket())) {
    await request(configuratorSocket(), 'stop');
  }
  for (const dir of [configuratorHome, workVaults]) {
    fs.rmSync(dir, { recursive: true, force: true });
    fs.mkdirSync(dir, { recursive: true });
  }
});
