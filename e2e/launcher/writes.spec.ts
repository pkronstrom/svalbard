// Browsing writes nothing to the stick: every file under a vault (hidden
// ones included) is recorded once its atlas has started, a typical read-only
// session runs, the atlas stops, and the vault is compared. The vault is a
// copy of the fixture as `svalbard apply` leaves it, so first-use writes
// show too. Only the paths below may differ, each for the reason given.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fixtureVault, hostPlatform, scratch } from '../support/env';
import { expect, items, launch, open, runningRecord, stopAtlas, test } from './atlas';

const vault = path.join(scratch, 'browse-vault');
const kiwixTree = `bin/${hostPlatform()}/kiwix-tools_macos-arm64-3.8.2.tar.gz.unpacked`;

// A path is allowed when it is listed or lies inside a listed directory.
const allowed: Record<string, string> = {
  // The PDF reader's page, kept on the drive so the next launch, on any
  // computer, reopens the document there (reading.js; written by
  // drive/internal/frontpage/reading.go writeReading, atomically through a
  // temporary .reading-*.json in the same folder). A read-only drive keeps
  // it in the browser instead.
  '.svalbard/reading.json': 'PDF resume position',
  // kiwix-serve unpacked from its archive on the first archive opened, by
  // lib/bintree/find.go findInDir (Unpack). apply unpacks only archives with
  // links (lib/bintree/vault.go Prepare) and leaves this one to the drive
  // runtime, so it is written once per stick. On a read-only stick it goes
  // to the host's cache instead.
  [kiwixTree]: 'first-use unpack of kiwix-serve',
};
const isAllowed = (rel: string) => Object.keys(allowed).some((entry) => rel === entry || rel.startsWith(entry + '/'));

type Entry = { kind: 'file' | 'dir' | 'link'; size?: bigint; mtime?: bigint };

function snapshot(root: string): Map<string, Entry> {
  const entries = new Map<string, Entry>();
  const walk = (dir: string) => {
    for (const name of fs.readdirSync(dir)) {
      const full = path.join(dir, name);
      const rel = path.relative(root, full);
      const st = fs.lstatSync(full, { bigint: true });
      if (st.isSymbolicLink()) entries.set(rel, { kind: 'link', mtime: st.mtimeNs });
      else if (st.isDirectory()) {
        // A directory's own time changes with what is in it; its files say what.
        entries.set(rel, { kind: 'dir' });
        walk(full);
      } else entries.set(rel, { kind: 'file', size: st.size, mtime: st.mtimeNs });
    }
  };
  walk(root);
  return entries;
}

function diff(before: Map<string, Entry>, after: Map<string, Entry>): Record<string, string> {
  const changes: Record<string, string> = {};
  for (const [rel, entry] of after) {
    const old = before.get(rel);
    if (!old) changes[rel] = 'added';
    else if (old.kind !== entry.kind || old.size !== entry.size || old.mtime !== entry.mtime) changes[rel] = 'changed';
  }
  for (const rel of before.keys()) if (!after.has(rel)) changes[rel] = 'removed';
  return changes;
}

function discard() {
  fs.rmSync(vault, { recursive: true, force: true });
}

test.beforeAll(async () => {
  await stopAtlas(vault).catch(() => {});
  discard();
  execFileSync('cp', ['-c', '-R', fixtureVault, vault]);
  // As apply leaves it: no position read yet, kiwix-serve still packed.
  fs.rmSync(path.join(vault, '.svalbard', 'reading.json'), { force: true });
  fs.rmSync(path.join(vault, kiwixTree), { recursive: true, force: true });
});
test.afterAll(async () => {
  await stopAtlas(vault);
  discard();
});

test('browsing writes nothing to the stick', async ({ page }, testInfo) => {
  test.setTimeout(3 * 60_000);
  const url = launch({}, vault);
  const before = snapshot(vault);

  // Front page and catalogue.
  await open(page, '#overview', vault);
  await expect(page.getByRole('status').filter({ hasText: /entries$/ }).first()).toBeVisible();

  // Search with a ZIM hit and a PDF hit, each opened.
  await page.goto(url + '#search?q=filter');
  await page.locator('#search-results').getByRole('link', { name: 'Water filter', exact: true }).click();
  await expect(page.locator('#archive-text')).toContainText('A water filter removes impurities', { timeout: 30_000 });
  await page.goto(url + '#search?q=triage');
  await page.locator('#search-results').getByRole('link', { name: 'WHO Basic Emergency Care, p. 13' }).click();
  await expect(page.frameLocator('#reader-frame').getByRole('spinbutton', { name: 'Page' })).toHaveValue('13', { timeout: 30_000 });

  // A ZIM article and a link in it.
  await page.goto(url + '#resource/library/wikiciv');
  const article = page.locator('#archive-text');
  await expect(article.getByRole('heading', { name: 'Main Page', level: 1 })).toBeVisible({ timeout: 30_000 });
  await article.getByRole('link', { name: 'Charcoal', exact: true }).first().click();
  await expect(article).toContainText('carbon residue', { timeout: 30_000 });

  // The PDF, a few pages on.
  await page.goto(url + '#resource/library/who-basic-emergency-care');
  const reader = page.frameLocator('#reader-frame');
  const pageNumber = reader.getByRole('spinbutton', { name: 'Page' });
  await expect(pageNumber).toBeEnabled({ timeout: 30_000 });
  const start = Number(await pageNumber.inputValue());
  await reader.getByRole('button', { name: 'Next page' }).click();
  await reader.getByRole('button', { name: 'Next page' }).click();
  await expect(pageNumber).toHaveValue(String(start + 2));
  // The page is saved after 1.5 s of rest; give it the chance.
  await page.waitForTimeout(2_500);

  // The map, with its layer off and on again.
  await page.goto(url + '#resource/maps/hsy-vesipostit');
  await expect(page.getByRole('region', { name: items.waterPosts.title }).getByText('● Served')).toBeVisible({ timeout: 30_000 });
  expect(await runningRecord(url, 'maps')).toBeTruthy();
  const layer = page.frameLocator('#reader-frame').getByRole('checkbox', { name: items.waterPosts.layer });
  await expect(layer).toBeEnabled({ timeout: 30_000 });
  await layer.uncheck();
  await layer.check();

  await page.close();
  await stopAtlas(vault);
  const changes = diff(before, snapshot(vault));
  await testInfo.attach('vault-changes.json', { body: JSON.stringify(changes, null, 2), contentType: 'application/json' });
  const unexpected = Object.fromEntries(Object.entries(changes).filter(([rel]) => !isAllowed(rel)));
  expect(unexpected, 'files written while browsing').toEqual({});
});
