// Configuring a new vault from scratch: a target, an edition cut down to a
// few small items, Create, Download; then the vault found again in a fresh
// tab. Each step checks what the page shows and what is on disk.
import { test, expect, type Page } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import { workVaults, hostPlatform } from '../support/env';
import {
  serverThroughProxy, readManifest, installedIDs, entryOf, onDisk, openSession, nav, footer,
  itemBox, row, tick, reviewFigure, finished, megabytes, tilde, escapeRe,
} from './helpers';

const root = path.join(workVaults, 'new');
// What is chosen, and kiwix-serve, which the ZIM needs.
const items = ['devdocs-jq', 'jq', 'kiwix-serve', 'who-basic-emergency-care'];

test.describe.serial('a new vault from scratch', () => {
  serverThroughProxy(5);

  test('is configured, created and downloaded', async ({ page }) => {
    await openSession(page);
    await page.getByRole('button', { name: 'Create a new vault' }).click();

    // Target: a typed folder, for this computer only.
    await expect(page.getByRole('heading', { level: 1, name: 'Select a target' })).toBeVisible();
    await page.getByLabel('Or a folder on this computer').fill(root);
    await page.getByRole('button', { name: 'Use this path' }).click();
    await expect(page.getByText('Chosen: ' + root)).toBeVisible();
    const host = page.locator('.platform-choice label', { hasText: 'this computer' }).getByRole('checkbox');
    await expect(host).toBeChecked();
    await expect(host).toBeDisabled(); // a vault runs on at least one computer
    await footer(page).getByRole('link', { name: 'Continue' }).click();

    // Edition: the smallest, cut down to nothing.
    await expect(page.getByRole('heading', { level: 1, name: 'Choose an edition' })).toBeVisible();
    await page.getByRole('button', { name: 'Choose Essentials' }).click();
    await expect(page.locator('.editions li.chosen')).toContainText('Essentials');
    await footer(page).getByRole('link', { name: 'Customize contents' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Recipes' })).toBeVisible();
    await clearSelection(page);
    await expect(footer(page)).toContainText('0 recipes');

    // Three small items; the ZIM brings kiwix-serve along.
    await page.getByRole('button', { name: 'All', exact: true }).click();
    await tick(page, 'devdocs-jq');
    await expect(page.locator('#banner')).toContainText('Also added: kiwix-serve');
    await tick(page, 'jq');
    await tick(page, 'who-basic-emergency-care');
    await page.getByRole('searchbox', { name: 'Search recipes' }).fill('kiwix-serve');
    await expect(row(page, 'kiwix-serve').locator('.state')).toHaveText(/Added for others/);
    await expect(footer(page)).toContainText('4 recipes');

    // Review: exactly these four, and small.
    await footer(page).getByRole('link', { name: 'Review' }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Review the new vault' })).toBeVisible();
    const add = page.locator('.plan-section.add');
    await expect(add.locator('h2')).toContainText('4 items');
    for (const name of ['devdocs-jq', 'jq', 'WHO Basic Emergency Care', 'kiwix-serve · for devdocs-jq']) await expect(add).toContainText(name);
    expect(await reviewFigure(page, 'Download')).toBeLessThan(50);
    expect(fs.existsSync(root), 'nothing is written before Create').toBe(false);

    // Create writes the vault and its selection, and downloads nothing.
    await page.getByRole('button', { name: 'Create vault' }).click();
    await expect(page.locator('#banner')).toContainText('The vault is created at ' + root);
    expect(readManifest(root).items).toEqual(items);
    expect(readManifest(root).platforms).toEqual([hostPlatform()]);
    expect(installedIDs(root)).toEqual([]);

    // Download: the button names the size; the job ends with the checks.
    const download = footer(page).getByRole('button', { name: /^Download 4 items/ });
    expect(megabytes(await download.innerText())).toBeLessThan(50);
    await download.click();
    await finished(page);

    expect(installedIDs(root)).toEqual(items);
    onDisk(root);
    expect(entryOf(root, 'devdocs-jq').relative_path).toMatch(/^zim\/.+\.zim$/);
    expect(entryOf(root, 'who-basic-emergency-care').relative_path).toMatch(/^books\/.+\.pdf$/);
    expect(entryOf(root, 'jq').relative_path).toBe(`bin/${hostPlatform()}/jq`);
    expect(fs.existsSync(path.join(root, 'data', 'search.db')), 'the keyword index is built by default').toBe(true);
  });

  test('is found again in a fresh tab, with what it holds', async ({ page }) => {
    await openSession(page);
    const entry = page.getByRole('button', { name: new RegExp(escapeRe(tilde(root))) });
    await expect(entry).toContainText(/4 items · takes \d+ MB/);
    await entry.click();
    await expect(page.getByRole('heading', { level: 1, name: 'new' })).toBeVisible();
    await expect(page.locator('.facts')).toContainText('4 installed items');
    await expect(page.locator('.facts')).toContainText('Keyword search · ');
    await expect(footer(page)).toContainText('no changes staged');
    // Reloaded, the overview has no welcome page before it and still shows.
    await page.reload();
    await expect(page.getByRole('heading', { level: 1, name: 'new' })).toBeVisible();
    await expect(page.locator('.facts')).toContainText('Svalbard');

    await nav(page, 'Recipes');
    await page.getByRole('button', { name: 'On the drive' }).click();
    await expect(page.locator('li.recipe')).toHaveCount(items.length);
    for (const id of items) {
      await expect(itemBox(page, id)).toBeChecked();
      await expect(row(page, id).locator('.state')).toHaveText('Installed');
    }
  });
});

// clearSelection unticks everything the edition brought, a pack at a time,
// showing only the staged changes so each pack's box covers just those.
async function clearSelection(page: Page) {
  await page.getByRole('button', { name: 'Changes' }).click();
  const ticked = page.locator('.pack-band input[type=checkbox]:checked');
  for (let n = await ticked.count(); n > 0; n = await ticked.count()) {
    await ticked.first().click();
    await expect.poll(() => ticked.count()).toBeLessThan(n);
  }
  await expect(page.getByText('No changes staged.')).toBeVisible();
  // Essentials holds toybox, which has only Linux builds: on a Mac it is
  // selected but Not for these computers, no change, so the Changes view
  // leaves it.
  if (!(await footer(page).textContent())?.includes('0 recipes')) {
    await page.getByRole('button', { name: 'All', exact: true }).click();
    await tick(page, 'toybox', false);
    await page.getByRole('searchbox', { name: 'Search recipes' }).fill('');
  }
}
