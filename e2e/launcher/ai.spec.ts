// An AI client from the atlas: pi answers from the drive's (mock) model in
// the web terminal (see pi.ts).
import { test } from './atlas';
import { askPi } from './pi';

test('pi answers from the drive\'s model in the web terminal', async ({ page }) => {
  test.setTimeout(2 * 60_000);
  await askPi(page);
});
