// Helpers shared by the atlas specs. Each spec starts or reuses the fixture
// vault's detached atlas, so the files run in any order and one that closes
// the dashboard leaves the next to start a fresh one.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import { test as base, expect, type BrowserContext, type Locator, type Page } from '@playwright/test';
import { desktopSocket, openIn, request as control, running } from '../support/handoff';
import { fixtureVault, launcherEnv } from '../support/env';

export const socket = (vault = fixtureVault) => desktopSocket(vault);

// external lists the requests a context makes to hosts other than this
// computer: the atlas, its readers and its maps all work offline.
export function external(context: BrowserContext): string[] {
  const seen: string[] = [];
  context.on('request', (request) => {
    const url = new URL(request.url());
    if (['http:', 'https:', 'ws:', 'wss:'].includes(url.protocol) && !['127.0.0.1', 'localhost'].includes(url.hostname)) seen.push(request.url());
  });
  return seen;
}

// Every spec's page checks that it never reached another host.
export const test = base.extend<{ localOnly: void }>({
  localOnly: [
    async ({ context }, use) => {
      const seen = external(context);
      await use();
      expect(seen, 'requests to hosts other than this computer').toEqual([]);
    },
    { auto: true },
  ],
});
export { expect };

// The shared test vault the setup copies the map and AI items from.
export const sharedVault = path.join(os.homedir(), '.cache', 'svalbard-scratch', 'shared-vault');
// The fake model the mock llama-server pretends to serve.
export const mockModel = path.join(fixtureVault, 'models', 'mock-chat-4B.gguf');
export const mockModelId = 'local:mock-chat-4b';
export const mockReply = 'MOCK-AI: hello from the fixture';

// The fixture's installed content, as the drive menu names it.
export const items = {
  jqDocs: { label: 'DevDocs jq reference', title: 'DevDocs jq reference', source: 'devdocs_en_jq_2026-10.zim', size: '376.7 KiB' },
  wikiciv: {
    label: 'Wikiciv — guide to recreating modern civilization technologies from raw materials',
    title: 'Wikiciv',
    source: 'wikiciv_en_all_maxi_2025-11.zim',
    size: '4.4 MiB',
  },
  who: { label: 'WHO Basic Emergency Care', title: 'WHO Basic Emergency Care', source: 'books/WHO_Basic_Emergency_Care.pdf', size: '4.1 MiB' },
  waterPosts: {
    label: 'Helsinki region public water posts (HSY) — emergency water points during a mains outage',
    title: 'Helsinki region public water posts (HSY)',
    layer: 'Public Water Posts (Helsinki region)',
    size: '30.5 KiB',
  },
  pi: { label: 'pi', title: 'pi', size: '45.9 MiB' },
};

// The PDF reader keeps its page on the drive; tests remove it again.
export const readingFile = path.join(fixtureVault, '.svalbard', 'reading.json');
export function forgetReading() {
  fs.rmSync(readingFile, { force: true });
}

// launch runs `./run launch --no-open` in vault (the fixture unless named)
// and returns the address it prints. env adds to the atlas's environment
// when this call starts it.
export function launch(env: NodeJS.ProcessEnv = {}, vault = fixtureVault): string {
  return execFileSync(path.join(vault, 'run'), ['launch', '--no-open'], { env: { ...launcherEnv(), ...env }, encoding: 'utf8' }).trim();
}

// stopAtlas stops a vault's atlas and waits until its socket is gone, as
// `./run launch stop` does.
export async function stopAtlas(vault = fixtureVault) {
  if (await running(socket(vault))) await control(socket(vault), 'stop');
  await expect.poll(() => running(socket(vault)), { timeout: 15_000 }).toBe(false);
}

// open redeems a fresh handoff in page, as the browser launch does.
export async function open(page: Page, hash = '', vault = fixtureVault): Promise<string> {
  launch({}, vault);
  const url = await openIn(page, socket(vault));
  await page.waitForFunction(() => document.getElementById('cover-total')?.textContent?.includes('catalogue'));
  if (hash) await page.goto(url + hash);
  return url;
}

