// Maps in the atlas: a map entry opens the Maps view with its layer shown,
// the margin becomes the layer panel, toggling a layer hides and shows it in
// MapLibre, a tapped place gets a card, and every file comes from the atlas.
import fs from 'node:fs';
import path from 'node:path';
import type { Page } from '@playwright/test';
import { expect, items, launch, open, rawRequest, socket, test } from './atlas';
import { request as control } from '../support/handoff';
import { fixtureVault } from '../support/env';

const collections = path.join(fixtureVault, 'workspace', 'maps');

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

// tapWaterPost centres the map on one of the fixture's water posts and taps it.
async function tapWaterPost(page: Page) {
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
}

test('a tapped water post shows its card with coordinates', async ({ page }) => {
  await page.addInitScript(captureMap);
  await open(page, '#maps?layer=hsy-vesipostit');
  await tapWaterPost(page);
  const card = page.locator('.map-card');
  await expect(card).toContainText(items.waterPosts.layer, { ignoreCase: true });
  await expect(card).toContainText('ETRS-TM35FIN');
  await expect(card).toContainText(/60\.\d{5}° N/);
});

// Pins are GeoJSON in the drive's workspace/maps/, where assistants and
// other tools read them too.
test('a pinned place is saved to the workspace and is there after a reload', async ({ page }) => {
  fs.rmSync(collections, { recursive: true, force: true });
  await page.addInitScript(captureMap);
  const url = await open(page, '#maps?layer=hsy-vesipostit');
  await tapWaterPost(page);
  await page.locator('.map-card').getByRole('button', { name: '⚑ Pin' }).click();
  await expect(page.getByRole('tab', { name: 'Pins' })).toHaveAttribute('aria-selected', 'true');
  const name = page.getByRole('textbox', { name: 'Pin name' });
  await expect(name).toBeFocused();
  await name.fill('Water stop');
  await name.press('Tab');
  await expect.poll(() => fs.existsSync(path.join(collections, 'Pins.geojson')) && fs.readFileSync(path.join(collections, 'Pins.geojson'), 'utf8')).toContain('"Water stop"');
  const saved = JSON.parse(fs.readFileSync(path.join(collections, 'Pins.geojson'), 'utf8'));
  expect(saved.features[0].geometry.type).toBe('Point');
  expect(saved.features[0].properties.layer).toBe(items.waterPosts.layer);

  await page.goto(url + '#maps');
  await page.reload();
  await page.getByRole('tab', { name: 'Pins' }).click();
  await expect(page.getByRole('region', { name: 'Map tools' })).toContainText('1 item');
  await page.getByRole('button', { name: 'Pins', exact: true }).click();
  await expect(page.getByRole('textbox', { name: 'Pin name' })).toHaveValue('Water stop');
  fs.rmSync(collections, { recursive: true, force: true });
});

test('a save over another tool\'s change is refused, and kept as a copy', async ({ page }) => {
  fs.rmSync(collections, { recursive: true, force: true });
  fs.mkdirSync(collections, { recursive: true });
  const trip = path.join(collections, 'Trip.geojson');
  const feature = (name: string) => ({ type: 'Feature', id: 'a', geometry: { type: 'Point', coordinates: [24.9, 60.2] }, properties: { name, kind: 'pin' } });
  fs.writeFileSync(trip, JSON.stringify({ type: 'FeatureCollection', features: [feature('Camp')] }));
  await open(page, '#maps');
  await page.getByRole('tab', { name: 'Pins' }).click();
  await page.getByRole('button', { name: 'Trip', exact: true }).click();
  const name = page.getByRole('textbox', { name: 'Pin name' });
  await expect(name).toHaveValue('Camp');
  // An assistant changes the file while the page has it open.
  fs.writeFileSync(trip, JSON.stringify({ type: 'FeatureCollection', features: [feature('Camp (assistant)')] }));
  await name.fill('Base camp');
  await name.press('Tab');
  const alert = page.getByRole('alert');
  await expect(alert).toContainText('changed elsewhere');
  expect(fs.readFileSync(trip, 'utf8')).toContain('Camp (assistant)');
  await alert.getByRole('button', { name: 'Save mine as a copy' }).click();
  await expect.poll(() => fs.existsSync(path.join(collections, 'Trip (copy).geojson'))).toBe(true);
  expect(fs.readFileSync(path.join(collections, 'Trip (copy).geojson'), 'utf8')).toContain('Base camp');
  expect(fs.readFileSync(trip, 'utf8')).toContain('Camp (assistant)');
  fs.rmSync(collections, { recursive: true, force: true });
});

