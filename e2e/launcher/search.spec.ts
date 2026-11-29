// Searching the vault's keyword index from the atlas, and opening results in
// the right archive article or PDF page.
import { expect, forgetReading, items, launch, open, stopAll, test } from './atlas';

test.beforeEach(async () => {
  await stopAll(launch());
});
test.afterAll(async () => {
  await stopAll(launch());
  forgetReading();
});

test('a search finds articles in both ZIMs and opens one in the reader', async ({ page }) => {
  await open(page);
  // The cover's search box leads to the search page.
  await page.getByRole('searchbox', { name: 'Search the collection' }).fill('filter');
  await page.getByRole('searchbox', { name: 'Search the collection' }).press('Enter');
  await expect(page).toHaveURL(/#search\?q=filter$/);
  const panel = page.getByRole('region', { name: 'Search the vault' });
  await expect(panel.getByRole('searchbox', { name: 'Search the vault' })).toHaveValue('filter');

  const results = panel.locator('#search-results');
  await expect(results.getByRole('link', { name: 'Water filter', exact: true })).toBeVisible();
  await expect(results.getByRole('link', { name: 'jq Documentation', exact: true })).toBeVisible();
  // Each hit names its source by the catalogue entry's title.
  await expect(results.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'Water filter', exact: true }) }).locator('p.quiet')).toHaveText('Wikiciv');
  await expect(results.getByRole('listitem').filter({ has: page.getByRole('link', { name: 'jq Documentation', exact: true }) }).locator('p.quiet')).toHaveText(items.jqDocs.title);
  await expect(panel.getByRole('status').first()).toHaveText(/\d+ articles?$/);

  await results.getByRole('link', { name: 'Water filter', exact: true }).click();
  const viewer = page.getByRole('region', { name: 'Content viewer' });
  await expect(viewer.getByRole('heading', { name: 'Water filter', level: 1 })).toBeVisible();
  await expect(page.locator('#archive-text')).toContainText('A water filter removes impurities', { timeout: 30_000 });

  // Results returns to the same list.
  await viewer.getByRole('button', { name: '← Results' }).click();
  await expect(page).toHaveURL(/#search\?q=filter$/);
  await expect(results.getByRole('link', { name: 'Water filter', exact: true })).toBeVisible();

  // The jq reference's result opens in its own archive.
  await results.getByRole('link', { name: 'jq Documentation', exact: true }).click();
  await expect(page).toHaveURL(/#resource\/library\/devdocs-jq\?source=devdocs_en_jq_2026-10\.zim/);
  // DevDocs pages have no reading view, so the original layout shows.
  await expect(page.getByRole('switch', { name: 'Original layout' })).toBeChecked({ timeout: 30_000 });
  await expect(page.locator('#reader-frame')).toHaveAttribute('src', /^http:\/\/localhost:\d+\/content\/devdocs_en_jq_2026-10\/index$/);
  await expect(page.frameLocator('#reader-frame').locator('body')).toContainText('jq filters run on a stream of JSON data');
});

test('a search finds a page of the PDF and opens the document there', async ({ page }) => {
  const url = await open(page, '#search');
  const panel = page.getByRole('region', { name: 'Search the vault' });
  await panel.getByRole('searchbox', { name: 'Search the vault' }).fill('triage');
  await panel.getByRole('button', { name: 'Search' }).click();

  // The vault's own entries match too: the PDF's description names triage.
  await expect(panel.getByRole('region', { name: 'In this vault' }).getByRole('link', { name: 'Open WHO Basic Emergency Care' })).toBeVisible();
  const hit = panel.locator('#search-results').getByRole('link', { name: 'WHO Basic Emergency Care, p. 13' });
  await expect(hit).toBeVisible();
  await expect(panel.locator('#search-results').getByRole('listitem').filter({ has: page.getByRole('link', { name: 'WHO Basic Emergency Care, p. 13' }) }).locator('p.quiet')).toHaveText(items.who.title);
  await hit.click();

  await expect(page.getByRole('region', { name: 'Content viewer' }).getByRole('heading', { name: 'WHO Basic Emergency Care, p. 13' })).toBeVisible();
  const frame = page.locator('#reader-frame');
  await expect(frame).toHaveAttribute('src', /\.svalbard-reader\/\?file=%2FWHO_Basic_Emergency_Care\.pdf%23page%3D13$/, { timeout: 30_000 });
  await expect(page.frameLocator('#reader-frame').getByRole('spinbutton', { name: 'Page' })).toHaveValue('13', { timeout: 30_000 });
  expect(new URL((await frame.getAttribute('src'))!).origin).not.toBe(new URL(url).origin);
});

test('a search with no matches says so', async ({ page }) => {
  await open(page, '#search?q=zqxjvwk');
  const panel = page.getByRole('region', { name: 'Search the vault' });
  await expect(panel.getByRole('status').first()).toHaveText('0 items · 0 articles');
  await expect(panel.locator('#search-articles-status')).toHaveText('No matching articles or documents.');
});
