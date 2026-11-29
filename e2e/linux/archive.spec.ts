// Reading a ZIM from a read-only Linux drive: opening the entry starts the
// vault's Linux kiwix-serve on demand, unpacked into the container user's
// cache since the drive cannot be written, and the article shows in the
// reading view and in kiwix's own page.
import fs from 'node:fs';
import path from 'node:path';
import { exec, expect, items, launch, open, registry, runningRecord, stopAll, test } from './atlas';
import { linuxVault } from './env';

// Every file and folder of the vault, with its size and modification time.
function listing(dir = linuxVault): string[] {
  return fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
    const full = path.join(dir, entry.name);
    const st = fs.statSync(full);
    const line = `${path.relative(linuxVault, full)} ${entry.isDirectory() ? 'dir' : st.size} ${st.mtimeMs}`;
    return entry.isDirectory() ? [line, ...listing(full)] : [line];
  });
}

// The programs running in the container, by executable path.
function executables(): string[] {
  return exec('sh', '-c', 'for p in /proc/[0-9]*; do readlink "$p/exe"; done; true').split('\n').filter(Boolean);
}

test.beforeEach(async () => {
  await stopAll(launch());
});
test.afterAll(async () => {
  await stopAll(launch());
});

test('a ZIM opens in the reader through the Linux kiwix-serve', async ({ page }) => {
  const before = listing();
  expect(before.filter((line) => line.includes('.unpacked')), 'the vault holds no unpacked archive').toEqual([]);
  const url = await open(page, '#overview');
  expect(Object.values((await registry(url)).jobs).filter((job) => job.status === 'running')).toHaveLength(0);

  await page.getByRole('link', { name: 'Open ' + items.wikiciv.label, exact: true }).click();
  const entry = page.getByRole('region', { name: items.wikiciv.title });
  await expect(entry.getByText('● Served')).toBeVisible({ timeout: 30_000 });
  const article = page.locator('#archive-text');
  await expect(article.getByRole('heading', { name: 'Main Page', level: 1 })).toBeVisible();
  await expect(article).toContainText('Welcome to Wikiciv!');

  await article.getByRole('link', { name: 'Charcoal', exact: true }).first().click();
  const viewer = page.getByRole('region', { name: 'Content viewer' });
  await expect(viewer.getByRole('heading', { name: 'Charcoal', level: 1 })).toBeVisible();
  await expect(article).toContainText('carbon residue');

  // The original layout is kiwix-serve's page, on its own origin.
  const record = await runningRecord(url, 'Kiwix');
  expect(record).toBeTruthy();
  const kiwix = new URL(record!.endpoints![0]).origin;
  await viewer.getByRole('switch', { name: 'Original layout' }).check();
  await expect(page.locator('#reader-frame')).toHaveAttribute('src', kiwix + '/content/wikiciv_en_all_maxi_2025-11/Charcoal');
  await expect(page.frameLocator('#reader-frame').locator('body')).toContainText('carbon residue');

  // kiwix-serve runs from the user's cache, and the drive is as it was.
  expect(executables().filter((exe) => exe.endsWith('/kiwix-serve'))).toEqual([
    expect.stringMatching(/^\/home\/svalbard\/\.cache\/svalbard\/unpacked\/.+\/kiwix-serve$/),
  ]);
  expect(listing()).toEqual(before);
});