// The search box finds typed coordinates and the person's pins; without a
// place index on the drive it says which recipe adds place names.
test('map search finds coordinates and pins, and says how to add place names', async ({ page }) => {
  fs.rmSync(collections, { recursive: true, force: true });
  fs.mkdirSync(collections, { recursive: true });
  fs.writeFileSync(path.join(collections, 'Trip.geojson'), JSON.stringify({ type: 'FeatureCollection', features: [
    { type: 'Feature', geometry: { type: 'Point', coordinates: [24.5017, 60.3108] }, properties: { name: 'Haukkalampi camp', kind: 'pin' } }] }));
  await open(page, '#maps');
  const search = page.getByRole('searchbox', { name: 'Search places' });
  const results = page.getByRole('list', { name: 'Search results' });

  await search.fill('N 6672118 E 385611');
  await expect(results.getByRole('button').first()).toContainText('60.16990° N');
  await results.getByRole('button').first().click();
  await expect(page.locator('.map-card')).toContainText('N 6672118  E 385611');

  await search.fill('haukkala');
  await expect(results.getByRole('button', { name: /Haukkalampi camp/ })).toBeVisible();
  await expect(results).toContainText('svalbard add mml-places-fi');
  await results.getByRole('button', { name: /Haukkalampi camp/ }).click();
  await expect(page.locator('.map-card')).toContainText('Haukkalampi camp');

  // Escape gives the panel back.
  await search.fill('x');
  await search.press('Escape');
  await expect(results).toBeHidden();
  await expect(page.getByRole('tab', { name: 'Layers' })).toBeVisible();
  fs.rmSync(collections, { recursive: true, force: true });
});

// A print is true to scale: an A4 PDF whose map shows one ground kilometre
// as 40 mm at 1:25 000, with its furniture, made in the browser.
test('a map page prints as a true-scale PDF', async ({ page }, testInfo) => {
  await open(page, '#maps?at=60.17,24.94,12');
  await page.getByRole('tab', { name: 'Print' }).click();
  const panel = page.getByRole('region', { name: 'Map tools' });
  await expect(panel.getByRole('combobox', { name: 'Paper' })).toHaveValue('A4');
  await expect(panel.getByRole('combobox', { name: 'Scale' })).toHaveValue('25000');
  await expect(panel).toContainText('4.8 × 6.3 km');
  await panel.getByRole('textbox', { name: 'Title' }).fill('Water posts – Helsinki');
  await panel.getByRole('textbox', { name: 'Title' }).press('Tab');
  const download = page.waitForEvent('download');
  await panel.getByRole('button', { name: 'Save PDF' }).click();
  const file = testInfo.outputPath('print.pdf');
  await (await download).saveAs(file);
  const pdf = fs.readFileSync(file);
  const text = pdf.toString('latin1');
  expect(text.startsWith('%PDF-1.4')).toBe(true);
  expect(text).toContain('/MediaBox [0 0 595.28 841.89]');
  expect(text).toContain('(Water posts \x96 Helsinki) Tj');
  expect(text).toContain('(1:25');
  const width = Number(text.match(/\/Width (\d+)/)![1]), height = Number(text.match(/\/Height (\d+)/)![1]);
  // 190 × 253 mm of map at 300 dpi.
  expect(Math.abs(width - 2244)).toBeLessThanOrEqual(2);
  expect(Math.abs(height - 2988)).toBeLessThanOrEqual(2);
  const xref = Number(text.match(/startxref\n(\d+)/)![1]);
  expect(text.slice(xref, xref + 4)).toBe('xref');
  const measured = await page.evaluate(async () => (await import('/print.js')).lastRender.mmPerKm);
  expect(measured).toBeCloseTo(40, 1);
});

