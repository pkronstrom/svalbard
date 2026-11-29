import { test as teardown } from '@playwright/test';
import { configuratorSocket, request, running } from '../support/handoff';

teardown('stop the configurator', async () => {
  if (await running(configuratorSocket())) {
    await request(configuratorSocket(), 'stop');
  }
});
