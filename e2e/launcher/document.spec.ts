// Reading the PDF: the document reader starts on demand, pages turn, and the
// reached page is kept on the drive for the next visit.
import fs from 'node:fs';
import { fixtureVault } from '../support/env';
import { expect, external, forgetReading, items, launch, open, readingFile, registry, stopAll, test } from './atlas';

test.beforeEach(async () => {
  await stopAll(launch());
  forgetReading();
});
test.afterAll(async () => {
  await stopAll(launch());
  forgetReading();
});

test('the PDF opens in the document reader and moves between pages', async ({ page, browser }) => {
  const url = await open(page, '#overview');
  await page.getByRole('link', { name: 'Open ' + items.who.label, exact: true }).click();
  const entry = page.getByRole('region', { name: items.who.title });
  await expect(entry.getByRole('heading', { level: 1 })).toHaveText(items.who.title);
  await expect(entry.getByRole('link', { name: 'Download original' })).toHaveAttribute('href', '/api/download?id=who-basic-emergency-care');
  const original = await page.request.get(url + 'api/download?id=who-basic-emergency-care');
  expect(original.headers()['content-disposition']).toBe('attachment; filename=WHO_Basic_Emergency_Care.pdf');
  expect((await original.body()).length).toBe(fs.statSync(`${fixtureVault}/${items.who.source}`).size);

  // The reader is served by the document server, a separate origin.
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
  await expect(reader.getByRole('button', { name: 'Previous page' })).toBeDisabled();

  await reader.getByRole('button', { name: 'Next page' }).click();
  await expect(pageNumber).toHaveValue('2');
  await pageNumber.fill('13');
  await pageNumber.press('Enter');
  await expect(pageNumber).toHaveValue('13');
  await reader.getByRole('button', { name: 'Previous page' }).click();
  await expect(pageNumber).toHaveValue('12');

  // The page reached is saved on the drive, and a later visit resumes there.
  await expect.poll(() => fs.existsSync(readingFile) && JSON.parse(fs.readFileSync(readingFile, 'utf8')), { timeout: 10_000 })
    .toMatchObject({ [items.who.source]: { chapter: 'page', block: 12 } });
  // A new browser session and a new document server keep nothing of their own.
  await stopAll(url);
  const later = await (await browser.newContext()).newPage();
  const elsewhere = external(later.context());
  await open(later, '#resource/library/who-basic-emergency-care');
  await expect(later.frameLocator('#reader-frame').getByRole('spinbutton', { name: 'Page' })).toHaveValue('12', { timeout: 30_000 });
  await later.context().close();
  expect(elsewhere).toEqual([]);
});
