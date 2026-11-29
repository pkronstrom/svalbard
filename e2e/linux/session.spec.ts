// The handoff on Linux: a second launch meets the same atlas, and a handoff
// works once and only within its minute.
import { control, existsInContainer, expect, handoff, launch, test } from './atlas';

test('a second launch reuses the running instance', async () => {
  const url = launch();
  expect(launch()).toBe(url);
  expect(control('status').URL).toBe(url);
});

test('a used handoff is refused', async ({ page }) => {
  launch();
  const reply = handoff();
  await page.goto('file://' + reply.File);
  await page.waitForURL(reply.URL);
  await expect(page).toHaveTitle('Svalbard Drive');
  expect(existsInContainer(reply.inContainer)).toBe(false);

  await page.goto('file://' + reply.File);
  await page.waitForURL(reply.URL + 'browser-launch');
  await expect(page.locator('body')).toHaveText('This launch has expired. Open the launcher again.');
});

test('a handoff not redeemed within a minute is refused', async ({ page }) => {
  test.slow();
  launch();
  const reply = handoff();
  // The grant lives one minute (lib/launcher/session.go); its file goes with it.
  await expect.poll(() => existsInContainer(reply.inContainer), { timeout: 75_000, intervals: [5_000] }).toBe(false);
  await page.goto('file://' + reply.File);
  await page.waitForURL(reply.URL + 'browser-launch');
  await expect(page.locator('body')).toHaveText('This launch has expired. Open the launcher again.');
});
