// Work killed mid-file, then carried on: a download from the page whose
// server is killed, a terminal's apply that is killed, and an update killed
// with its old copy set aside. Each time the next apply must leave the vault
// whole: every realized file present with its checksum, and nothing half
// done left behind.
//
// Only two processes are ever killed: the CLI this spec spawns (the pid it
// holds), and the suite's own configurator, found as the holder of the
// instance lock in the suite's launch directory and checked to be this
// worktree's bin/svalbard. If that cannot be told for certain, the test is
// skipped.
import { test, expect } from '@playwright/test';
import { execFileSync, spawn } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { svalbard, svalbardEnv } from '../support/env';
import { configuratorSocket, running } from '../support/handoff';
import {
  serverThroughProxy, startServer, cliVault, cli, files, readManifest, installedIDs, entryOf, staleHash,
  openVault, nav, footer, tick, finished,
} from './helpers';

let root = '';

test.describe.serial('work killed mid-file', () => {
  const server = serverThroughProxy(5);
  const proxy = server.proxy;

  test.beforeAll(async () => {
    root = await cliVault('interrupted', ['who-basic-emergency-care'], server.env());
  });

  test.afterEach(() => {
    proxy.rate = 0;
  });

  test.afterAll(() => {
    fs.rmSync(root, { recursive: true, force: true });
  });

  test('carries on a download from the page after its server was killed', async ({ page, context }) => {
    await openVault(page, root);
    await nav(page, 'Recipes');
    await tick(page, 'devdocs-bash'); // with kiwix-serve, from the cache
    await nav(page, 'Overview');
    proxy.rate = 32 * 1024;
    await footer(page).getByRole('button', { name: /^Download 2 items/ }).click();
    await partialGrows(root, /^zim\/devdocs_en_bash.*\.part$/);

    const pid = suiteServerPid();
    test.skip(pid === null, 'the suite\'s configurator could not be told apart for certain');
    process.kill(pid!, 'SIGKILL');
    await expect.poll(() => running(configuratorSocket())).toBe(false);
    proxy.rate = 0;

    // Restarted, the page shows the vault as it was left, and carries on.
    startServer(server.env());
    const again = await context.newPage();
    await openVault(again, root);
    expect(readManifest(root).items).toContain('devdocs-bash');
    await footer(again).getByRole('button', { name: /^Download \d+ items?/ }).click();
    await finished(again);
    expect(installedIDs(root)).toEqual(['devdocs-bash', 'kiwix-serve', 'who-basic-emergency-care']);
    expectWhole(root);
  });

  test('carries on a terminal\'s apply after it was killed', async ({ page }) => {
    await cli(['add', 'devdocs-lua', '--vault', root], server.env());
    proxy.rate = 16 * 1024;
    const apply = spawn(svalbard, ['apply', '--vault', root], { env: svalbardEnv(server.env()), stdio: 'ignore' });
    const exited = new Promise((resolve) => apply.on('exit', resolve));
    try {
      await partialGrows(root, /^zim\/devdocs_en_lua.*\.part$/);
    } finally {
      apply.kill('SIGKILL');
      await exited;
    }
    expect(installedIDs(root)).not.toContain('devdocs-lua');
    proxy.rate = 0;

    await cli(['apply', '--vault', root], server.env());
    expect(installedIDs(root)).toEqual(['devdocs-bash', 'devdocs-lua', 'kiwix-serve', 'who-basic-emergency-care']);
    expectWhole(root);
    await openVault(page, root);
    await expect(page.locator('.facts')).toContainText('4 installed items');
    await expect(footer(page)).toContainText('no changes staged');
  });

  test('restores the old copy of an update killed mid-way', async ({ page, context }) => {
    const id = 'devdocs-bash';
    const old = entryOf(root, id);
    staleHash(root, id);

    await openVault(page, root);
    await page.getByRole('link', { name: /1 update available/ }).click();
    await page.getByRole('checkbox', { name: /^Stage the update of / }).check();
    await footer(page).getByRole('link', { name: 'Review 1 change' }).click();
    proxy.rate = 32 * 1024;
    await page.getByRole('button', { name: 'Synchronize vault' }).click();
    // The installed copy is set aside while the new one downloads.
    await expect.poll(() => fs.existsSync(path.join(root, old.relative_path + '.svalbard-old')), { timeout: 30_000 }).toBe(true);
    await partialGrows(root, /^zim\/devdocs_en_bash.*\.part$/);

    const pid = suiteServerPid();
    test.skip(pid === null, 'the suite\'s configurator could not be told apart for certain');
    process.kill(pid!, 'SIGKILL');
    await expect.poll(() => running(configuratorSocket())).toBe(false);
    proxy.rate = 0;

    // The next apply puts the old copy back, with its download record, and
    // drops the abandoned partial download.
    await cli(['apply', '--vault', root], server.env());
    expect(sha256(path.join(root, old.relative_path))).toBe(old.checksum_sha256);
    expect(entryOf(root, id).checksum_sha256).toBe(old.checksum_sha256);
    const record = JSON.parse(fs.readFileSync(path.join(root, old.relative_path + '.download.json'), 'utf8'));
    expect(record.sha256, 'the record describes the restored copy').toBe(old.checksum_sha256);
    expectWhole(root);

    // The page shows the vault normally, with the update still to do.
    startServer(server.env());
    const again = await context.newPage();
    await openVault(again, root);
    await expect(again.getByRole('link', { name: /1 update available/ })).toBeVisible();
  });
});

// partialGrows waits until a download matching name is under way in root.
async function partialGrows(root: string, name: RegExp) {
  const size = () => files(root).filter((f) => name.test(f)).reduce((n, f) => n + fs.statSync(path.join(root, f)).size, 0);
  await expect.poll(size, { timeout: 30_000 }).toBeGreaterThan(0);
}

// suiteServerPid finds the suite's configurator: the one process holding the
// instance lock in the suite's launch directory whose command line is this
// worktree's bin/svalbard serving. Anything less certain is null.
function suiteServerPid(): number | null {
  const lock = configuratorSocket().replace(/\.sock$/, '.lock');
  let holders: number[];
  try {
    holders = execFileSync('/usr/sbin/lsof', ['-t', lock], { encoding: 'utf8' }).trim().split('\n').map(Number);
  } catch {
    return null;
  }
  const ours = holders.filter((pid) => {
    try {
      return execFileSync('/bin/ps', ['-o', 'command=', '-p', String(pid)], { encoding: 'utf8' }).trim() === `${svalbard} launch --serve`;
    } catch {
      return false;
    }
  });
  return ours.length === 1 ? ours[0] : null;
}

// expectWhole checks that every realized entry's file is in the vault with
// its recorded checksum, and that nothing half done is left.
function expectWhole(root: string) {
  for (const e of readManifest(root).entries) {
    const file = path.join(root, e.relative_path);
    expect(fs.existsSync(file), e.relative_path).toBe(true);
    if (e.checksum_sha256 && fs.statSync(file).isFile()) expect(sha256(file), e.relative_path).toBe(e.checksum_sha256);
  }
  expect(leftovers(root)).toEqual([]);
}

// leftovers is what work left half done: partial downloads, copies set
// aside, staging, or a download record without its file.
function leftovers(root: string): string[] {
  const all = files(root);
  return all.filter((f) => /\.part$|\.svalbard-old|^\.staging\//.test(f)
    || (f.endsWith('.download.json') && !all.includes(f.slice(0, -'.download.json'.length))));
}

function sha256(file: string): string {
  return crypto.createHash('sha256').update(fs.readFileSync(file)).digest('hex');
}
