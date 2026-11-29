import { test as teardown } from '@playwright/test';
import { stopServer } from './helpers';

teardown('stop the configurator', async () => {
  stopServer();
});
