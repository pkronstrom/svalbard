// What the configurator specs share: their own server downloading through a
// counting proxy, what they read from disk, the outside processes they
// stage, and the page's controls they use.
import { execFile, execFileSync, spawn, type ChildProcess } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { promisify } from 'node:util';
import { test, expect, type Locator, type Page } from '@playwright/test';
import { configuratorSocket, openIn } from '../support/handoff';
import { svalbard, svalbardEnv, workVaults } from '../support/env';
import { CountingProxy } from './proxy';

export const MB = 1 << 20;

// serverThroughProxy gives the spec its own configurator, which downloads
// through a counting proxy, and fails the spec once its downloads pass
// budgetMB; extra adds to the server's environment. The whole suite keeps
// under about 20 MB of new downloads; the rest is copied from the cache
// folders.
export function serverThroughProxy(budgetMB: number, extra: Record<string, string> = {}) {
  const proxy = new CountingProxy();
  let env: Record<string, string> = {};
  test.beforeAll(async () => {
    const url = await proxy.start();
    env = { HTTPS_PROXY: url, HTTP_PROXY: url, https_proxy: url, http_proxy: url, ...extra };
    // Started here even if an earlier spec started one, so that it has
    // this spec's proxy.
    stopServer();
    startServer(env);
  });
  test.afterEach(() => {
    expect(proxy.received / MB, 'MB downloaded').toBeLessThan(budgetMB);
  });
  test.afterAll(async ({}, testInfo) => {
    const summary = `downloaded ${(proxy.received / MB).toFixed(1)} MB: ${JSON.stringify(proxy.byHost)}`;
    console.log(`[${path.basename(testInfo.file)}] ${summary}`);
    await testInfo.attach('downloads', { body: summary, contentType: 'text/plain' });
    stopServer();
    await proxy.stop();
  });
  return { proxy, env: () => env };
}

// cliVault makes a vault with the CLI, as one made before the page existed,
// and downloads its items; workVaults is emptied each run. It runs the CLI
// asynchronously, as the proxy it downloads through is in this process.
export async function cliVault(name: string, items: string[], env: Record<string, string>): Promise<string> {
  const root = path.join(workVaults, name);
  await cli(['init', root, '--add', items.join(','), '--apply'], env);
  return root;
}

// cli runs svalbard as a terminal would, beside the page.
export async function cli(args: string[], env: Record<string, string> = {}) {
  await promisify(execFile)(svalbard, args, { env: svalbardEnv(env) });
}

// files lists the files under dir, by their paths inside it.
export function files(dir: string): string[] {
  return fs.readdirSync(dir, { recursive: true, withFileTypes: true })
    .filter((e) => e.isFile())
    .map((e) => path.relative(dir, path.join(e.parentPath, e.name)))
    .sort();
}

// fileStates is each file under dir with its size and time, to tell
// whether anything was written.
export function fileStates(dir: string, except: string[] = []): string[] {
  return files(dir).filter((f) => !except.includes(f)).map((f) => {
    const st = fs.statSync(path.join(dir, f));
    return `${f} ${st.size} ${st.mtimeMs}`;
  });
}

export type Entry = { id: string; relative_path: string; acquisition_hash: string; checksum_sha256: string };
export type Manifest = { items: string[]; entries: Entry[]; indexStrategy: string; platforms: string[] };

// readManifest reads the parts of manifest.yaml the suite checks. The file
// is the Go writer's fixed layout, so a line reader is enough and the suite
// needs no YAML dependency.
export function readManifest(root: string): Manifest {
  const lines = fs.readFileSync(path.join(root, 'manifest.yaml'), 'utf8').split('\n');
  const m: Manifest = { items: [], entries: [], indexStrategy: '', platforms: [] };
  // list is the string list being read, whose items sit at indent.
  let list: string[] | null = null;
  let indent = '';
  let entry: Entry | null = null;
  let section = '';
  for (const line of lines) {
    if (/^\S/.test(line)) section = line.replace(/:.*/, '');
    if (list && line.startsWith(indent + '- ')) {
      list.push(line.slice(indent.length + 2).trim());
      continue;
    }
    list = null;
    if (section === 'desired' && /^ {4}items:/.test(line)) [list, indent] = [m.items, ' '.repeat(8)];
    else if (section === 'desired' && /^ {8}host_platforms:/.test(line)) [list, indent] = [m.platforms, ' '.repeat(12)];
    const strategy = line.match(/^ {8}index_strategy: "?([^"]*)"?$/);
    if (section === 'desired' && strategy) m.indexStrategy = strategy[1];
    if (section !== 'realized') continue;
    const field = line.match(/^ {8}(-| ) (id|relative_path|acquisition_hash|checksum_sha256): (.*)$/);
    if (!field) continue;
    if (field[1] === '-') m.entries.push((entry = { id: '', relative_path: '', acquisition_hash: '', checksum_sha256: '' }));
    if (entry) entry[field[2] as keyof Entry] = field[3];
  }
  return m;
}

export const installedIDs = (root: string) => [...new Set(readManifest(root).entries.map((e) => e.id))].sort();

// staleHash makes item id look installed from an older recipe: updates are
// found by comparing the recorded acquisition hash with the recipe's.
export function staleHash(root: string, id: string) {
  const file = path.join(root, 'manifest.yaml');
  const text = fs.readFileSync(file, 'utf8');
  const re = new RegExp(`(- id: ${id}\\n(?: {10}.*\\n)*? {10}acquisition_hash: )\\S+`, 'g');
  const changed = text.replace(re, '$1acq-v1:sha256:0000000000000000000000000000000000000000000000000000000000000000');
  expect(changed, `no acquisition hash recorded for ${id}`).not.toBe(text);
  fs.writeFileSync(file, changed);
}

