// Helpers for the Linux specs: the launcher suite's, with the atlas in the
// container. Its commands run through `docker exec`, its handoff page is
// copied out, and this side's HTTP calls go through the helper's proxy, as
// the browser's do.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import http from 'node:http';
import path from 'node:path';
import type { Page } from '@playwright/test';
import { expect } from '../launcher/atlas';
import { container, helperInContainer, linuxScratch, linuxVault, proxyPort, vaultInContainer } from './env';

export { expect, external, items, test } from '../launcher/atlas';

type Reply = { URL: string; File: string; Error: string };

export function exec(...args: string[]): string {
  return execFileSync('docker', ['exec', container, ...args], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] });
}

// launch runs the vault's `./run launch --no-open` in the container and
// returns the address it prints.
export function launch(): string {
  return exec(`${vaultInContainer}/run`, 'launch', '--no-open').trim();
}

export function control(command: 'open' | 'status' | 'stop'): Reply {
  const reply = JSON.parse(exec(helperInContainer, 'request', command)) as Reply;
  if (reply.Error) throw new Error(reply.Error);
  return reply;
}

export function running(): boolean {
  try {
    control('status');
    return true;
  } catch {
    return false;
  }
}

export async function stopAtlas() {
  if (running()) control('stop');
  await expect.poll(running, { timeout: 15_000 }).toBe(false);
}

// handoff asks the atlas for a one-use handoff and copies its page out of
// the container. inContainer is the atlas's own file, which redeeming or
// expiring the grant deletes.
export function handoff(): { URL: string; File: string; inContainer: string } {
  const reply = control('open');
  const copy = path.join(linuxScratch, 'handoffs', path.basename(reply.File));
  fs.mkdirSync(path.dirname(copy), { recursive: true });
  fs.writeFileSync(copy, exec('cat', reply.File));
  return { URL: reply.URL, File: copy, inContainer: reply.File };
}

export function existsInContainer(file: string): boolean {
  try {
    exec('test', '-e', file);
    return true;
  } catch {
    return false;
  }
}

// open redeems a fresh handoff in page, as the browser launch does.
export async function open(page: Page, hash = ''): Promise<string> {
  launch();
  const { URL: url, File } = handoff();
  await page.goto('file://' + File);
  await page.waitForURL(url + '**');
  await page.waitForFunction(() => document.getElementById('cover-total')?.textContent?.includes('catalogue'));
  if (hash) await page.goto(url + hash);
  return url;
}

// fetchVia makes an HTTP request through the helper's proxy, with the URL
// in the request line and its own Host header, the way Chrome does.
export function fetchVia(
  url: string,
  options: { method?: string; headers?: Record<string, string>; body?: string } = {},
): Promise<{ status: number; headers: http.IncomingHttpHeaders; body: Buffer; text(): string; json(): any }> {
  const target = new URL(url);
  return new Promise((resolve, reject) => {
    const req = http.request(
      { host: '127.0.0.1', port: proxyPort, method: options.method ?? 'GET', path: target.href, headers: { Host: target.host, ...options.headers }, agent: false },
      (res) => {
        const chunks: Buffer[] = [];
        res.on('data', (chunk) => chunks.push(chunk));
        res.on('end', () => {
          const body = Buffer.concat(chunks);
          resolve({ status: res.statusCode ?? 0, headers: res.headers, body, text: () => body.toString('utf8'), json: () => JSON.parse(body.toString('utf8')) });
        });
      },
    );
    req.on('error', reject);
    req.end(options.body);
  });
}

// A state-changing call the way the page makes it: same origin and the
// dashboard's request header.
export async function post(base: string, route: string, body: unknown = {}) {
  const origin = new URL(base).origin;
  const response = await fetchVia(origin + route, {
    method: 'POST',
    headers: { Origin: origin, 'X-Svalbard-Request': '1', 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (response.status !== 200) throw new Error(`${route}: ${response.status} ${response.text()}`);
  return response.json();
}

export async function registry(base: string) {
  return (await fetchVia(new URL('/api/registry', base).href)).json() as {
    jobs: Record<string, { status: string }>;
    records: { id: string; name: string; status: string; endpoints?: string[]; resources?: string[] }[];
    terminals: number;
    version: string;
    draining: boolean;
  };
}

export async function runningRecord(base: string, name: string) {
  return (await registry(base)).records.find((r) => r.name === name && r.status === 'running');
}

// stopAll leaves the register empty of running services and re-enables
// launches, as the register's Stop all does.
export async function stopAll(base: string) {
  if ((await registry(base)).draining) await post(base, '/api/lifecycle', { action: 'resume', id: '', version: '' });
  const { version } = await registry(base);
  await post(base, '/api/lifecycle', { action: 'stop-all', id: '', version });
}

// Where the PDF reader would keep its page on a writable drive.
export const readingFile = path.join(linuxVault, '.svalbard', 'reading.json');
