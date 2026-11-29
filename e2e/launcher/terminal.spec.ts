// Terminal entries: the page shows the command an entry runs, offers the
// shell only to a tab opened through the launcher, and the sb shell reaches
// the drive's tools.
import fs from 'node:fs';
import { fixtureVault } from '../support/env';
import { expect, launch, open, registry, runInShell, test } from './atlas';

test('a terminal entry shows its command and a terminal to run it in', async ({ page }) => {
  await open(page, '#resource/tools/verify-checksums');
  const entry = page.getByRole('region', { name: 'Verify checksums' });
  await expect(entry.getByRole('heading', { level: 1 })).toHaveText('Verify checksums');
  const terminal = entry.getByRole('region', { name: 'Drive terminal' });
  await expect(terminal.getByRole('code')).toHaveText('./run verify-checksums');
  await expect(terminal.getByRole('button', { name: 'Start terminal' })).toBeEnabled();
  await expect(terminal.getByLabel('Private launch link')).toBeHidden();
});

test('a terminal entry runs its command in the page\'s terminal', async ({ page }) => {
  const url = await open(page, '#resource/tools/verify-checksums');
  const terminal = page.getByRole('region', { name: 'Drive terminal' });
  await terminal.getByRole('button', { name: 'Start terminal' }).click();
  const screen = page.locator('#terminal-screens');
  // The command is typed in for the user, who runs it with Enter.
  await expect(screen).toContainText('./run verify-checksums');
  await expect(page.getByRole('textbox', { name: 'Drive terminal input' })).toBeFocused();
  try {
    await page.keyboard.press('Enter');
    await expect(screen).toContainText('OK       zim/wikiciv_en_all_maxi_2025-11.zim');
    await expect(screen).toContainText(/Passed: \d+\s+Failed: 0\s+Missing: 0/);
  } finally {
    await terminal.getByRole('button', { name: 'Disconnect' }).click();
    await expect.poll(async () => ((await registry(url)) as unknown as { terminals: number }).terminals).toBe(0);
  }
});

test('a tab opened without the launch handoff cannot start a terminal', async ({ page }) => {
  const url = launch();
  await page.goto(url + '#resource/tools/verify-checksums');
  const terminal = page.getByRole('region', { name: 'Drive terminal' });
  await expect(terminal.getByLabel('Private launch link')).toBeVisible();
  await expect(terminal.getByRole('button', { name: 'Start terminal' })).toBeHidden();
  // A link from another session is refused.
  await terminal.getByLabel('Private launch link').fill(url + '#terminal-key=NOTTHEKEY');
  await terminal.getByRole('button', { name: 'Unlock terminal' }).click();
  await expect(terminal.getByRole('status').filter({ hasText: 'private link' })).toHaveText('Use the private link printed by the current ./run web session.');
});

test('the sb shell opens in the vault with the drive command', async ({ page }) => {
  const screen = await runInShell(page, 'pwd; command -v sb');
  await expect(screen).toContainText(fs.realpathSync(fixtureVault));
  await expect(screen).toContainText(/svalbard-shell-[^/]+\/sb/);
});

// The drive's own programs come first, as ./activate puts them.
test('the sb shell puts the drive\'s jq on the PATH and runs it', async ({ page }) => {
  const screen = await runInShell(page, `command -v jq; echo '{"a":41}' | jq '.a+1'`);
  await expect(screen).toContainText(fixtureVault + '/bin/');
  // 42 appears only as jq's output, never in the typed command.
  await expect(screen).toContainText(/^42\s*$/m);
});