// holdLock takes the vault's change lock from another process, as a
// terminal running svalbard would, until release is called.
export async function holdLock(root: string): Promise<() => Promise<void>> {
  const script = 'use Fcntl qw(:flock); open(my $f, ">>", $ARGV[0]) or die $!; flock($f, LOCK_EX) or die $!; $| = 1; print "locked\\n"; <STDIN>;';
  const child: ChildProcess = spawn('/usr/bin/perl', ['-e', script, path.join(root, 'data', 'change.lock')], { stdio: ['pipe', 'pipe', 'inherit'] });
  await new Promise<void>((resolve, reject) => {
    child.stdout!.on('data', (d) => String(d).includes('locked') && resolve());
    child.on('exit', (code) => reject(new Error(`lock holder exited ${code}`)));
  });
  return async () => {
    const exited = new Promise((resolve) => child.on('exit', resolve));
    child.stdin!.end();
    await exited;
  };
}

// stopServer stops the suite's configurator. The CLI's stop waits until the
// server has let go of its instance lock; a launch right after a bare stop
// request can meet the old server still shutting down.
export function stopServer() {
  execFileSync(svalbard, ['launch', 'stop'], { env: svalbardEnv() });
}

export function startServer(env: Record<string, string>) {
  execFileSync(svalbard, ['launch', '--no-open'], { env: svalbardEnv(env) });
}

// tilde is how the page shortens a path under /Users/<name>, whatever HOME
// the server has.
export const tilde = (p: string) => p.replace(/^\/Users\/[^/]+|^\/home\/[^/]+/, '~');

// openSession opens a fresh tab through a launch handoff.
export async function openSession(page: Page) {
  await openIn(page, configuratorSocket());
  await expect(page.getByRole('heading', { level: 1, name: 'Svalbard' })).toBeVisible();
}

// openVault opens the vault at root by its folder, in a fresh tab.
export async function openVault(page: Page, root: string) {
  await openSession(page);
  await page.getByRole('link', { name: 'Open existing vault' }).click();
  await page.getByLabel('Or open a vault folder').fill(root);
  await page.getByRole('button', { name: 'Open', exact: true }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(path.basename(root));
}

// nav opens one of the vault's pages from its index.
export async function nav(page: Page, name: string) {
  const link = page.getByRole('navigation', { name: 'Vault pages' }).getByRole('link', { name: new RegExp('^' + name) });
  await link.click();
  await expect(link).toHaveAttribute('aria-current', 'page');
}

// footer is the bar under each screen: what is staged, and the next step.
export const footer = (page: Page) => page.locator('.footer-bar');

// itemBox is an item's tick box in the recipes list, found by the id it
// carries, as labels differ from ids. An item in two packs is listed in
// both; the first is enough.
export const itemBox = (page: Page, id: string) => page.locator(`input[type=checkbox][data-id="${id}"]`).first();

// row is an item's line in a register, found by its tick box or its title.
export const row = (page: Page, id: string, title?: string) => (title
  ? page.locator('li.recipe', { has: page.locator('.title', { hasText: title }) })
  : page.locator('li.recipe', { has: itemBox(page, id) })).first();

// fact is one of an opened item's details, by its term.
export const fact = (scope: Locator, term: string) =>
  scope.locator('.recipe-details dt', { hasText: new RegExp('^' + term + '$') }).locator('xpath=following-sibling::dd[1]');

// tick finds an item by searching and ticks it, or unticks it.
export async function tick(page: Page, id: string, on = true) {
  await page.getByRole('searchbox', { name: 'Search recipes' }).fill(id);
  const box = itemBox(page, id);
  await expect(box).toHaveAttribute('aria-label', on ? /^Add / : /^Remove /);
  await box.click();
  await expect(box).toHaveAttribute('aria-label', on ? /^Remove / : /^Add /);
  on ? await expect(box).toBeChecked() : await expect(box).not.toBeChecked();
}

// reviewFigure reads one of Review's figures, such as Download, in MB.
export async function reviewFigure(page: Page, name: string): Promise<number> {
  return megabytes(await page.locator('.review-figures div', { hasText: name }).locator('dd').innerText());
}

// finished waits for a job started from the page to reach its end screen.
export async function finished(page: Page) {
  await expect(page.getByRole('heading', { level: 1, name: 'Archive ready' })).toBeVisible({ timeout: 120_000 });
}

// entryOf is item id's realized entry, its first when it has several.
export function entryOf(root: string, id: string) {
  const e = readManifest(root).entries.find((e) => e.id === id);
  expect(e, `${id} is installed`).toBeTruthy();
  return e!;
}

// onDisk checks that every realized entry's file is in the vault.
export function onDisk(root: string) {
  for (const e of readManifest(root).entries) expect(fs.existsSync(path.join(root, e.relative_path)), e.relative_path).toBe(true);
}

export const escapeRe = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

// megabytes reads a size the page shows, such as "30 MB" or "<1 MB".
export function megabytes(text: string): number {
  const m = text.match(/(<)?([\d.]+) (MB|GB|TB)/);
  if (!m) throw new Error(`no size in "${text}"`);
  return parseFloat(m[2]) * { MB: 1, GB: 1024, TB: 1024 * 1024 }[m[3] as 'MB' | 'GB' | 'TB'];
}
