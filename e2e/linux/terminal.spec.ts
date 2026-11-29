// The sb shell in the Linux container opens in the vault and runs the
// vault's Linux jq.
import { expect, open, registry, test } from './atlas';
import { vaultInContainer } from './env';

test('the sb shell runs the vault\'s Linux jq', async ({ page }) => {
  const url = await open(page, '#resource/tools/activate-shell');
  const terminal = page.getByRole('region', { name: 'Drive terminal' });
  const terminals = async () => (await registry(url)).terminals;
  await terminal.getByRole('button', { name: 'Start sb shell' }).click();
  await expect(terminal.getByRole('button', { name: 'Disconnect' })).toBeVisible();
  await expect.poll(terminals).toBe(1);
  try {
    await expect(page.getByRole('textbox', { name: 'Drive terminal input' })).toBeFocused();
    await page.keyboard.type(`pwd; command -v jq; echo '{"a":41}' | jq '.a+1'; printf 'sb-%s\\n' done\n`);
    const screen = page.locator('#terminal-screens');
    await expect(screen).toContainText('sb-done');
    await expect(screen).toContainText(`${vaultInContainer}/bin/linux-arm64/jq`);
    // 42 appears only as jq's output, never in the typed command.
    await expect(screen).toContainText(/^42\s*$/m);
  } finally {
    await terminal.getByRole('button', { name: 'Disconnect' }).click();
    await expect.poll(terminals).toBe(0);
  }
});
