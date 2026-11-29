// The front page and catalogue list what the vault holds, in the drive
// menu's groups, with sizes, and nothing else.
import { expect, items, open, test } from './atlas';

test('the cover indexes only the installed collections', async ({ page }) => {
  await open(page);
  const index = page.getByRole('navigation', { name: 'Index' });
  // Reading room: two ZIMs and the PDF; Atlas: the water-post map;
  // Intelligence: the pi client, Chat and the (mock) model. Tools and
  // Settings are the drive's own entries. No apps, libraries or datasets are
  // installed, so none are offered.
  await expect(index.getByRole('listitem')).toHaveText([
    /^Reading room\s*03/,
    /^Atlas\s*01/,
    /^Intelligence\s*03/,
    /^Tools\s*06/,
    /^Settings\s*01/,
  ]);
  await expect(page.getByRole('status').filter({ hasText: 'in the catalogue' })).toHaveText('14 entries in the catalogue');
});

test('the catalogue lists each kind of installed item with its format and size', async ({ page }) => {
  await open(page);
  await page.getByRole('link', { name: 'Full catalogue' }).first().click();
  const catalogue = page.getByRole('region', { name: 'Catalogue' });
  await expect(catalogue.getByRole('heading', { level: 2 })).toHaveText([
    /^I\.\s*Reading room$/,
    /^II\.\s*Atlas$/,
    /^III\.\s*Intelligence$/,
    /^IV\.\s*Tools$/,
    /^V\.\s*Settings$/,
  ]);
  const group = (name: string) => page.locator('section.register-group').filter({ has: page.getByRole('heading', { name }) });

  // The Reading room holds exactly the vault's content, under the menu's subheadings.
  const reading = group('I. Reading room');
  await expect(reading.getByRole('heading', { level: 3 })).toHaveText(['Archives', 'Documents']);
  await expect(reading.getByRole('link')).toHaveCount(3);
  for (const [section, item, format] of [
    [reading, items.jqDocs, 'ZIM'],
    [reading, items.wikiciv, 'ZIM'],
    [reading, items.who, 'PDF'],
    [group('II. Atlas'), items.waterPosts, 'MAP'],
    [group('III. Intelligence'), items.pi, 'CLI'],
  ] as const) {
    const row = section.getByRole('link', { name: 'Open ' + item.label, exact: true });
    await expect(row.getByRole('heading')).toHaveText(item.title);
    await expect(row).toContainText(format + item.size);
  }
  await expect(group('II. Atlas').getByRole('link')).toHaveCount(1);
  await expect(group('III. Intelligence').getByRole('heading', { level: 4 })).toHaveText(['pi', 'Chat', 'Mock Chat 4b']);

  // The format filter narrows the register to the archives.
  await page.getByRole('combobox', { name: 'Format' }).selectOption('ZIM');
  await expect(catalogue.getByRole('status').first()).toHaveText('2 entries');
  await expect(catalogue.getByRole('link', { name: /^Open / })).toHaveText([/DevDocs jq reference/, /Wikiciv/]);
});

// jq is a command-line tool: the menu builder gives it no row of its own
// (host/cli/internal/toolkit/toolkit.go, "Nothing to run means no row").
// The sb shell entry is where the catalogue offers it.
test('the jq tool is reached through the sb shell entry, not a row of its own', async ({ page }) => {
  await open(page, '#overview');
  const catalogue = page.getByRole('region', { name: 'Catalogue' });
  await expect(catalogue.getByRole('link', { name: 'Open jq', exact: true })).toHaveCount(0);
  const tools = page.locator('section.register-group').filter({ has: page.getByRole('heading', { name: 'IV. Tools' }) });
  await expect(tools.getByRole('heading', { level: 3 })).toHaveText(['Sharing', 'Drive', 'Development']);
  await expect(tools.getByRole('link', { name: 'Open Activate sb shell' })).toContainText('Open a temporary shell with drive commands available.');
});

test('the front page at desktop and phone widths', async ({ page }, testInfo) => {
  const url = await open(page);
  for (const width of [1440, 390]) {
    await page.setViewportSize({ width, height: width > 400 ? 900 : 844 });
    await page.goto(url + '#cover');
    await expect(page.getByRole('heading', { name: 'Svalbard', level: 1 })).toBeVisible();
    // The masthead keeps the name on one line and inside the page at both widths.
    const masthead = await page.locator('#masthead').evaluate((heading) => {
      const range = document.createRange();
      range.selectNodeContents(heading);
      const lines = new Set([...range.getClientRects()].map((rect) => Math.round(rect.top)));
      return { lines: lines.size, overflow: heading.scrollWidth > heading.clientWidth || heading.getBoundingClientRect().right > innerWidth };
    });
    expect(masthead, `masthead at ${width} px`).toEqual({ lines: 1, overflow: false });
    const file = testInfo.outputPath(`front-page-${width}.png`);
    await page.screenshot({ path: file, fullPage: true });
    await testInfo.attach(`front-page-${width}`, { path: file, contentType: 'image/png' });
  }
});
