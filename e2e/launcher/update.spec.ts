// An update while the atlas is open: what it adds is listed without a
// restart, once the page next asks the atlas what changed.
import fs from 'node:fs';
import path from 'node:path';
import { fixtureVault } from '../support/env';
import { expect, items, open, test } from './atlas';

const actions = path.join(fixtureVault, '.svalbard', 'actions.json');

test('an item an update adds is listed in the open atlas', async ({ page }) => {
  await open(page, '#overview');
  await expect(page.locator('#home-links')).toContainText(items.jqDocs.title);
  const original = fs.readFileSync(actions, 'utf8');
  try {
    // The update writes the drive's menu as an apply does: one more entry,
    // here a second way into the jq reference already on the drive.
    const menu = JSON.parse(original);
    const library = menu.groups.find((g: { items: { label: string }[] }) => g.items.some((i) => i.label === items.jqDocs.label));
    library.items.push({ ...library.items.find((i: { label: string }) => i.label === items.jqDocs.label), id: 'jq-again', label: 'jq reference, added later' });
    fs.writeFileSync(actions, JSON.stringify(menu));

    // Coming back to the tab asks at once, as after updating in the Assembly Room.
    await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
    await expect(page.locator('#home-links')).toContainText('jq reference, added later');
    await expect(page.locator('#home-links')).toContainText(items.jqDocs.title);
  } finally {
    fs.writeFileSync(actions, original);
  }
  // And what an update removes goes again.
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(page.locator('#home-links')).not.toContainText('jq reference, added later');
});
