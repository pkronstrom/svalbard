// The atlas on a phone-sized touch screen: search, open results and readers
// by tapping.
import { expect, forgetReading, items, open, test } from './atlas';

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true });
// Turning a PDF page saves the position on the drive.
test.afterAll(forgetReading);

test('search and read by tapping at 390 px', async ({ page }) => {
  await open(page);
  const search = page.getByRole('searchbox', { name: 'Search the collection' });
  await search.tap();
  await search.fill('filter');
  await search.press('Enter');
  const hit = page.locator('#search-results').getByRole('link', { name: 'Water filter', exact: true });
  await hit.tap();
  const article = page.locator('#archive-text');
  await expect(article).toContainText('A water filter removes impurities', { timeout: 30_000 });
  // The article fits the screen: no sideways scrolling.
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

  await page.getByRole('button', { name: '← Results' }).tap();
  await expect(hit).toBeVisible();
});

test('open the catalogue, a ZIM and the PDF by tapping at 390 px', async ({ page }) => {
  await open(page);
  await page.getByRole('link', { name: 'Full catalogue' }).first().tap();
  await page.getByRole('link', { name: 'Open ' + items.wikiciv.label, exact: true }).tap();
  const article = page.locator('#archive-text');
  await expect(article.getByRole('heading', { name: 'Main Page', level: 1 })).toBeVisible({ timeout: 30_000 });
  await article.getByRole('link', { name: 'Charcoal', exact: true }).first().tap();
  await expect(article).toContainText('carbon residue', { timeout: 30_000 });

  await page.getByRole('navigation', { name: 'Breadcrumb' }).getByRole('link', { name: 'Catalogue', exact: true }).tap();
  await page.getByRole('link', { name: 'Open ' + items.who.label, exact: true }).tap();
  const reader = page.frameLocator('#reader-frame');
  const pageNumber = reader.getByRole('spinbutton', { name: 'Page' });
  await expect(pageNumber).toBeEnabled({ timeout: 30_000 });
  await reader.getByRole('button', { name: 'Next page' }).tap();
  await expect(pageNumber).not.toHaveValue('1');
});
