// Reading a ZIM: opening the entry starts kiwix-serve on demand, the article
// shows in the reading view, in-archive links stay in the atlas, and the
// service register shows and stops the running reader.
import { expect, items, launch, open, registry, runningRecord, stopAll, test } from './atlas';

test.beforeEach(async () => {
  await stopAll(launch());
});
test.afterAll(async () => {
  await stopAll(launch());
});

test('a ZIM opens in the reader and its links stay inside the archive', async ({ page }) => {
  const url = await open(page, '#overview');
  expect(Object.values((await registry(url)).jobs).filter((job) => job.status === 'running')).toHaveLength(0);

  await page.getByRole('link', { name: 'Open ' + items.wikiciv.label, exact: true }).click();
  const entry = page.getByRole('region', { name: items.wikiciv.title });
  await expect(entry.getByRole('heading', { level: 1 })).toHaveText(items.wikiciv.title);
  await expect(entry.getByText('● Served')).toBeVisible({ timeout: 30_000 });

  // The archive's main page, in the atlas's own reading view.
  const article = page.locator('#archive-text');
  await expect(article.getByRole('heading', { name: 'Main Page', level: 1 })).toBeVisible();
  await expect(article).toContainText('Welcome to Wikiciv!');

  // An article link opens the linked article inside the atlas.
  await article.getByRole('link', { name: 'Charcoal', exact: true }).first().click();
  await expect(page).toHaveURL(/#resource\/library\/wikiciv\?source=wikiciv_en_all_maxi_2025-11\.zim&path=Charcoal/);
  const viewer = page.getByRole('region', { name: 'Content viewer' });
  await expect(viewer.getByRole('heading', { name: 'Charcoal', level: 1 })).toBeVisible();
  await expect(article.getByRole('heading', { name: 'Materials used' })).toBeVisible();
  await expect(article).toContainText('carbon residue');

  // Its original layout is kiwix-serve's page, on kiwix's own origin.
  const kiwix = new URL((await runningRecord(url, 'Kiwix'))!.endpoints![0]).origin;
  expect(kiwix).not.toBe(new URL(url).origin);
  await viewer.getByRole('switch', { name: 'Original layout' }).check();
  const frame = page.locator('#reader-frame');
  await expect(frame).toBeVisible();
  await expect(frame).toHaveAttribute('src', kiwix + '/content/wikiciv_en_all_maxi_2025-11/Charcoal');
  await expect(page.frameLocator('#reader-frame').locator('body')).toContainText('carbon residue');
  await viewer.getByRole('switch', { name: 'Original layout' }).uncheck();
  await expect(article).toBeVisible();

  // Back returns to the archive's main page.
  await viewer.getByRole('button', { name: 'Back' }).click();
  await expect(article.getByRole('heading', { name: 'Main Page', level: 1 })).toBeVisible();
});

test('the service register shows the running reader and stops it', async ({ page }) => {
  const url = await open(page, '#resource/library/wikiciv');
  await expect(page.locator('#archive-text').getByRole('heading', { name: 'Main Page' })).toBeVisible({ timeout: 30_000 });

  // The rail's Services button opens the activity drawer.
  const opener = page.getByRole('button', { name: 'Service activity, 1 running service' });
  await expect(opener).toBeVisible();
  await opener.click();
  const drawer = page.getByRole('dialog', { name: 'Service activity' });
  await expect(drawer.getByRole('status').first()).toHaveText('1 running service');
  const row = drawer.getByRole('listitem').filter({ hasText: 'Kiwix' });
  await expect(row).toContainText('Running');
  await expect(row).toContainText('Wikiciv');
  const record = await runningRecord(url, 'Kiwix');
  expect(record).toBeTruthy();
  await expect(row).toContainText(record!.endpoints![0].replace(/^https?:\/\//, ''));

  await row.getByRole('button', { name: 'Stop Kiwix' }).click();
  await expect(drawer.getByRole('status').first()).toHaveText(/No services running|No services have been started/);
  await expect.poll(async () => (await registry(url)).records.filter((r) => r.status === 'running')).toHaveLength(0);
  // kiwix-serve no longer answers at its address.
  await expect(fetch(record!.endpoints![0])).rejects.toThrow();

  await drawer.getByRole('button', { name: 'Close' }).click();
  await expect(drawer).toBeHidden();
  // The entry closes its reader and offers to open it again.
  const entry = page.getByRole('region', { name: items.wikiciv.title });
  await expect(page.locator('#archive-text')).toHaveCount(0);
  await expect(entry.getByText('● Served')).toHaveCount(0);
  await entry.getByRole('button', { name: 'Open', exact: true }).click();
  await expect(page.locator('#archive-text').getByRole('heading', { name: 'Main Page' })).toBeVisible({ timeout: 30_000 });
  await expect(page.getByRole('button', { name: 'Service activity, 1 running service' })).toBeVisible();
});

test('the full register lists the reader and Stop all stops it', async ({ page }) => {
  const url = await open(page, '#resource/library/devdocs-jq');
  await expect(page.getByRole('region', { name: items.jqDocs.title }).getByText('● Served')).toBeVisible({ timeout: 30_000 });
  await page.goto(url + '#services');
  const register = page.getByRole('region', { name: 'Services' });
  const row = register.getByRole('listitem').filter({ hasText: 'Kiwix' }).filter({ hasText: 'Running' });
  await expect(row).toContainText('DevDocs jq reference');
  await row.getByText('Process and activity').click();
  await expect(row).toContainText('Executable · kiwix-serve');
  page.once('dialog', (dialog) => dialog.accept());
  await register.getByRole('button', { name: 'Stop all' }).click();
  await expect(register.getByRole('status').first()).toHaveText('No services running.');
});
