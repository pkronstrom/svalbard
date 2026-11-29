import { test as teardown } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { stopAtlas } from './atlas';
import { container } from './env';

// The atlas stops first, as `./run launch stop` would, so it closes the
// vault's search index; then the container goes.
teardown('remove the Linux container', async () => {
  try {
    await stopAtlas();
  } finally {
    execFileSync('docker', ['rm', '--force', container], { stdio: 'ignore' });
  }
});
