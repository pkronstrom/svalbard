// Opens a running Svalbard server in a Playwright page the way the launcher
// opens the browser: an "open" request on the instance's private socket
// returns a one-use handoff file, whose form posts the grant to the server.
import crypto from 'node:crypto';
import fs from 'node:fs';
import net from 'node:net';
import path from 'node:path';
import type { Page } from '@playwright/test';
import { launchDir } from './env';

type Reply = { URL: string; File: string; Error: string };

// socketFor mirrors lib/launcher.New:
// $SVALBARD_LAUNCH_DIR/<prefix>-<uid>/<sha256(key)[:16]>.sock.
export function socketFor(prefix: string, key: string): string {
  const digest = crypto.createHash('sha256').update(key).digest('hex').slice(0, 32);
  return path.join(launchDir, `${prefix}-${process.getuid!()}`, `${digest}.sock`);
}

// directoryKey mirrors lib/launcher.DirectoryKey: device and inode of the
// directory's real path.
export function directoryKey(dir: string): string {
  const st = fs.statSync(fs.realpathSync(dir), { bigint: true });
  return `${st.dev}/${st.ino}`;
}

export const configuratorSocket = () => socketFor('svalbard-configurator', 'configurator');
export const desktopSocket = (vault: string) => socketFor('svalbard-desktop', directoryKey(vault));

export function request(socket: string, command: 'open' | 'status' | 'stop' | `open ${string}`): Promise<Reply> {
  return new Promise((resolve, reject) => {
    const conn = net.connect(socket);
    let data = '';
    conn.setTimeout(3000, () => conn.destroy(new Error(`no answer on ${socket}`)));
    conn.on('connect', () => conn.write(command + '\n'));
    conn.on('data', (chunk) => (data += chunk));
    conn.on('error', reject);
    conn.on('end', () => {
      try {
        const reply = JSON.parse(data) as Reply;
        if (reply.Error) reject(new Error(reply.Error));
        else resolve(reply);
      } catch (err) {
        reject(err);
      }
    });
  });
}

export async function running(socket: string): Promise<boolean> {
  try {
    await request(socket, 'status');
    return true;
  } catch {
    return false;
  }
}

// openIn redeems a fresh handoff in page and waits for the server's page.
export async function openIn(page: Page, socket: string): Promise<string> {
  const reply = await request(socket, 'open');
  await page.goto('file://' + reply.File);
  await page.waitForURL(reply.URL + '**');
  return reply.URL;
}