// A state-changing call the way the page makes it: same origin and the
// dashboard's request header.
export async function post(base: string, route: string, body: unknown = {}) {
  const origin = new URL(base).origin;
  const response = await fetch(origin + route, {
    method: 'POST',
    headers: { Origin: origin, 'X-Svalbard-Request': '1', 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!response.ok) throw new Error(`${route}: ${response.status} ${await response.text()}`);
  return response.json();
}

// serviceOf names the dashboard service key of an inventory entry.
export async function serviceOf(base: string, id: string): Promise<string> {
  const inventory = (await (await fetch(new URL('/api/inventory', base))).json()) as { groups: { items: { id?: string; service?: string }[] }[] };
  const service = inventory.groups.flatMap((g) => g.items).find((item) => item.id === id)?.service;
  if (!service) throw new Error(`no service for ${id}`);
  return service;
}

export async function registry(base: string) {
  return (await fetch(new URL('/api/registry', base))).json() as Promise<{
    jobs: Record<string, { status: string; links?: { label: string; url: string }[] }>;
    records: { id: string; name: string; status: string; keys: string[]; endpoints?: string[]; resources?: string[] }[];
    version: string;
    draining: boolean;
  }>;
}

// runningRecord finds a running register record by name; stopped records of
// earlier tests stay listed.
export async function runningRecord(base: string, name: string) {
  return (await registry(base)).records.find((r) => r.name === name && r.status === 'running');
}

// stopAll leaves the register empty of running services, through the same
// lifecycle call as the register's Stop all, and re-enables launches.
export async function stopAll(base: string) {
  if ((await registry(base)).draining) await post(base, '/api/lifecycle', { action: 'resume', id: '', version: '' });
  const { version } = await registry(base);
  await post(base, '/api/lifecycle', { action: 'stop-all', id: '', version });
}

// rawRequest sends exactly the method, path and headers given: fetch and
// Playwright's request context normalize dot segments and set Host themselves.
// Each request gets its own connection, so a refused body cannot run into
// the next request.
export function rawRequest(
  base: string,
  options: { method?: string; path: string; headers?: Record<string, string>; body?: string },
): Promise<{ status: number; body: string }> {
  const url = new URL(base);
  return new Promise((resolve, reject) => {
    const req = http.request(
      { host: url.hostname, port: url.port, method: options.method ?? 'GET', path: options.path, headers: options.headers, agent: false },
      (res) => {
        let body = '';
        res.setEncoding('utf8');
        res.on('data', (chunk) => (body += chunk));
        res.on('end', () => resolve({ status: res.statusCode ?? 0, body }));
      },
    );
    req.on('error', reject);
    req.end(options.body);
  });
}

export { control };

// runInShell starts the sb shell of vault's atlas, types command, waits for
// its output and disconnects, leaving no terminal to block preparing the drive.
export async function runInShell(page: Page, command: string, vault = fixtureVault): Promise<Locator> {
  const url = await open(page, '#resource/tools/activate-shell', vault);
  const terminal = page.getByRole('region', { name: 'Drive terminal' });
  const terminals = async () => ((await registry(url)) as unknown as { terminals: number }).terminals;
  await terminal.getByRole('button', { name: 'Start sb shell' }).click();
  await expect(terminal.getByRole('button', { name: 'Disconnect' })).toBeVisible();
  await expect.poll(terminals).toBe(1);
  try {
    await expect(page.getByRole('textbox', { name: 'Drive terminal input' })).toBeFocused();
    // printf's output differs from the echoed input in any shell.
    await page.keyboard.type(command + "; printf 'sb-%s\\n' done\n");
    const screen = page.locator('#terminal-screens');
    await expect(screen).toContainText('sb-done');
    return screen;
  } finally {
    await terminal.getByRole('button', { name: 'Disconnect' }).click();
    await expect(terminal.getByRole('button', { name: 'Start sb shell' })).toBeVisible();
    await expect.poll(terminals).toBe(0);
  }
}

// corePaths walks what a person does first with a vault from its atlas: the
// catalogue, a ZIM article, a PDF page and a search. vault must hold wikiciv
// and the WHO PDF with a keyword index. search: false leaves out the search.
export async function corePaths(page: Page, vault: string, { search = true } = {}) {
  const url = await open(page, '#overview', vault);
  const reading = page.locator('section.register-group').filter({ has: page.getByRole('heading', { name: 'I. Reading room' }) });
  await expect(reading.getByRole('link', { name: 'Open ' + items.wikiciv.label, exact: true })).toContainText('ZIM' + items.wikiciv.size);
  await expect(reading.getByRole('link', { name: 'Open ' + items.who.label, exact: true })).toContainText('PDF' + items.who.size);

  await reading.getByRole('link', { name: 'Open ' + items.wikiciv.label, exact: true }).click();
  const article = page.locator('#archive-text');
  await expect(article.getByRole('heading', { name: 'Main Page', level: 1 })).toBeVisible({ timeout: 30_000 });
  await article.getByRole('link', { name: 'Charcoal', exact: true }).first().click();
  await expect(article).toContainText('carbon residue', { timeout: 30_000 });

  await page.goto(url + '#resource/library/who-basic-emergency-care');
  const pageNumber = page.frameLocator('#reader-frame').getByRole('spinbutton', { name: 'Page' });
  await expect(pageNumber).toBeEnabled({ timeout: 30_000 });
  await page.frameLocator('#reader-frame').getByRole('button', { name: 'Next page' }).click();
  await expect(pageNumber).not.toHaveValue('1');

  if (search) await searchPaths(page, url);
  return url;
}

// searchPaths finds a PDF page and a ZIM article from the search page.
export async function searchPaths(page: Page, url: string) {
  await page.goto(url + '#search?q=triage');
  const hit = page.locator('#search-results').getByRole('link', { name: 'WHO Basic Emergency Care, p. 13' });
  await expect(hit).toBeVisible();
  await hit.click();
  await expect(page.frameLocator('#reader-frame').getByRole('spinbutton', { name: 'Page' })).toHaveValue('13', { timeout: 30_000 });
  await page.goto(url + '#search?q=filter');
  await page.locator('#search-results').getByRole('link', { name: 'Water filter', exact: true }).click();
  await expect(page.locator('#archive-text')).toContainText('A water filter removes impurities', { timeout: 30_000 });
}
