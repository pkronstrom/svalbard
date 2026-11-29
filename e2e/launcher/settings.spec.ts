// The Settings entry edits the choices saved on the drive, the same ones
// `./run settings` reads, and only in a tab opened through the launcher.
import { execFileSync } from 'node:child_process';
import path from 'node:path';
import { fixtureVault, launcherEnv } from '../support/env';
import { expect, launch, open, test } from './atlas';

const settings = (...args: string[]) =>
  execFileSync(path.join(fixtureVault, 'run'), ['settings', ...args], { env: launcherEnv(), encoding: 'utf8' }).trim();

test.afterAll(() => {
  settings('--reset', 'ai.context');
});

test('a setting saved in the atlas is the drive\'s setting', async ({ page }) => {
  expect(settings('ai.context')).toBe('ask');
  await open(page, '#resource/settings/settings');
  const panel = page.getByRole('region', { name: 'Settings' });
  await expect(panel.getByRole('heading', { name: 'Local AI' })).toBeVisible();
  // The fixture's mock model is offered as the default model.
  await expect(panel.getByRole('combobox', { name: 'Default model' }).getByRole('option')).toHaveText(['ask', 'mock-chat-4B']);

  const form = panel.locator('form').filter({ has: page.getByRole('combobox', { name: 'Context size' }) });
  await form.getByRole('combobox', { name: 'Context size' }).selectOption('fast');
  await form.getByRole('button', { name: 'Save' }).click();
  await expect(form.getByRole('status')).toHaveText('Saved');
  expect(settings('ai.context')).toBe('fast');
});

test('a tab without the launch handoff can read settings but not change them', async ({ page }) => {
  await page.goto(launch() + '#resource/settings/settings');
  const panel = page.getByRole('region', { name: 'Settings' });
  await expect(panel.getByText('Open the private link printed by ./run web to edit settings.')).toBeVisible();
  await expect(panel.getByRole('combobox', { name: 'Context size' })).toBeDisabled();
  await expect(panel.getByRole('button', { name: 'Save' }).first()).toBeDisabled();
});
