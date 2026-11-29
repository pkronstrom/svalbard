// The pi path from the atlas, shared by the AI spec and the no-network spec:
// the pi entry runs `./run pi` in the web terminal, which starts the drive's
// llama-server (the fixture's mock) with the drive's model and connects pi
// to it. A prompt gets the mock's reply, and leaving pi stops the server.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import type { Page } from '@playwright/test';
import { fixtureVault, hostPlatform, launcherEnv } from '../support/env';
import { expect, items, mockReply, open, registry } from './atlas';

const runtime = path.join(fixtureVault, '.svalbard', 'runtime', 'pi');
const mockServer = path.join(fixtureVault, 'bin', hostPlatform(), 'llama-server');

const serverRunning = () => {
  try {
    execFileSync('pgrep', ['-f', mockServer]);
    return true;
  } catch {
    return false;
  }
};

export async function askPi(page: Page) {
  // The context question appears only while ai.context is "ask", the default.
  execFileSync(path.join(fixtureVault, 'run'), ['settings', '--reset', 'ai.context'], { env: launcherEnv() });
  const url = await open(page, '#overview');
  await page.getByRole('link', { name: 'Open ' + items.pi.label, exact: true }).click();
  const entry = page.getByRole('region', { name: items.pi.title });
  await expect(entry.getByText('Launch the pi coding agent against local models')).toBeVisible();
  const terminal = entry.getByRole('region', { name: 'Drive terminal' });
  await expect(terminal.getByRole('code')).toHaveText('./run pi');

  // Start terminal opens a shell in the vault with the command typed in.
  await terminal.getByRole('button', { name: 'Start terminal' }).click();
  const screen = page.locator('#terminal-screens');
  await expect(screen).toContainText('./run pi');
  await expect(page.getByRole('textbox', { name: 'Drive terminal input' })).toBeFocused();
  try {
    await page.keyboard.press('Enter');
    // The context size is asked while ai.context is "ask"; Enter takes Auto.
    await expect(screen).toContainText('Context window:');
    await page.keyboard.press('Enter');
    await expect(screen).toContainText('Starting llama-server with mock-chat-4B');
    await expect(screen).toContainText('Launching pi against mock-chat-4B', { timeout: 30_000 });
    expect(fs.readFileSync(path.join(runtime, 'llama-server.log'), 'utf8')).toContain('mock-llama-server: "GET /health');

    // pi starts straight away: the drive declines the host's project files
    // for it instead of asking whether to trust the vault folder.
    await expect(screen).toContainText('(svalbard) mock-chat-4B', { timeout: 30_000 });
    await expect(screen).not.toContainText('Trust project folder?');

    await page.keyboard.type('Say hello to the fixture');
    await page.keyboard.press('Enter');
    await expect(screen).toContainText(mockReply, { timeout: 30_000 });
    expect(fs.readFileSync(path.join(runtime, 'llama-server.log'), 'utf8')).toContain('"POST /v1/chat/completions');

    // Leaving pi stops the model server it started.
    expect(serverRunning()).toBe(true);
    await page.keyboard.press('Control+D');
    await expect.poll(serverRunning, { timeout: 15_000 }).toBe(false);
  } finally {
    await terminal.getByRole('button', { name: 'Disconnect' }).click();
    await expect.poll(async () => ((await registry(url)) as unknown as { terminals: number }).terminals).toBe(0);
    await expect.poll(serverRunning, { timeout: 15_000 }).toBe(false);
  }
}
