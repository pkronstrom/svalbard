// Adding content later: a ZIM imported into the vault and indexed is in the
// atlas's catalogue and search, and its hit opens in the reader. Removing it
// takes it out of both again. The ZIM is one of the repo's test fixtures.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fixtureVault, launcherHome, repoRoot, svalbard, svalbardEnv } from '../support/env';
import { expect, launch, open, post, stopAtlas, test } from './atlas';

const zim = path.join(repoRoot, 'host', 'cli', 'internal', 'zimext', 'testdata', 'native.zim');
const id = 'local:native';
const query = 'Photosynthesis harvests sunlight';
const run = (...args: string[]) => execFileSync(svalbard, [...args, '--vault', fixtureVault], { env: svalbardEnv({ HOME: launcherHome }), encoding: 'utf8' });
const hits = async (base: string) => ((await post(base, '/api/search', { query })) as { hits: { source: string; title: string }[] }).hits;

test.beforeAll(async () => {
  test.setTimeout(5 * 60_000);
  // The atlas reads its catalogue and search index when it starts.
  await stopAtlas();
  const before = launch();
  expect((await hits(before)).filter((hit) => hit.source === 'native.zim')).toEqual([]);
  await stopAtlas();
  run('import', zim, '--add');
  run('apply');
  run('index');
});

test.afterAll(async () => {
  test.setTimeout(5 * 60_000);
  await stopAtlas();
  run('remove', id);
  run('apply');
  run('index');
  expect(fs.existsSync(path.join(fixtureVault, 'zim', 'native.zim'))).toBe(false);
  const after = launch();
  expect((await hits(after)).filter((hit) => hit.source === 'native.zim')).toEqual([]);
  await stopAtlas();
});

test('an imported ZIM is in the catalogue and found by search', async ({ page }) => {
  const url = await open(page, '#overview');
  await expect(page.getByRole('link', { name: 'Open Native', exact: true })).toContainText('ZIM60.7 KiB');

  await page.goto(url + '#search?' + new URLSearchParams({ q: query }));
  const results = page.getByRole('region', { name: 'Search the vault' }).locator('#search-results');
  const hit = results.getByRole('listitem').filter({ hasText: 'Native Search' });
  await expect(hit).toContainText('Photosynthesis harvests sunlight');
  await hit.getByRole('link', { name: 'Native Search' }).click();

  // The hit opens in the imported archive, served by kiwix like the others.
  await expect(page).toHaveURL(/#resource\/library\/local%3Anative\?source=native\.zim/);
  const viewer = page.getByRole('region', { name: 'Content viewer' });
  await expect(viewer.getByRole('heading', { name: 'Native Search', level: 1 })).toBeVisible();
  // A page this small has no reading view, so the original layout shows.
  await expect(viewer.getByRole('switch', { name: 'Original layout' })).toBeChecked({ timeout: 30_000 });
  await expect(page.locator('#reader-frame')).toHaveAttribute('src', /^http:\/\/localhost:\d+\/content\/native\/home$/);
  await expect(page.frameLocator('#reader-frame').locator('body')).toContainText('Photosynthesis harvests sunlight.');
});
