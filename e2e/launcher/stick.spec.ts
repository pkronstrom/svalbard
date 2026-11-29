// A vault on an exFAT stick: a 300 MB exFAT disk image under scratch,
// attached at a scratch mount point, gets a small vault from the CLI (all
// copied from the fixture and the shared vault), and the atlas runs from it.
// macOS leaves a "._" companion beside every file there; none may show up
// as content or break a reader, and kiwix-serve's archive unpacks there.
import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { hostPlatform, launcherHome, svalbard, svalbardEnv } from '../support/env';
import { corePaths, expect, runInShell, stopAtlas, test } from './atlas';
import { detachStick, stickDir, stickImage, stickMount, stickMounted, stickVault } from './stick';

const run = (...args: string[]) => execFileSync(svalbard, args, { env: svalbardEnv({ HOME: launcherHome }), stdio: 'inherit' });
const bin = path.join(stickVault, 'bin', hostPlatform());

test.beforeAll(async () => {
  test.setTimeout(10 * 60_000);
  detachStick();
  fs.mkdirSync(stickMount, { recursive: true });
  execFileSync('hdiutil', ['create', '-size', '300m', '-fs', 'ExFAT', '-volname', 'SVTEST', stickImage]);
  execFileSync('hdiutil', ['attach', '-nobrowse', '-noautoopen', '-mountpoint', stickMount, stickImage]);
  expect(execFileSync('mount', { encoding: 'utf8' })).toContain(` on ${stickMount} (exfat`);
  run('init', stickVault, '--add', 'wikiciv,who-basic-emergency-care,jq,kiwix-serve,web-launcher', '--platform', hostPlatform());
  run('apply', '--vault', stickVault);
});

test.afterAll(async () => {
  test.setTimeout(2 * 60_000);
  try {
    if (stickMounted()) await stopAtlas(stickVault);
  } finally {
    detachStick();
  }
  expect(stickMounted()).toBe(false);
  expect(fs.existsSync(stickImage)).toBe(false);
  fs.rmSync(stickDir, { recursive: true, force: true });
});

test('the vault on the stick has AppleDouble companions beside its content', () => {
  for (const file of ['zim/._wikiciv_en_all_maxi_2025-11.zim', 'books/._WHO_Basic_Emergency_Care.pdf', `bin/${hostPlatform()}/._jq`]) {
    expect(fs.existsSync(path.join(stickVault, file)), file).toBe(true);
  }
});

test('the atlas lists, reads and searches the vault on the stick', async ({ page }) => {
  const url = await corePaths(page, stickVault);
  // Only the real items are content: no "._" entry in the catalogue.
  const inventory = JSON.stringify(await (await fetch(url + 'api/inventory')).json());
  expect(inventory).not.toContain('._');
  await page.goto(url + '#overview');
  const reading = page.locator('section.register-group').filter({ has: page.getByRole('heading', { name: 'I. Reading room' }) });
  await expect(reading.getByRole('link')).toHaveCount(2);
  // kiwix-serve came from its archive, unpacked on the stick.
  const unpacked = fs.readdirSync(bin).filter((name) => name.startsWith('kiwix-tools') && name.endsWith('.unpacked'));
  expect(unpacked).toHaveLength(1);
});

test('the sb shell on the stick runs the drive\'s jq', async ({ page }) => {
  const screen = await runInShell(page, `command -v jq; echo '{"a":41}' | jq '.a+1'`, stickVault);
  await expect(screen).toContainText(bin + '/jq');
  await expect(screen).toContainText(/^42\s*$/m);
});

// Last, as it remounts the stick: a stick mounted read-only, as a locked
// card or a strict host gives it, still lists, reads and searches.
test('the stick mounted read-only still works from its atlas', async ({ page }) => {
  await stopAtlas(stickVault);
  const detached = spawnSync('hdiutil', ['detach', stickMount, '-force'], { encoding: 'utf8' });
  expect(detached.status, detached.stderr).toBe(0);
  execFileSync('hdiutil', ['attach', '-readonly', '-nobrowse', '-noautoopen', '-mountpoint', stickMount, stickImage]);
  expect(execFileSync('mount', { encoding: 'utf8' })).toMatch(new RegExp(` on ${stickMount} \\(exfat, [^)]*read-only`));
  await corePaths(page, stickVault);
});