// Two taps mark an area; the page turns to fit it at the largest scale that
// holds it.
test('a print frame fits an area tapped on the map', async ({ page }) => {
  await open(page, '#maps?at=60.17,24.94,12');
  await page.getByRole('tab', { name: 'Print' }).click();
  const panel = page.getByRole('region', { name: 'Map tools' });
  await panel.getByRole('button', { name: /Fit to an area/ }).click();
  const box = (await page.locator('#maps-canvas canvas').boundingBox())!;
  // A wide area: 440 × 160 px at zoom 12 and 60° N, about 4.2 × 1.5 km.
  // A landscape A4 holds that at 1:20 000 (5.5 × 3.3 km), not at 1:10 000.
  await page.mouse.click(box.x + box.width / 2 - 220, box.y + box.height / 2 - 80);
  await expect(panel.getByRole('button', { name: /opposite corner/ })).toBeVisible();
  await page.mouse.click(box.x + box.width / 2 + 220, box.y + box.height / 2 + 80);
  await expect(panel.getByRole('combobox', { name: 'Orientation' })).toHaveValue('landscape');
  await expect(panel.getByRole('combobox', { name: 'Scale' })).toHaveValue('20000');
  await expect(page.locator('.map-card')).toHaveCount(0);
});

// Routes: a small street grid is installed for this test, as a routing recipe
// would; two cards set the start and end, and the route saves and exports.
test.describe('routes', () => {
  const graph = path.join(fixtureVault, 'maps', 'routing-grid.graph');
  const list = path.join(fixtureVault, '.svalbard', 'maps.json');
  let original = '';
  test.beforeAll(() => {
    original = fs.readFileSync(list, 'utf8');
    fs.copyFileSync(new URL('./fixtures/routing-grid.graph', import.meta.url), graph);
    const maps = JSON.parse(original);
    maps.routing = [{ id: 'grid', name: 'Test grid', path: 'maps/routing-grid.graph' }];
    fs.writeFileSync(list, JSON.stringify(maps));
  });
  test.afterAll(() => {
    fs.writeFileSync(list, original);
    fs.rmSync(graph, { force: true });
    fs.rmSync(collections, { recursive: true, force: true });
  });

  async function tapAt(page: Page, lngLat: [number, number]) {
    const point = await page.evaluate(async (at) => {
      const map = (window as unknown as { svalbardMap: MapHandle }).svalbardMap;
      return map.project(at);
    }, lngLat);
    const box = (await page.locator('#maps-canvas canvas').boundingBox())!;
    await page.mouse.click(box.x + point.x, box.y + point.y);
  }

  test('a route between two tapped places saves and exports as GPX', async ({ page }, testInfo) => {
    fs.rmSync(collections, { recursive: true, force: true });
    await page.addInitScript(captureMap);
    await open(page, '#maps?at=60.201,24.942,15');
    await expect(page.getByRole('tab', { name: 'Route' })).toBeVisible({ timeout: 30_000 });
    await tapAt(page, [24.9401, 60.2000]);
    await page.locator('.map-card').getByRole('button', { name: 'Route from' }).click();
    // With the Route tab open, the next tap is the end; no card opens.
    await tapAt(page, [24.9439, 60.2020]);
    await expect(page.locator('.map-card')).toHaveCount(0);
    const result = page.getByRole('region', { name: 'Route result' });
    await expect(result).toContainText('min', { timeout: 30_000 });
    const directions = result.getByRole('list', { name: 'Directions' });
    await expect(directions).toContainText(/Rantakatu|Länsitie/);
    await expect(result).toContainText('Test grid');

    await page.getByRole('group', { name: 'Way of travel' }).getByRole('button', { name: 'By car' }).click();
    await expect(page.getByRole('group', { name: 'Way of travel' }).getByRole('button', { name: 'By car' })).toHaveAttribute('aria-pressed', 'true');
    await expect(result).toContainText('min');

    await result.getByRole('button', { name: 'Save' }).click();
    await expect(result.getByRole('button', { name: 'Saved to Routes' })).toBeVisible();
    const saved = JSON.parse(fs.readFileSync(path.join(collections, 'Routes.geojson'), 'utf8'));
    expect(saved.features[0].geometry.type).toBe('LineString');
    expect(saved.features[0].properties).toMatchObject({ kind: 'route', profile: 'car' });

    const download = page.waitForEvent('download');
    await result.getByRole('button', { name: 'GPX' }).click();
    const file = testInfo.outputPath('route.gpx');
    await (await download).saveAs(file);
    const gpx = fs.readFileSync(file, 'utf8');
    expect(gpx).toContain('<gpx version="1.1"');
    expect(gpx).toContain('<trkpt lat="60.2');
  });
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
