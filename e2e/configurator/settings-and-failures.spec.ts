// The rest of the page on a vault of its own: reading an item, the search
// index, importing a file, the computers a vault runs on and the atlas
// action, both screen widths, and the failures a person can run into.
import { test, expect } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { scratch, hostPlatform } from '../support/env';
import {
  serverThroughProxy, cliVault, readManifest, installedIDs, holdLock, stopServer, startServer,
  openSession, openVault, nav, footer, itemBox, row, fact, tick, finished,
} from './helpers';

let root = '';

test.describe.serial('a vault\'s settings, and failures', () => {
  const server = serverThroughProxy(12);
  const proxy = server.proxy;

  test.beforeAll(async () => {
    // jq is its only program, so a change of computers fetches only jq.
    root = await cliVault('settings', ['jq', 'who-basic-emergency-care'], server.env());
    expect(installedIDs(root)).toEqual(['jq', 'who-basic-emergency-care']);
  });

  test('shows what an item is', async ({ page }) => {
    await openVault(page, root);
    await nav(page, 'Recipes');
    const search = page.getByRole('searchbox', { name: 'Search recipes' });

    await search.fill('who-basic-emergency-care');
    await row(page, 'who-basic-emergency-care').getByRole('button', { expanded: false }).click();
    const who = row(page, 'who-basic-emergency-care');
    await expect(who).toContainText('open-access triage and emergency care');
    await expect(fact(who, 'Kind')).toHaveText('Book or document · pdf');
    await expect(fact(who, 'License')).toHaveText('CC-BY-NC-SA-3.0-IGO');
    await expect(fact(who, 'Size')).toHaveText('4 MB');
    await expect(fact(who, 'In editions')).toContainText('Essentials');

    // A ZIM names the server it needs.
    await search.fill('wikiciv');
    await row(page, 'wikiciv').getByRole('button', { expanded: false }).click();
    await expect(fact(row(page, 'wikiciv'), 'Needs')).toContainText('kiwix-serve');
  });

  test('shows a picture with an item', async ({ page }) => {
    // The kind's engraving at once, or the recipe's own preview once the
    // server has fetched it; either is a loaded image.
    await openVault(page, root);
    await nav(page, 'Recipes');
    await page.getByRole('searchbox', { name: 'Search recipes' }).fill('wikiciv');
    await row(page, 'wikiciv').getByRole('button', { expanded: false }).click();
    const picture = row(page, 'wikiciv').locator('.recipe-details img.preview');
    await expect(picture).toBeVisible();
    await expect.poll(() => picture.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth)).toBeGreaterThan(0);
    await expect(picture).toHaveAttribute('src', /^\/atlas\/engraving-.+\.webp$|^blob:/);
  });

  test('chooses meaning search, which brings its model, and rebuilds the index', async ({ page }) => {
    await openVault(page, root);
    await nav(page, 'Search');
    const meaning = page.getByRole('checkbox', { name: /^Meaning search/ });
    await expect(meaning).not.toBeChecked();
    await expect(page.getByText('Also finds related articles')).toBeVisible();
    // The model and the sources stay folded until asked for.
    await expect(page.getByLabel('Embedding model')).toBeHidden();

    await meaning.check();
    await expect(page.getByText(/passages to embed/)).toBeVisible();
    await footer(page).getByRole('link', { name: 'Review and download' }).click();
    await expect(page.locator('.plan-section.add')).toContainText('embeddinggemma-2');
    await expect(page.locator('.plan-section.add')).toContainText('for meaning search');
    await expect(page.locator('.plan-section.indexing')).toContainText('Meaning search');

    // Unticking takes the model away again, and nothing was written.
    await page.locator('.plan-section.indexing').getByRole('checkbox', { name: /^Meaning search/ }).uncheck();
    await expect(page.locator('.plan-section.add')).toHaveCount(0);
    expect(readManifest(root).items).not.toContain('embeddinggemma-2');

    const db = path.join(root, 'data', 'search.db');
    const before = fs.statSync(db).mtimeMs;
    await nav(page, 'Configuration');
    await page.getByRole('button', { name: 'Rebuild now' }).click();
    await expect(page.getByRole('heading', { level: 1, name: /Rebuilding the search index|Search index rebuilt|Archive ready/ })).toBeVisible();
    await expect(page.getByRole('heading', { level: 1, name: /Search index rebuilt|Archive ready/ })).toBeVisible({ timeout: 120_000 });
    expect(fs.statSync(db).mtimeMs).toBeGreaterThan(before);
  });

  test('copies a file from this computer onto the vault', async ({ page }) => {
    // Typed path: "Choose a file…" opens the desktop's own dialog
    // (osascript), which a test cannot answer.
    const source = path.join(scratch, 'import', 'field-notes.txt');
    fs.mkdirSync(path.dirname(source), { recursive: true });
    fs.writeFileSync(source, 'Field notes: the spring above the hut is safe to drink after boiling.\n');

    await openVault(page, root);
    await nav(page, 'Custom content');
    await expect(page.getByText('No custom content yet.')).toBeVisible();
    await page.getByRole('button', { name: 'Add a file' }).click();
    const dialog = page.getByRole('dialog', { name: 'Add a file' });
    await dialog.getByLabel('Or type its full path').fill(path.join(scratch, 'import', 'missing.txt'));
    await dialog.getByRole('button', { name: 'Copy onto the vault' }).click();
    await expect(dialog.getByRole('alert')).toContainText('there is no file at');
    await dialog.getByLabel('Or type its full path').fill(source);
    await dialog.getByRole('button', { name: 'Copy onto the vault' }).click();
    await expect(page.getByRole('heading', { level: 1, name: /File added|Archive ready/ })).toBeVisible({ timeout: 120_000 });

    expect(readManifest(root).items).toContain('local:field-notes');
    expect(fs.readFileSync(path.join(root, 'library', 'field-notes.txt'), 'utf8')).toContain('spring above the hut');
    await nav(page, 'Custom content');
    await expect(row(page, 'local:field-notes', 'field-notes')).toContainText('On the drive');
  });

  test('adds another computer to the vault and takes it away again', async ({ page }) => {
    const other = hostPlatform() === 'linux-x86_64' ? 'linux-arm64' : 'linux-x86_64';
    const label = other === 'linux-x86_64' ? 'Linux, x86-64' : 'Linux, ARM';
    await openVault(page, root);
    await nav(page, 'Configuration');
    const apply = page.getByRole('button', { name: 'Apply now' });
    await expect(apply).toBeDisabled();
    await page.getByRole('checkbox', { name: label }).check();
    // jq is the only program on the vault, so only it is fetched again.
    await expect(page.getByText(/downloads jq again \(about \d+ MB\)/)).toBeVisible();
    await apply.click();
    await expect(page.getByRole('heading', { level: 1, name: /Computers changed|Archive ready/ })).toBeVisible({ timeout: 120_000 });
    expect(readManifest(root).platforms).toEqual([hostPlatform(), other]);
    expect(fs.existsSync(path.join(root, 'bin', other, 'jq'))).toBe(true);

    await nav(page, 'Configuration');
    await page.getByRole('checkbox', { name: label }).uncheck();
    await page.getByRole('button', { name: 'Apply now' }).click();
    await expect(page.getByRole('heading', { level: 1, name: /Computers changed|Archive ready/ })).toBeVisible({ timeout: 120_000 });
    expect(readManifest(root).platforms).toEqual([hostPlatform()]);
    expect(fs.existsSync(path.join(root, 'bin', other, 'jq')), "the removed computer's jq goes").toBe(false);
    expect(fs.existsSync(path.join(root, 'bin', hostPlatform(), 'jq'))).toBe(true);
  });

  test('leaves nothing of a computer taken away', async () => {
    const other = hostPlatform() === 'linux-x86_64' ? 'linux-arm64' : 'linux-x86_64';
    expect(fs.readdirSync(path.join(root, 'bin', other))).toEqual([]);
  });

  test('offers no atlas on a vault without one', async ({ page }) => {
    // The action is offered only with web-launcher on the drive;
    // vault-edges.spec.ts opens one.
    await openVault(page, root);
    await expect(page.getByRole('link', { name: 'Configuration' }).first()).toBeVisible();
    await expect(page.getByRole('button', { name: "Open the vault's atlas" })).toHaveCount(0);
  });

  test('lays out the workbench at desktop and phone widths', async ({ page }, testInfo) => {
    await openVault(page, root);
    await nav(page, 'Recipes');
    await page.getByRole('button', { name: 'On the drive' }).click();
    await testInfo.attach('recipes-1440', { body: await page.screenshot({ fullPage: true }), contentType: 'image/png' });
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(page.getByRole('button', { name: "Show the vault's pages" })).toBeVisible();
    await testInfo.attach('recipes-390', { body: await page.screenshot({ fullPage: true }), contentType: 'image/png' });
  });

  test('refuses a change made against an older revision in another tab', async ({ page, context }) => {
    await openVault(page, root);
    await nav(page, 'Recipes');
    const other = await context.newPage();
    await openVault(other, root);
    await nav(other, 'Recipes');

    await tick(other, 'devdocs-bash');
    // This tab still holds the revision before that change.
    await page.getByRole('searchbox', { name: 'Search recipes' }).fill('devdocs-lua');
    await itemBox(page, 'devdocs-lua').click();
    await expect(page.locator('#banner')).toContainText('the selection changed in another tab; it has been refreshed');
    await expect(itemBox(page, 'devdocs-lua')).not.toBeChecked();
    await page.getByRole('searchbox', { name: 'Search recipes' }).fill('devdocs-bash');
    await expect(itemBox(page, 'devdocs-bash')).toBeChecked();
    await other.close();
  });

  test('refuses to write while another process holds the vault', async ({ page }) => {
    const release = await holdLock(root);
    try {
      await openVault(page, root);
      // devdocs-bash (with kiwix-serve for it) is staged from the last step.
      await footer(page).getByRole('link', { name: 'See the list' }).click();
      await page.getByRole('button', { name: 'Synchronize vault' }).click();
      await expect(page.getByRole('alert')).toContainText('another Svalbard window is changing this vault');
      expect(readManifest(root).items, 'nothing was saved').not.toContain('devdocs-bash');

      await nav(page, 'Configuration');
      await page.getByRole('button', { name: 'Rebuild now' }).click();
      await expect(page.getByText('another Svalbard window is changing this vault')).toBeVisible();
    } finally {
      await release();
    }
  });

  test('stops a running download, and carries on later', async ({ page, context }) => {
    proxy.rate = 64 * 1024;
    try {
      await openVault(page, root);
      await page.getByRole('button', { name: /^Download 2 items/ }).click();
      await expect(page.getByRole('heading', { level: 1, name: 'Downloading' })).toBeVisible();
      const bash = page.locator('li.download', { hasText: 'devdocs-bash' });
      await expect(bash.locator('.state-word')).toHaveText('Downloading', { timeout: 30_000 });
      await expect(page.getByRole('progressbar', { name: 'All downloads' })).toBeVisible();

      // Another tab is told this window is already changing the vault.
      const other = await context.newPage();
      await openVault(other, root);
      await nav(other, 'Configuration');
      await other.getByRole('button', { name: 'Rebuild now' }).click();
      await expect(other.getByRole('alert')).toContainText('a job is running here; wait for it or cancel it');
      await other.close();

      // Closing the Assembly Room says the download would stop, and waits.
      await page.locator('.spine').getByRole('button', { name: 'Close the Assembly Room' }).click();
      await expect(page.getByRole('alert')).toContainText('Work is still running');
      await expect(page.getByRole('button', { name: 'Close anyway' })).toBeVisible();

      await page.getByRole('button', { name: 'Stop' }).click();
      await expect(page.getByRole('heading', { level: 1, name: 'Stopped' })).toBeVisible();
    } finally {
      proxy.rate = 0;
    }
    expect(readManifest(root).items, 'the selection was saved before the download').toContain('devdocs-bash');
    expect(installedIDs(root)).not.toContain('devdocs-bash');

    await page.getByRole('button', { name: 'Continue downloading' }).click();
    await finished(page);
    expect(installedIDs(root)).toContain('devdocs-bash');
  });

  test('a page opened without the launch handoff says the session ended', async ({ page, browser }) => {
    // Such as the address pasted into another browser: it has no key.
    await openSession(page);
    const stranger = await browser.newContext();
    const tab = await stranger.newPage();
    await tab.goto(new URL(page.url()).origin + '/');
    await expect(tab.getByRole('heading', { level: 1, name: 'This session has ended' })).toBeVisible();
    await expect(tab.getByText('Run svalbard launch in a terminal to open the Assembly Room again.')).toBeVisible();
    // Laid out across the window, not in the spine's column.
    expect((await tab.locator('main').boundingBox())!.width).toBeGreaterThan(600);
    await stranger.close();
  });

  test('a tab whose server stopped or restarted says the session ended', async ({ page, context }) => {
    await openVault(page, root);
    await nav(page, 'Configuration');
    stopServer();
    await page.getByRole('button', { name: 'Rebuild now' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'This session has ended' })).toBeVisible();
    await expect(page.getByText('Run svalbard launch in a terminal')).toBeVisible();

    // A restarted server listens on another port, so a tab from before it
    // cannot come back either.
    startServer(server.env());
    const before = await context.newPage();
    await openVault(before, root);
    stopServer();
    startServer(server.env());
    await nav(before, 'Configuration');
    await before.getByRole('button', { name: 'Rebuild now' }).click();
    await expect(before.getByRole('heading', { level: 1, name: 'This session has ended' })).toBeVisible();
  });
});
