// The local servers' request rules, checked against the live atlas: only the
// dashboard's own origin changes state, other Host names are refused, app
// servers are read-only and dot segments never leave a served folder.
import { expect, launch, post, rawRequest, registry, serviceOf, stopAll, test } from './atlas';

let base: string;
let host: string;
let wikiciv: string;
let documents: string;
test.beforeAll(async () => {
  base = launch();
  host = new URL(base).host;
  wikiciv = await serviceOf(base, 'wikiciv');
  documents = await serviceOf(base, 'who-basic-emergency-care');
  await stopAll(base);
});
test.afterAll(async () => {
  await stopAll(launch());
});

const running = async (key: string) => (await registry(base)).jobs[key]?.status ?? 'stopped';

test('the dashboard refuses Host names other than its own address', async () => {
  for (const name of ['evil.example', `evil.example:${new URL(base).port}`, `127.0.0.1.nip.io:${new URL(base).port}`]) {
    const response = await rawRequest(base, { path: '/api/inventory', headers: { Host: name } });
    expect(response.status, name).toBe(403);
    expect(response.body).not.toContain('"groups"');
  }
  // localhost:<port> is the archive origin, which has no dashboard API.
  const archiveOrigin = await rawRequest(base, { path: '/api/inventory', headers: { Host: `localhost:${new URL(base).port}` } });
  expect(archiveOrigin.status).toBe(404);
  expect((await rawRequest(base, { path: '/api/inventory', headers: { Host: host } })).status).toBe(200);
});

test('a state-changing request needs the dashboard origin and its header', async ({ request }) => {
  const start = base + 'api/services/' + wikiciv;
  for (const headers of [
    { Origin: 'http://evil.example', 'X-Svalbard-Request': '1' },
    { Origin: 'null', 'X-Svalbard-Request': '1' },
    { Origin: `http://localhost:${new URL(base).port}`, 'X-Svalbard-Request': '1' },
    { 'X-Svalbard-Request': '1' },
    // A form posted from another page cannot add the header.
    { Origin: new URL(base).origin },
  ]) {
    const response = await request.post(start, { headers: { ...headers, 'Content-Type': 'application/json' }, data: '{}' });
    expect(response.status(), JSON.stringify(headers)).toBe(403);
    expect(await response.text()).toContain('This action requires the dashboard');
  }
  const lifecycle = await request.post(base + 'api/lifecycle', {
    headers: { Origin: 'http://evil.example', 'X-Svalbard-Request': '1' },
    data: { action: 'prepare', id: '', version: (await registry(base)).version },
  });
  expect(lifecycle.status()).toBe(403);
  expect(await running(wikiciv)).toBe('stopped');
  expect((await registry(base)).draining).toBe(false);
});

test('the terminal socket refuses a foreign origin and a missing key', async () => {
  const upgrade = { Host: host, Connection: 'Upgrade', Upgrade: 'websocket', 'Sec-WebSocket-Version': '13', 'Sec-WebSocket-Key': 'dGhlIHNhbXBsZSBub25jZQ==' };
  const foreign = await rawRequest(base, {
    path: '/api/terminal',
    headers: { ...upgrade, Origin: 'http://evil.example', 'Sec-WebSocket-Protocol': 'svalbard-terminal, guess' },
  });
  expect(foreign.status).toBe(403);
  const keyless = await rawRequest(base, { path: '/api/terminal', headers: { ...upgrade, Origin: new URL(base).origin, 'Sec-WebSocket-Protocol': 'svalbard-terminal' } });
  expect(keyless.status).toBe(403);
});

test('the document server is read-only and answers only its own Host names', async () => {
  // Start the PDF's document server the way the page does.
  await post(base, '/api/services/' + documents);
  await expect.poll(() => running(documents)).toBe('running');
  const link = (await registry(base)).jobs[documents].links![0].url;
  const server = new URL(link);
  expect(server.origin).not.toBe(new URL(base).origin);
  expect((await rawRequest(link, { method: 'HEAD', path: server.pathname })).status).toBe(200);

  for (const method of ['POST', 'PUT', 'DELETE', 'PATCH']) {
    const response = await rawRequest(link, { method, path: server.pathname, headers: { 'Content-Type': 'text/plain' }, body: 'x' });
    expect(response.status, method).toBe(405);
  }
  const hostile = await rawRequest(link, { path: server.pathname, headers: { Host: 'evil.example' } });
  expect(hostile.status).toBe(403);
  expect((await rawRequest(link, { path: server.pathname, headers: { Host: `localhost:${server.port}` } })).status).toBe(200);
});

test('dot segments never reach files outside a served folder', async () => {
  await post(base, '/api/services/' + documents);
  await expect.poll(() => running(documents)).toBe('running');
  const reader = (await registry(base)).jobs[documents].links![0].url;
  // The vault's manifest sits one level above books/.
  for (const path of ['/../manifest.yaml', '/%2e%2e/manifest.yaml', '/..%2fmanifest.yaml', '/./../manifest.yaml', '/.svalbard-reader/../../manifest.yaml']) {
    const response = await rawRequest(reader, { path });
    expect(response.status, path).not.toBe(200);
    expect(response.body, path).not.toContain('desired:');
  }
  for (const path of ['/../manifest.yaml', '/%2e%2e/manifest.yaml', '/..%2f.svalbard/actions.json']) {
    const response = await rawRequest(base, { path, headers: { Host: host } });
    expect(response.status, path).not.toBe(200);
    expect(response.body, path).not.toContain('desired:');
  }

  // The archive origin proxies only an open archive's own content.
  await post(base, '/api/services/' + wikiciv);
  await expect.poll(() => running(wikiciv)).toBe('running');
  const archive = { Host: `localhost:${new URL(base).port}` };
  expect((await rawRequest(base, { path: '/content/wikiciv_en_all_maxi_2025-11/Charcoal', headers: archive })).status).toBe(200);
  for (const path of ['/content/wikiciv_en_all_maxi_2025-11/../../catalog/v2/entries', '/content/wikiciv_en_all_maxi_2025-11/..%2f..%2fcatalog%2fv2%2fentries']) {
    const response = await rawRequest(base, { path, headers: archive });
    expect(response.status, path).not.toBe(200);
  }
});
