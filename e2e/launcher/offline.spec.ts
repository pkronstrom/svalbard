// The atlas on a computer with no network: the fixture's atlas runs inside a
// macOS sandbox that denies every connection leaving this computer. Only the
// atlas and the processes it starts are sandboxed.
// Archives, search and the AI client all still work.
import { execFileSync, spawnSync } from 'node:child_process';
import path from 'node:path';
import { fixtureVault, launcherEnv } from '../support/env';
import { expect, items, open, runInShell, searchPaths, stopAtlas, test } from './atlas';
import { askPi } from './pi';

// Every outbound connection to an IP address is denied except to this
// computer. Denying network* altogether also denies sendfile(2), which the
// drive's file servers use, so only connections are ruled.
const offline = '(version 1)(allow default)(deny network-outbound (remote ip "*:*"))(allow network-outbound (remote ip "localhost:*"))';

test.beforeAll(async () => {
  await stopAtlas();
  execFileSync('sandbox-exec', ['-p', offline, path.join(fixtureVault, 'run'), 'launch', '--no-open'], { env: launcherEnv() });
});
test.afterAll(async () => {
  // Later specs get an atlas with the network.
  await stopAtlas();
});

test('the sandbox denies outbound connections and allows loopback', async () => {
  const outbound = spawnSync('sandbox-exec', ['-p', offline, 'curl', '-sS', '-m', '5', '-o', '/dev/null', 'http://1.1.1.1/'], { encoding: 'utf8' });
  expect(outbound.status).not.toBe(0);
  expect(outbound.stderr).toContain("Couldn't connect to server");
  const url = execFileSync(path.join(fixtureVault, 'run'), ['launch', 'status'], { env: launcherEnv(), encoding: 'utf8' }).trim();
  const loopback = spawnSync('sandbox-exec', ['-p', offline, 'curl', '-sS', '-m', '5', '-o', '/dev/null', '-w', '%{http_code}', url], { encoding: 'utf8' });
  expect(loopback.stdout).toBe('200');
});

test('the atlas\'s own processes have no network', async ({ page }) => {
  // The sb shell is a child of the sandboxed atlas.
  const screen = await runInShell(page, 'curl -sS -m 5 -o /dev/null http://1.1.1.1/');
  await expect(screen).toContainText("Couldn't connect to server");
});

test('a ZIM opens and search finds articles without the network', async ({ page }) => {
  const url = await open(page, '#overview');
  await page.getByRole('link', { name: 'Open ' + items.wikiciv.label, exact: true }).click();
  await expect(page.locator('#archive-text').getByRole('heading', { name: 'Main Page', level: 1 })).toBeVisible({ timeout: 30_000 });
  await searchPaths(page, url);
});

test('pi answers from the drive\'s model without the network', async ({ page }) => {
  test.setTimeout(2 * 60_000);
  await askPi(page);
});
