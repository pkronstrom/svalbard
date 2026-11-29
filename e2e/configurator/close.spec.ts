// Closing the Assembly Room from its page: the server stops, and the tab
// says so. (A running download is warned about first; see
// settings-and-failures.spec.ts.)
import { test, expect } from '@playwright/test';
import { configuratorSocket, running } from '../support/handoff';
import { openSession, serverThroughProxy } from './helpers';

test.describe.serial('closing the Assembly Room', () => {
  serverThroughProxy(1);

  test('Close in the page stops the server', async ({ page }) => {
    await openSession(page);
    expect(await running(configuratorSocket())).toBe(true);
    await page.locator('.cover-foot').getByRole('button', { name: 'Close the Assembly Room' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'The Assembly Room is closed' })).toBeVisible();
    await expect.poll(() => running(configuratorSocket()), { timeout: 10_000 }).toBe(false);
  });
});
