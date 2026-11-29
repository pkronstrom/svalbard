// Starts the configurator suite from nothing: no server, no drafts, no
// vaults from an earlier run.
import { test as setup } from '@playwright/test';
import fs from 'node:fs';
import { stopServer } from './helpers';
import { configuratorHome, workVaults } from '../support/env';

setup('reset the configurator', async () => {
  // svalbard launch stop waits until the server lets go of its lock, so
  // the first launch never joins a server still shutting down.
  stopServer();
  for (const dir of [configuratorHome, workVaults]) {
    fs.rmSync(dir, { recursive: true, force: true });
    fs.mkdirSync(dir, { recursive: true });
  }
});
