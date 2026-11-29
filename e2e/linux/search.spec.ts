// Keyword search on a read-only Linux drive, whose index opens immutable,
// finds articles in a ZIM and pages of the PDF, and opens each hit where it
// belongs.
import { expect, items, launch, open, stopAll, test } from './atlas';

test.beforeEach(async () => {
  await stopAll(launch());
});
test.afterAll(async () => {
  await stopAll(launch());
});

test('a search finds a ZIM article and opens it in the reader', async ({ page }) => {
  await open(page, '#search?q=filter');
  const panel = page.getByRole('region', { name: 'Search the vault' });
  const results = panel.locator('#search-results');
  await expect(results.getByRole('link', { name: 'Water filter', exact: true })).toBeVisible();
  await expect(results.getByRole('link', { name: 'jq Documentation', exact: true })).toBeVisible();
  await expect(results.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'Water filter', exact: true }) }).locator('p.quiet')).toHaveText(items.wikiciv.title);

  await results.getByRole('link', { name: 'Water filter', exact: true }).click();
  const viewer = page.getByRole('region', { name: 'Content viewer' });
  await expect(viewer.getByRole('heading', { name: 'Water filter', level: 1 })).toBeVisible();
  await expect(page.locator('#archive-text')).toContainText('A water filter removes impurities', { timeout: 30_000 });
});

test('a search finds a page of the PDF and opens the document there', async ({ page }) => {
  await open(page, '#search?q=triage');
  const panel = page.getByRole('region', { name: 'Search the vault' });
  const hit = panel.locator('#search-results').getByRole('link', { name: 'WHO Basic Emergency Care, p. 13' });
  await expect(hit).toBeVisible();
  await hit.click();
  await expect(page.getByRole('region', { name: 'Content viewer' }).getByRole('heading', { name: 'WHO Basic Emergency Care, p. 13' })).toBeVisible();
  await expect(page.locator('#reader-frame')).toHaveAttribute('src', /\.svalbard-reader\/\?file=%2FWHO_Basic_Emergency_Care\.pdf%23page%3D13$/, { timeout: 30_000 });
  await expect(page.frameLocator('#reader-frame').getByRole('spinbutton', { name: 'Page' })).toHaveValue('13', { timeout: 30_000 });
});
