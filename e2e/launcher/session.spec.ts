// One atlas per vault: reopening a closed tab, a second launch and a replayed
// handoff all meet the same server, and a handoff works only once.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fixtureVault, scratch } from '../support/env';
import { control, expect, external, launch, open, runningRecord, socket, stopAll, stopAtlas, test } from './atlas';

test.afterAll(async () => {
  await stopAll(launch());
});

test('closing the tab and launching again reuses the server and its readers', async ({ browser }) => {
  await stopAll(launch());
  const first = await browser.newContext();
  const firstElsewhere = external(first);
  const tab = await first.newPage();
  const url = await open(tab, '#resource/library/wikiciv');
  await expect(tab.locator('#archive-text').getByRole('heading', { name: 'Main Page' })).toBeVisible({ timeout: 30_000 });
  await first.close();

  // A new browser session, as after closing the last tab.
  const second = await browser.newContext();
  const secondElsewhere = external(second);
  const again = await second.newPage();
  expect(await open(again)).toBe(url);
  // The reader kept running while no tab was open.
  await expect(again.getByRole('button', { name: 'Service activity, 1 running service' })).toBeVisible();
  expect(await runningRecord(url, 'Kiwix')).toMatchObject({ resources: [expect.stringMatching(/^Wikiciv/)] });
  await second.close();
  expect([...firstElsewhere, ...secondElsewhere]).toEqual([]);
});

test('a second launch reuses the running instance', async () => {
  const url = launch();
  expect(launch()).toBe(url);
  expect((await control(socket(), 'status')).URL).toBe(url);
});

test('a used handoff is refused', async ({ page }, testInfo) => {
  launch();
  const reply = await control(socket(), 'open');
  // Keep the handoff page: redeeming it deletes the file.
  const copy = testInfo.outputPath('used-handoff.html');
  fs.copyFileSync(reply.File, copy);
  await page.goto('file://' + reply.File);
  await page.waitForURL(reply.URL);
  await expect(page).toHaveTitle('Svalbard Drive');
  expect(fs.existsSync(reply.File)).toBe(false);

  await page.goto('file://' + copy);
  await page.waitForURL(reply.URL + 'browser-launch');
  await expect(page.locator('body')).toHaveText('This launch has expired. Open the launcher again.');
});

test('a handoff not redeemed within a minute is refused', async ({ page }, testInfo) => {
  test.slow();
  launch();
  const reply = await control(socket(), 'open');
  const copy = testInfo.outputPath('stale-handoff.html');
  fs.copyFileSync(reply.File, copy);
  // The grant lives one minute (lib/launcher/session.go); its file goes with it.
  await expect.poll(() => fs.existsSync(reply.File), { timeout: 75_000, intervals: [5_000] }).toBe(false);
  await page.goto('file://' + copy);
  await page.waitForURL(reply.URL + 'browser-launch');
  await expect(page.locator('body')).toHaveText('This launch has expired. Open the launcher again.');
});

test.describe('two vaults at once', () => {
  const second = path.join(scratch, 'second-vault');
  test.beforeAll(async () => {
    await stopAtlas(second).catch(() => {});
    fs.rmSync(second, { recursive: true, force: true });
    execFileSync('cp', ['-c', '-R', fixtureVault, second]);
  });
  test.afterAll(async () => {
    await stopAtlas(second);
    fs.rmSync(second, { recursive: true, force: true });
  });

  test('each vault has its own atlas, and stopping one leaves the other', async ({ page }) => {
    const first = launch();
    const other = launch({}, second);
    expect(other).not.toBe(first);
    const drive = async (url: string) => ((await (await fetch(url + 'api/inventory')).json()) as { drive: string }).drive;
    expect(await drive(first)).toBe('fixture-vault');
    expect(await drive(other)).toBe('second-vault');

    await stopAtlas(second);
    await expect(fetch(other)).rejects.toThrow();
    expect(await drive(first)).toBe('fixture-vault');
    expect((await control(socket(), 'status')).URL).toBe(first);
    // The remaining one still opens in a browser.
    expect(await open(page)).toBe(first);
  });
});
