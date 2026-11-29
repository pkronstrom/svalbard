// Chat from the atlas: the Chat entry runs `./run chat-default` in the web
// terminal, which starts the drive's llama-server (the fixture's mock) with
// the drive's model and opens its chat page in the browser. The browser
// opener is a stub here, so the owner's browser stays shut; the test reads
// the address it was given and asks the server there for a reply.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fixtureVault, hostPlatform, launcherEnv, scratch } from '../support/env';
import { expect, launch, mockModelId, mockReply, open, registry, stopAtlas, test } from './atlas';

const mockServer = path.join(fixtureVault, 'bin', hostPlatform(), 'llama-server');
const stub = path.join(scratch, 'open-stub');
const opened = path.join(stub, 'opened.log');

const serverRunning = () => {
  try {
    execFileSync('pgrep', ['-f', mockServer]);
    return true;
  } catch {
    return false;
  }
};

test.beforeAll(async () => {
  // macOS's `open` is what the drive calls to show a page; the stub records it.
  fs.mkdirSync(stub, { recursive: true });
  fs.writeFileSync(path.join(stub, 'open'), `#!/bin/sh\nprintf '%s\\n' "$*" >> '${opened}'\n`, { mode: 0o755 });
  fs.rmSync(opened, { force: true });
  execFileSync(path.join(fixtureVault, 'run'), ['settings', '--reset', 'ai.context'], { env: launcherEnv() });
  // The terminal's shell inherits the atlas's PATH, so the atlas is started
  // with the stub first.
  await stopAtlas();
  launch({ PATH: `${stub}:${process.env.PATH}` });
});
test.afterAll(async () => {
  // Later specs get an atlas with the ordinary PATH.
  await stopAtlas();
});

test('Chat starts the drive\'s model server and opens its chat page', async ({ page, request }) => {
  test.setTimeout(2 * 60_000);
  const url = await open(page, '#overview');
  const intelligence = page.locator('section.register-group').filter({ has: page.getByRole('heading', { name: 'III. Intelligence' }) });
  // The installed model has its own row, offering a chat in the terminal.
  await intelligence.getByRole('link', { name: 'Open Mock Chat 4b' }).click();
  await expect(page.getByRole('region', { name: 'Mock Chat 4b' }).getByText('MODEL · 4 B')).toBeVisible();

  await page.goto(url + '#resource/local-ai/chat-default');
  const terminal = page.getByRole('region', { name: 'Chat' }).getByRole('region', { name: 'Drive terminal' });
  await expect(terminal.getByRole('code')).toHaveText('./run chat-default');
  await terminal.getByRole('button', { name: 'Start terminal' }).click();
  const screen = page.locator('#terminal-screens');
  await expect(screen).toContainText('./run chat-default');
  await expect(page.getByRole('textbox', { name: 'Drive terminal input' })).toBeFocused();
  try {
    // Run it only when the stub is the opener, never the real browser:
    // Ctrl+C drops the typed line, and the guarded one replaces it.
    await page.keyboard.press('Control+C');
    await page.keyboard.type(`command -v open | grep -q '${stub}' && ./run chat-default`);
    await page.keyboard.press('Enter');
    await expect(screen).toContainText('Context window:');
    await page.keyboard.press('Enter');
    await expect(screen).toContainText(/Starting llama-server on port \d+ with mock-chat-4B\.gguf/);
    await expect(screen).toContainText(/LLM: http:\/\/127\.0\.0\.1:\d+/, { timeout: 30_000 });
    const address = (await screen.innerText()).match(/LLM: (http:\/\/127\.0\.0\.1:\d+)/)![1];
    await expect.poll(() => fs.existsSync(opened) && fs.readFileSync(opened, 'utf8').trim()).toBe(address);

    // The server at that address is the drive's (mock) llama-server.
    // chat opens the page as soon as the server process starts, and the
    // mock takes a moment to bind.
    await expect.poll(() => fetch(address + '/health').then((r) => r.status, () => 0)).toBe(200);
    const reply = await request.post(address + '/v1/chat/completions', { data: { messages: [{ role: 'user', content: 'hello' }] } });
    expect((await reply.json()).choices[0].message.content).toBe(mockReply);
    expect(serverRunning()).toBe(true);

    // Ctrl+C ends the chat and its server.
    await page.keyboard.press('Control+C');
    await expect.poll(serverRunning, { timeout: 15_000 }).toBe(false);
  } finally {
    await terminal.getByRole('button', { name: 'Disconnect' }).click();
    await expect.poll(async () => ((await registry(url)) as unknown as { terminals: number }).terminals).toBe(0);
    await expect.poll(serverRunning, { timeout: 15_000 }).toBe(false);
  }
});

test('an installed model\'s own row starts its chat', async ({ page }) => {
  await open(page, '#resource/local-ai/' + encodeURIComponent(mockModelId));
  const terminal = page.getByRole('region', { name: 'Mock Chat 4b' }).getByRole('region', { name: 'Drive terminal' });
  await expect(terminal.getByRole('code')).toHaveText('./run ' + mockModelId);
  await expect(terminal.getByRole('button', { name: 'Start terminal' })).toBeEnabled();
});
