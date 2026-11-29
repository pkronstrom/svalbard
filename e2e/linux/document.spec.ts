// Reading the PDF from a read-only Linux drive: the document reader starts
// on demand and pages turn; the drive cannot keep the reached page, so the
// atlas keeps it for this visit.
import fs from 'node:fs';
import { linuxVault } from './env';
import { expect, fetchVia, items, launch, open, readingFile, registry, stopAll, test } from './atlas';

test.beforeEach(async () => {
  await stopAll(launch());
});
test.afterAll(async () => {
  await stopAll(launch());
});

test('the PDF opens in the document reader and moves between pages', async ({ page }) => {
  const url = await open(page, '#overview');
  await page.getByRole('link', { name: 'Open ' + items.who.label, exact: true }).click();
  const entry = page.getByRole('region', { name: items.who.title });
  await expect(entry.getByRole('heading', { level: 1 })).toHaveText(items.who.title);
  const original = await fetchVia(url + 'api/download?id=who-basic-emergency-care');
  expect(original.headers['content-disposition']).toBe('attachment; filename=WHO_Basic_Emergency_Care.pdf');
  expect(original.body.length).toBe(fs.statSync(`${linuxVault}/${items.who.source}`).size);

  const frame = page.locator('#reader-frame');
  await expect(frame).toHaveAttribute('src', /^http:\/\/127\.0\.0\.1:\d+\/\.svalbard-reader\/\?file=%2FWHO_Basic_Emergency_Care\.pdf/, { timeout: 30_000 });
  expect(new URL((await frame.getAttribute('src'))!).origin).not.toBe(new URL(url).origin);
  const record = (await registry(url)).records.find((r) => r.status === 'running' && r.resources?.includes(items.who.label));
  expect(record).toMatchObject({ name: 'documents', status: 'running' });

  const reader = page.frameLocator('#reader-frame');
  const pageNumber = reader.getByRole('spinbutton', { name: 'Page' });
  await expect(pageNumber).toBeEnabled({ timeout: 30_000 });
  await expect(pageNumber).toHaveValue('1');
  await expect(reader.locator('#total')).toHaveText(/240/);
  await reader.getByRole('button', { name: 'Next page' }).click();
  await expect(pageNumber).toHaveValue('2');
  await pageNumber.fill('13');
  await pageNumber.press('Enter');
  await expect(pageNumber).toHaveValue('13');
  await reader.getByRole('button', { name: 'Previous page' }).click();
  await expect(pageNumber).toHaveValue('12');

  // The drive is read-only: the atlas says so and writes nothing.
  const saved = await fetchVia(url + 'api/reading?source=' + encodeURIComponent(items.who.source), {
    method: 'POST',
    headers: { Origin: new URL(url).origin, 'X-Svalbard-Request': '1', 'Content-Type': 'application/json' },
    body: JSON.stringify({ chapter: 'page', block: 12 }),
  });
  expect(saved.status).toBe(409);
  expect(saved.text()).toContain('This drive is read-only');
  expect(fs.existsSync(readingFile)).toBe(false);

  // Coming back to the document in the same visit resumes there.
  await page.goto(url + '#overview');
  await page.getByRole('link', { name: 'Open ' + items.who.label, exact: true }).click();
  await expect(page.frameLocator('#reader-frame').getByRole('spinbutton', { name: 'Page' })).toHaveValue('12', { timeout: 30_000 });
});

// The read-only answer says the position stays in this browser.
test('a reload keeps the PDF page in this browser', async ({ page }) => {
  const url = await open(page, '#resource/library/who-basic-emergency-care');
  const pageNumber = page.frameLocator('#reader-frame').getByRole('spinbutton', { name: 'Page' });
  await expect(pageNumber).toBeEnabled({ timeout: 30_000 });
  await pageNumber.fill('7');
  await pageNumber.press('Enter');
  await expect(pageNumber).toHaveValue('7');
  // Past the atlas's 1.5 s save delay.
  await page.waitForTimeout(2_500);
  await page.reload();
  await page.waitForURL(url + '**');
  await expect(page.frameLocator('#reader-frame').getByRole('spinbutton', { name: 'Page' })).toHaveValue('7', { timeout: 30_000 });
});
