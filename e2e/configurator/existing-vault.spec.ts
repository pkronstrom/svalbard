// Maintaining an existing vault, one made with the CLI before the page saw
// it: open it from its folder, then update an installed recipe, add one and
// remove one. Each is its own job, checked on disk once it has finished.
// Last, a selection saved for later, and one changed meanwhile elsewhere.
import { test, expect } from '@playwright/test';
import fs from 'node:fs';
import path from 'node:path';
import {
  serverThroughProxy, cliVault, cli, fileStates, readManifest, installedIDs, entryOf, onDisk, staleHash,
  openSession, openVault, nav, footer, tick, reviewFigure, finished,
} from './helpers';

let root = '';

test.describe.serial('an existing vault', () => {
  const server = serverThroughProxy(5);

  test.beforeAll(async () => {
    // kiwix-serve comes with the ZIM. Every file is in the cache folders.
    root = await cliVault('existing', ['devdocs-jq', 'who-basic-emergency-care'], server.env());
    expect(installedIDs(root)).toEqual(['devdocs-jq', 'kiwix-serve', 'who-basic-emergency-care']);
  });

  test('opens from its folder', async ({ page }) => {
    await openSession(page);
    await page.getByRole('link', { name: 'Open existing vault' }).click();
    await page.getByLabel('Or open a vault folder').fill(root);
    await page.getByRole('button', { name: 'Open', exact: true }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'existing' })).toBeVisible();
    await expect(page.locator('.location .path')).toHaveText(root);
    await expect(page.locator('.facts')).toContainText('3 installed items');
    await expect(footer(page)).toContainText('no changes staged');
  });

  test('updates an installed recipe', async ({ page }) => {
    const id = 'who-basic-emergency-care';
    const current = entryOf(root, id).acquisition_hash;
    // Updates are found by comparing the hash recorded at install with the
    // recipe's own; an older one makes the item look out of date.
    staleHash(root, id);

    await openVault(page, root);
    await page.getByRole('link', { name: /1 update available/ }).click();
    await expect(page.getByRole('heading', { level: 1, name: 'Updates' })).toBeVisible();
    await page.getByRole('checkbox', { name: 'Stage the update of WHO Basic Emergency Care' }).check();
    await expect(page.getByText('Update staged', { exact: true })).toBeVisible();
    await footer(page).getByRole('link', { name: 'Review 1 change' }).click();
    await expect(page.locator('.plan-section.replace')).toContainText('WHO Basic Emergency Care');
    await page.getByRole('button', { name: 'Synchronize vault' }).click();
    await finished(page);

    expect(entryOf(root, id).acquisition_hash, 'installed from the current recipe').toBe(current);
    expect(readManifest(root).items).toEqual(['devdocs-jq', 'kiwix-serve', 'who-basic-emergency-care']);
    onDisk(root);
    await nav(page, 'Updates');
    await expect(page.getByText('Everything installed is up to date.')).toBeVisible();
  });

  test('adds a recipe', async ({ page }) => {
    await openVault(page, root);
    await nav(page, 'Recipes');
    await tick(page, 'wikiciv');
    await expect(footer(page)).toContainText('1 change staged');
    expect(readManifest(root).items, 'staging writes nothing').not.toContain('wikiciv');

    await footer(page).getByRole('link', { name: 'Review 1 change' }).click();
    await expect(page.locator('.plan-section.add')).toContainText('wikiciv');
    await expect(page.locator('.plan-section.remove')).toHaveCount(0);
    expect(await reviewFigure(page, 'Download')).toBeLessThan(10);
    await page.getByRole('button', { name: 'Synchronize vault' }).click();
    await finished(page);

    expect(readManifest(root).items).toEqual(['devdocs-jq', 'kiwix-serve', 'who-basic-emergency-care', 'wikiciv']);
    expect(installedIDs(root)).toContain('wikiciv');
    expect(entryOf(root, 'wikiciv').relative_path).toMatch(/^zim\/wikiciv.+\.zim$/);
    onDisk(root);
  });

  test('removes a recipe', async ({ page }) => {
    const file = path.join(root, entryOf(root, 'devdocs-jq').relative_path);
    await openVault(page, root);
    await nav(page, 'Recipes');
    await tick(page, 'devdocs-jq', false);
    // wikiciv still needs kiwix-serve, so only devdocs-jq goes.
    await expect(footer(page)).toContainText('1 change staged');

    await footer(page).getByRole('link', { name: 'Review 1 change' }).click();
    const remove = page.locator('.plan-section.remove');
    await expect(remove.locator('h2')).toContainText('1 item');
    await expect(remove).toContainText('devdocs-jq');
    // Removing asks for a tick first.
    const sync = page.getByRole('button', { name: 'Synchronize vault' });
    await expect(sync).toBeDisabled();
    await page.getByRole('checkbox', { name: /Also remove 1 item/ }).check();
    await sync.click();
    await finished(page);

    expect(readManifest(root).items).toEqual(['kiwix-serve', 'who-basic-emergency-care', 'wikiciv']);
    expect(installedIDs(root)).toEqual(['kiwix-serve', 'who-basic-emergency-care', 'wikiciv']);
    expect(fs.existsSync(file), 'its file is gone').toBe(false);
    onDisk(root);
  });

  test('saves a selection for later, downloading and removing nothing', async ({ page }) => {
    await openVault(page, root);
    await nav(page, 'Recipes');
    await tick(page, 'suomi-fi-varautuminen');
    await tick(page, 'who-basic-emergency-care', false);
    await footer(page).getByRole('link', { name: 'Review 2 changes' }).click();
    const before = fileStates(root, ['manifest.yaml']);

    await page.getByRole('button', { name: 'Save selection' }).click();
    await expect(page.locator('#banner')).toContainText('The selection is saved. Nothing is downloaded or removed until you synchronize the vault.');
    await expect(page.getByRole('heading', { level: 1, name: 'existing' })).toBeVisible();

    expect(readManifest(root).items).toEqual(['kiwix-serve', 'suomi-fi-varautuminen', 'wikiciv']);
    expect(installedIDs(root), 'nothing installed or removed').toEqual(['kiwix-serve', 'who-basic-emergency-care', 'wikiciv']);
    expect(fileStates(root, ['manifest.yaml']), 'no file but the manifest written').toEqual(before);
    // Still to do on the drive, and nothing left to save.
    await footer(page).getByRole('link', { name: 'Review 2 changes' }).click();
    await expect(page.getByRole('button', { name: 'Save selection' })).toBeDisabled();
  });

  test('saves nothing over a selection changed elsewhere, then keeps both', async ({ page }) => {
    await openVault(page, root);
    await nav(page, 'Recipes');
    await tick(page, 'suomi-fi-varautuminen', false);
    // Meanwhile a terminal adds an item.
    await cli(['add', 'devdocs-lua', '--vault', root], server.env());
    const elsewhere = readManifest(root).items;
    expect([...elsewhere].sort()).toEqual(['devdocs-lua', 'kiwix-serve', 'suomi-fi-varautuminen', 'wikiciv']);

    await footer(page).getByRole('link', { name: /^Review/ }).click();
    await page.getByRole('button', { name: 'Save selection' }).click();
    await expect(page.getByRole('alert')).toContainText("The vault's selection changed elsewhere (devdocs-lua). Nothing was written.");
    expect(readManifest(root).items, 'not overwritten').toEqual(elsewhere);

    await page.getByRole('button', { name: 'Keep both' }).click();
    await expect(page.locator('#banner')).toContainText('Both sets of changes are now staged. Review them again.');
    await page.getByRole('button', { name: 'Save selection' }).click();
    await expect(page.locator('#banner')).toContainText('The selection is saved.');
    expect(readManifest(root).items.sort()).toEqual(['devdocs-lua', 'kiwix-serve', 'wikiciv']);
    expect(installedIDs(root)).toEqual(['kiwix-serve', 'who-basic-emergency-care', 'wikiciv']);
  });
});
