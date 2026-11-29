// The edges of a vault's life: a vault replaced at its path while a job
// writes to it, a vault whose manifest cannot be read, and the stick's own
// atlas opened from the page.
import { test, expect } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { configuratorHome, scratch } from '../support/env';
import { desktopSocket, request, running } from '../support/handoff';
import {
  serverThroughProxy, cliVault, files, readManifest, installedIDs, openSession, openVault, nav, footer, tick, finished, tilde, escapeRe,
} from './helpers';

// The page opens the atlas in "the browser": a script that writes down
// what it was asked to open, which the test then opens itself.
const browserDir = path.join(scratch, 'browser');
const opener = path.join(browserDir, 'open.sh');
const opened = path.join(browserDir, 'opened.txt');
fs.mkdirSync(browserDir, { recursive: true });
fs.writeFileSync(opener, `#!/bin/sh\necho "$1" >> '${opened}'\n`, { mode: 0o755 });

let root = '';
// What the job wrote at the vault's path after the vault was replaced.
let landed: string[] = [];
// Vaults whose manifest cannot be read: one opened before, one detected on
// a drive (the home folder's svalbard, as the server's HOME is the suite's).
let broken = '';
const detected = path.join(configuratorHome, 'svalbard');

test.describe.serial('the edges of a vault', () => {
  const server = serverThroughProxy(5, { BROWSER: opener });
  const proxy = server.proxy;

  test.beforeAll(async () => {
    root = await cliVault('edges', ['who-basic-emergency-care'], server.env());
  });

  // A vault in the home folder would show in every later spec.
  test.afterAll(() => fs.rmSync(detected, { recursive: true, force: true }));

  test('stops a job when another vault appears at its path, and keeps what was staged', async ({ page, context }) => {
    const moved = root + '-unplugged';
    await openVault(page, root);
    await nav(page, 'Recipes');
    await tick(page, 'devdocs-bash'); // with kiwix-serve, from the cache
    await nav(page, 'Overview');
    proxy.rate = 32 * 1024;
    try {
      await footer(page).getByRole('button', { name: /^Download 2 items/ }).click();
      const bash = page.locator('li.download', { hasText: 'devdocs-bash' });
      await expect(bash.locator('.state-word')).toHaveText('Downloading', { timeout: 30_000 });
      // The stick is pulled and another disk mounts at the same path.
      fs.renameSync(root, moved);
      fs.mkdirSync(root);
      await expect(page.getByRole('heading', { level: 1, name: 'Stopped with an error' })).toBeVisible();
      await expect(page.locator('.page-head p')).toHaveText("the vault's disk was removed or replaced; the job stopped");
      await expect(page.getByRole('alert')).toContainText('The drive was removed or replaced, so the work stopped. Your staged changes are kept.');
    } finally {
      proxy.rate = 0;
    }

    // Writers create folders by path, so a write in progress may land on
    // the new disk (the design's known limit): a partial download and its
    // record. The next test checks for anything more.
    landed = files(root);
    await test.info().attach('written-after-the-swap', { body: landed.join('\n') || '(nothing)', contentType: 'text/plain' });
    expect(landed.filter((f) => !inProgress(f) && f !== 'manifest.yaml')).toEqual([]);

    // The server is still up, and the vault's own draft is back with it.
    const later = await context.newPage();
    await openSession(later);
    fs.rmSync(root, { recursive: true, force: true });
    fs.renameSync(moved, root);
    await openVault(later, root);
    await expect(footer(later)).toContainText('2 changes staged');
    await footer(later).getByRole('button', { name: /^Download 2 items/ }).click();
    await finished(later);
    expect(installedIDs(root)).toEqual(['devdocs-bash', 'kiwix-serve', 'who-basic-emergency-care']);
  });

  test('writes nothing but the write in progress onto the disk that replaced the vault', () => {
    expect(landed.filter((f) => !inProgress(f))).toEqual([]);
  });

  test('names the error of a vault whose manifest cannot be read, and opens the others', async ({ page }) => {
    broken = await cliVault('broken', ['who-basic-emergency-care'], server.env());
    await openVault(page, broken);
    fs.writeFileSync(path.join(broken, 'manifest.yaml'), 'version: [2\n');
    fs.mkdirSync(detected, { recursive: true });
    fs.writeFileSync(path.join(detected, 'manifest.yaml'), 'vault: {name: [\n');

    await page.getByRole('link', { name: 'All vaults' }).click();
    await page.getByRole('link', { name: 'Open existing vault' }).click();
    const row = page.getByRole('button', { name: new RegExp(escapeRe(detected)) });
    await expect(row).toBeDisabled();
    await expect(row).toContainText(/Cannot read: .*yaml/);

    // Opening it by its folder says why; a sound vault still opens.
    await page.getByLabel('Or open a vault folder').fill(detected);
    await page.getByRole('button', { name: 'Open', exact: true }).click();
    await expect(page.getByRole('alert')).toContainText(/yaml/);
    await openVault(page, root);
    await expect(page.locator('.facts')).toContainText('3 installed items');
  });

  test('names that error on the welcome page, and for a vault opened before', async ({ page }) => {
    await openSession(page);
    // Vaults that cannot be opened come last, some behind "Show all".
    const all = page.locator('#vaults-head + ul').getByRole('button', { name: /^Show all/ });
    if (await all.count()) await all.click();
    for (const dir of [broken, detected]) {
      const row = page.getByRole('button', { name: new RegExp(escapeRe(tilde(dir))) });
      await expect(row).toBeDisabled();
      await expect(row).toContainText(/yaml/);
    }
    await page.getByRole('link', { name: 'Open existing vault' }).click();
    await page.getByLabel('Or open a vault folder').fill(broken);
    await page.getByRole('button', { name: 'Open', exact: true }).click();
    await expect(page.getByRole('alert')).toContainText(/yaml/);
  });

  test('opens the stick\'s atlas from the page', async ({ page }) => {
    const stick = await cliVault('atlas', ['web-launcher'], server.env());
    fs.rmSync(opened, { force: true });
    await openVault(page, stick);
    try {
      await page.getByRole('button', { name: "Open the vault's atlas" }).click();
      await expect(page.locator('#banner')).toContainText("The vault's atlas is opening in a new browser tab.");
      await expect.poll(() => fs.existsSync(opened) && fs.readFileSync(opened, 'utf8').trim(), { timeout: 30_000 }).toBeTruthy();
      const handoff = fs.readFileSync(opened, 'utf8').trim().split('\n').pop()!;
      await page.goto('file://' + handoff);
      await expect(page).toHaveTitle(/Svalbard/);
      expect(new URL(page.url()).hostname).toBe('127.0.0.1');
    } finally {
      if (await running(desktopSocket(stick))) await request(desktopSocket(stick), 'stop');
    }
  });
});

// inProgress is a download's partial file or its record.
const inProgress = (f: string) => /\.part$|\.download\.json$/.test(f);
