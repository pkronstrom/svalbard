// Viewing a map: the entry starts the drive's map server on demand, the
// viewer lists the installed overlay, toggling it hides and shows its layers
// in MapLibre, and every tile comes from this computer.
import { expect, items, launch, open, rawRequest, runningRecord, stopAll, test } from './atlas';

// MapLibre keeps its map in a local variable. This keeps a handle on it, in
// the viewer's frame, from the first map.on() call.
const captureMap = () => {
  let library: { Map: { prototype: { on: (...args: unknown[]) => unknown } } } | undefined;
  Object.defineProperty(window, 'maplibregl', {
    configurable: true,
    get: () => library,
    set(value) {
      library = value;
      const on = value.Map.prototype.on;
      value.Map.prototype.on = function (this: unknown, ...args: unknown[]) {
        (window as unknown as { svalbardMap: unknown }).svalbardMap = this;
        return on.apply(this, args);
      };
    },
  });
};

type Layer = { id: string; source?: string };
type MapHandle = { getStyle(): { layers: Layer[] }; getLayoutProperty(id: string, name: string): string | undefined; loaded(): boolean };

test.beforeEach(async () => {
  await stopAll(launch());
});
test.afterAll(async () => {
  await stopAll(launch());
});

test('the map opens with its overlay, and the layer toggles', async ({ page }) => {
  await page.addInitScript(captureMap);
  const requests: URL[] = [];
  page.context().on('request', (request) => requests.push(new URL(request.url())));
  const url = await open(page, '#overview');

  await page.getByRole('link', { name: 'Open ' + items.waterPosts.label, exact: true }).click();
  const entry = page.getByRole('region', { name: items.waterPosts.title });
  await expect(entry.getByText('● Served')).toBeVisible({ timeout: 30_000 });
  const server = new URL((await runningRecord(url, 'maps'))!.endpoints![0]);
  expect(server.hostname).toBe('localhost');
  await expect(page.locator('#reader-frame')).toHaveAttribute('src', server.origin + '/apps/map/');

  const viewer = page.frameLocator('#reader-frame');
  const layer = viewer.getByRole('checkbox', { name: items.waterPosts.layer });
  // The input is enabled once the map has loaded its style.
  await expect(layer).toBeEnabled({ timeout: 30_000 });
  await expect(layer).toBeChecked();
  await expect(viewer.getByText('No basemap on this drive')).toBeVisible();

  const frame = page.frames().find((f) => f.url().startsWith(server.origin))!;
  const visibility = () =>
    frame.evaluate(() => {
      const map = (window as unknown as { svalbardMap: MapHandle }).svalbardMap;
      return map.getStyle().layers.filter((l) => l.source?.startsWith('archive-')).map((l) => map.getLayoutProperty(l.id, 'visibility'));
    });
  await expect.poll(visibility).toEqual(expect.arrayContaining(['visible']));
  expect(await visibility()).not.toContain('none');

  await layer.uncheck();
  await expect.poll(visibility).not.toContain('visible');
  await layer.check();
  await expect.poll(visibility).not.toContain('none');

  // The viewer, its libraries and the tiles all came from the map server.
  const fromMapServer = requests.filter((u) => u.origin === server.origin).map((u) => u.pathname);
  expect(fromMapServer).toEqual(expect.arrayContaining(['/apps/maplibre-vendor/vendor/maplibre-gl.js', '/maps/hsy-vesipostit.pmtiles']));
  const elsewhere = requests.filter((u) => /^(https?|wss?):$/.test(u.protocol) && ![new URL(url).origin, server.origin].includes(u.origin));
  expect(elsewhere.map(String)).toEqual([]);
});

// The map server shares the drive's files (driveserve): read-only, for its
// own Host names, without hidden folders or dot segments.
test('the map server is read-only and keeps hidden folders private', async ({ page, request }) => {
  const url = await open(page, '#resource/maps/hsy-vesipostit');
  await expect(page.getByRole('region', { name: items.waterPosts.title }).getByText('● Served')).toBeVisible({ timeout: 30_000 });
  const server = (await runningRecord(url, 'maps'))!.endpoints![0];
  const tiles = await request.get(new URL('/maps/hsy-vesipostit.pmtiles', server).href, { headers: { Range: 'bytes=0-6' } });
  expect(tiles.status()).toBe(206);
  expect(await tiles.text()).toBe('PMTiles');
  for (const method of ['POST', 'PUT', 'DELETE']) {
    expect((await rawRequest(server, { method, path: '/maps/hsy-vesipostit.pmtiles', body: 'x' })).status, method).toBe(405);
  }
  expect((await rawRequest(server, { path: '/maps/hsy-vesipostit.pmtiles', headers: { Host: 'evil.example' } })).status).toBe(421);
  for (const path of ['/.svalbard/actions.json', '/maps/../.svalbard/actions.json', '/%2e%2e/', '/maps/%2e%2e/manifest.yaml', '/workspace/']) {
    const response = await rawRequest(server, { path });
    expect(response.status, path).not.toBe(200);
    expect(response.body, path).not.toContain('"groups"');
  }
});
