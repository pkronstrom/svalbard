// Preparing the drive for removal and closing the dashboard from the Service
// Register: services stop, the server and its control socket go away, and
// the next launch starts a fresh one.
import { execFileSync } from 'node:child_process';
import path from 'node:path';
import { running } from '../support/handoff';
import { fixtureVault, launcherEnv } from '../support/env';
import { expect, launch, open, registry, runningRecord, socket, stopAll, test } from './atlas';

test('prepare for removal, then close the dashboard', async ({ page }) => {
  await stopAll(launch());
  const url = await open(page, '#resource/library/wikiciv');
  await expect(page.locator('#archive-text').getByRole('heading', { name: 'Main Page' })).toBeVisible({ timeout: 30_000 });
  const kiwix = (await runningRecord(url, 'Kiwix'))!.endpoints![0];

  await page.goto(url + '#services');
  const register = page.getByRole('region', { name: 'Services' });
  await expect(register.getByRole('status').first()).toHaveText('1 running service');
  page.once('dialog', (dialog) => {
    expect(dialog.message()).toContain('Prepare the drive and stop the managed services');
    dialog.accept();
  });
  await register.getByRole('button', { name: 'Prepare for removal' }).click();

  // Services stopped, launches paused, and the dashboard can be closed.
  const feedback = page.locator('#service-feedback');
  const close = feedback.getByRole('button', { name: 'Close dashboard' });
  await expect(close).toBeVisible({ timeout: 30_000 });
  await expect(register.getByRole('status').first()).toHaveText('Preparing for removal · new launches paused');
  await expect(register.getByRole('button', { name: 'Resume launches' })).toBeVisible();
  expect((await registry(url)).draining).toBe(true);
  await expect(fetch(kiwix)).rejects.toThrow();

  await close.click();
  await expect(feedback).toContainText('Dashboard closed.');
  await expect.poll(() => running(socket()), { timeout: 15_000 }).toBe(false);
  await expect(fetch(url)).rejects.toThrow();
  // The open tab says it lost the dashboard.
  await expect(page.locator('#connection')).toHaveText('Disconnected');
  const status = execFileSync(path.join(fixtureVault, 'run'), ['launch', 'status'], { env: launcherEnv(), encoding: 'utf8' });
  expect(status).toContain('No managed dashboard is running for this vault.');

  // The next launch starts a new server, not draining.
  const next = launch();
  expect((await registry(next)).draining).toBe(false);
});
