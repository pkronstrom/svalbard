// The atlas of a Linux vault, mounted read-only, opens through the launcher
// handoff and lists the vault's content.
import { exec, expect, items, open, test } from './atlas';
import { vaultInContainer } from './env';

test('the front page lists the vault\'s items', async ({ page }) => {
  expect(() => exec('touch', `${vaultInContainer}/.svalbard/write-test`), 'the vault is mounted read-only').toThrow(/Read-only file system/);
  await open(page, '#overview');
  await expect(page).toHaveTitle('Svalbard Drive');
  for (const item of [items.wikiciv, items.jqDocs, items.who]) {
    await expect(page.getByRole('link', { name: 'Open ' + item.label, exact: true })).toBeVisible();
  }
});
