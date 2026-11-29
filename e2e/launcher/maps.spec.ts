// Maps in the atlas: a map entry opens the Maps view with its layer shown,
// the margin becomes the layer panel, toggling a layer hides and shows it in
// MapLibre, a tapped place gets a card, and every file comes from the atlas.
import { expect, items, launch, open, rawRequest, socket, test } from './atlas';
import { request as control } from '../support/handoff';

// MapLibre keeps its map in a module variable. This keeps a handle on it
// from the first map.on() call.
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
type MapHandle = {
  getStyle(): { layers: Layer[] };
  getLayoutProperty(id: string, name: string): string | undefined;
  queryRenderedFeatures(options: { layers: string[] }): { geometry: { coordinates: [number, number] } }[];
  project(lngLat: [number, number]): { x: number; y: number };
  jumpTo(options: { center: [number, number]; zoom: number }): void;
  once(event: string, listener: () => void): void;
};
const overlayVisibility = () => {
  const map = (window as unknown as { svalbardMap: MapHandle }).svalbardMap;
  // The water posts are the fixture's only layer, so the first tile source.
  return map.getStyle().layers.filter((l) => l.source === 'layer-0').map((l) => map.getLayoutProperty(l.id, 'visibility'));
};

test('a map entry opens the Maps view with its layer, and the layer toggles', async ({ page }) => {
  await page.addInitScript(captureMap);
  const requests: URL[] = [];
  page.context().on('request', (request) => requests.push(new URL(request.url())));
  const url = await open(page, '#overview');

  await page.getByRole('link', { name: 'Open ' + items.waterPosts.label, exact: true }).click();
  await expect(page).toHaveURL(/#maps/);
  await expect(page.getByRole('link', { name: 'Maps' }).first()).toBeVisible();
  const panel = page.getByRole('region', { name: 'Map tools' });
  const layer = panel.getByRole('checkbox', { name: items.waterPosts.layer });
  await expect(layer).toBeChecked({ timeout: 30_000 });
  // The fixture has no basemap, and the panel says how to add one.
  await expect(panel.getByText('No basemap on this drive')).toBeVisible();
  await expect(panel.getByText(items.waterPosts.size)).toBeVisible();

  await expect.poll(() => page.evaluate(overlayVisibility), { timeout: 30_000 }).toEqual(expect.arrayContaining(['visible']));
  await layer.uncheck();
  await expect.poll(() => page.evaluate(overlayVisibility)).not.toContain('visible');
  await panel.getByRole('button', { name: 'Show all overlays' }).click();
  await expect(layer).toBeChecked();
  await expect.poll(() => page.evaluate(overlayVisibility)).not.toContain('none');

  // The library, the layer list and the tiles all came from the atlas.
  const origin = new URL(url).origin;
  const paths = requests.filter((u) => u.origin === origin).map((u) => u.pathname);
  expect(paths).toEqual(expect.arrayContaining(['/api/maps', '/map-vendor/maplibre-gl.js', '/map-vendor/pmtiles.js', '/map-tiles/hsy-vesipostit.pmtiles']));
  expect(requests.filter((u) => /^(https?|wss?):$/.test(u.protocol) && u.origin !== origin).map(String)).toEqual([]);

  // Leaving Maps gives the margin back to the catalogue.
  await page.goBack();
  await expect(page).toHaveURL(/#overview/);
  await expect(panel).toBeHidden();
  await expect(page.getByRole('navigation', { name: 'Collections' })).toBeVisible();
});

test('a tapped water post shows its card with coordinates', async ({ page }) => {
  await page.addInitScript(captureMap);
  await open(page, '#maps?layer=hsy-vesipostit');
  await expect(page.getByRole('region', { name: 'Map tools' }).getByRole('checkbox', { name: items.waterPosts.layer })).toBeChecked({ timeout: 30_000 });
  const point = await page.evaluate(async () => {
    const map = (window as unknown as { svalbardMap: MapHandle }).svalbardMap;
    const ids = map.getStyle().layers.filter((l) => l.source === 'layer-0').map((l) => l.id);
    let post = map.queryRenderedFeatures({ layers: ids })[0];
    for (let i = 0; !post && i < 50; i++) {
      await new Promise((r) => setTimeout(r, 200));
      post = map.queryRenderedFeatures({ layers: ids })[0];
    }
    map.jumpTo({ center: post.geometry.coordinates, zoom: 15 });
    await new Promise<void>((r) => map.once('idle', r));
    return map.project(post.geometry.coordinates);
  });
  const canvas = page.locator('#maps-canvas canvas');
  const box = (await canvas.boundingBox())!;
  await page.mouse.click(box.x + point.x, box.y + point.y);
  const card = page.locator('.map-card');
  await expect(card).toContainText(items.waterPosts.layer, { ignoreCase: true });
  await expect(card).toContainText('ETRS-TM35FIN');
  await expect(card).toContainText(/60\.\d{5}° N/);
});

test('a launch can open the atlas at Maps', async ({ page }) => {
  launch();
  const reply = await control(socket(), 'open maps');
  await page.goto('file://' + reply.File);
  await page.waitForURL(reply.URL + '#maps**');
  await expect(page.getByRole('region', { name: 'Map tools' })).toBeVisible({ timeout: 30_000 });
});

// The atlas serves tile archives from maps/ only, with byte ranges, and the
// MapLibre bundle by name; it writes nothing.
test('map files come from maps/ and the MapLibre bundle only', async ({ page, request }) => {
  const url = await open(page);
  const tiles = await request.get(new URL('/map-tiles/hsy-vesipostit.pmtiles', url).href, { headers: { Range: 'bytes=0-6' } });
  expect(tiles.status()).toBe(206);
  expect(await tiles.text()).toBe('PMTiles');
  for (const method of ['POST', 'PUT', 'DELETE']) {
    expect((await rawRequest(url, { method, path: '/map-tiles/hsy-vesipostit.pmtiles', body: 'x' })).status, method).toBeGreaterThanOrEqual(400);
  }
  expect((await rawRequest(url, { path: '/map-tiles/hsy-vesipostit.pmtiles', headers: { Host: 'evil.example' } })).status).toBe(403);
  for (const path of ['/map-tiles/..%2F.svalbard%2Factions.json', '/map-tiles/%2e%2e/manifest.yaml', '/map-tiles/.hidden.pmtiles',
    '/map-vendor/..%2F..%2F..%2Fmanifest.yaml', '/map-vendor/other.js', '/map-tiles/../manifest.yaml']) {
    const response = await rawRequest(url, { path });
    expect(response.status, path).not.toBe(200);
    expect(response.body, path).not.toContain('"groups"');
  }
});
