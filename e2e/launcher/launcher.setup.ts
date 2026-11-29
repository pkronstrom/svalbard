// Makes sure the fixture vault is applied. It is kept between runs, so only
// the first run downloads its items (about 10 MB; kiwix-serve comes from the
// shared test vault through SVALBARD_CACHE_DIRS).
//
// On top of the base items it holds a map and an AI client, all copied from
// the shared test vault, never downloaded: the map overlay and the MapLibre
// bundle are built items, so they are seeded as installed; go-pmtiles, dufs
// and pi are added and applied from the cache. The AI client talks to a mock
// llama-server and a fake model, so no real model is needed.
import { test as setup } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { desktopSocket, request, running } from '../support/handoff';
import { fixtureItems, fixtureVault, hostPlatform, launcherHome, svalbard, svalbardEnv } from '../support/env';
import { mockModel, mockModelId, sharedVault } from './atlas';

// Built items, copied with their realized manifest entries.
const seeded = ['hsy-vesipostit', 'maplibre-vendor'];
// Items applied from the shared vault's cached downloads.
const cached = ['go-pmtiles', 'dufs', 'pi'];

setup('apply the fixture vault', async () => {
  setup.setTimeout(10 * 60_000);
  fs.mkdirSync(launcherHome, { recursive: true });
  if (fs.existsSync(fixtureVault) && (await running(desktopSocket(fixtureVault)))) {
    await request(desktopSocket(fixtureVault), 'stop');
  }
  const run = (args: string[]) => execFileSync(svalbard, args, { env: svalbardEnv({ HOME: launcherHome }), stdio: 'inherit' });
  if (!fs.existsSync(path.join(fixtureVault, 'manifest.yaml'))) {
    run(['init', fixtureVault, '--add', fixtureItems.join(','), '--platform', hostPlatform()]);
  }

  // Abort rather than download when the shared vault lacks an item's file.
  const shared = fs.readFileSync(path.join(sharedVault, 'manifest.yaml'), 'utf8');
  for (const id of [...seeded, ...cached]) {
    const file = realizedEntry(shared, id).match(/relative_path: (\S+)/)![1];
    if (!fs.existsSync(path.join(sharedVault, file))) throw new Error(`${id}: ${file} is not in ${sharedVault}; refusing to download it`);
  }
  const manifestPath = path.join(fixtureVault, 'manifest.yaml');
  const desired = desiredIds(fs.readFileSync(manifestPath, 'utf8'));
  const wanted = [...seeded, ...cached].filter((id) => !desired.has(id));
  if (wanted.length) run(['add', ...wanted, '--vault', fixtureVault]);
  const missing = seeded.filter((id) => !realizedIds(fs.readFileSync(manifestPath, 'utf8')).has(id));
  if (missing.length) {
    for (const id of missing) {
      const file = realizedEntry(shared, id).match(/relative_path: (\S+)/)![1];
      fs.mkdirSync(path.dirname(path.join(fixtureVault, file)), { recursive: true });
      fs.cpSync(path.join(sharedVault, file), path.join(fixtureVault, file), { recursive: true });
    }
    // The shared vault's realized entries, verbatim, mark them installed.
    // A vault nothing is installed on yet holds an empty list.
    const manifest = fs.readFileSync(manifestPath, 'utf8').replace('\n    entries: []\n', '\n    entries:\n');
    if (!manifest.includes('\n    entries:\n')) throw new Error('unexpected manifest layout');
    fs.writeFileSync(manifestPath, manifest.replace('\n    entries:\n', '\n    entries:\n' + missing.map((id) => realizedEntry(shared, id)).join('')));
  }

  // The mock AI: llama-server where the drive looks for it, and one model.
  const bin = path.join(fixtureVault, 'bin', hostPlatform(), 'llama-server');
  fs.mkdirSync(path.dirname(bin), { recursive: true });
  fs.copyFileSync(fileURLToPath(new URL('fixtures/mock-llama-server.py', import.meta.url)), bin);
  fs.chmodSync(bin, 0o755);
  // The model is imported, as a person adds their own, so the menu offers
  // Chat for it; `svalbard import --add` puts a GGUF in models/.
  if (!realizedIds(fs.readFileSync(manifestPath, 'utf8')).has(mockModelId)) {
    const source = path.join(launcherHome, path.basename(mockModel));
    fs.writeFileSync(source, 'gguf');
    run(['import', source, '--add', '--vault', fixtureVault]);
    fs.rmSync(source);
  }
  if (!fs.existsSync(mockModel)) throw new Error(`${mockModelId} is not at ${mockModel}`);

  // A no-op once complete; it also installs a rebuilt drive runtime.
  run(['apply', '--vault', fixtureVault]);

  // The atlas's page is built from the host's copy; a rebuilt host offers it
  // as an update, built locally. Other updates would download, so only this.
  const updates = JSON.parse(execFileSync(svalbard, ['update', '--json', '--vault', fixtureVault], { env: svalbardEnv({ HOME: launcherHome }), encoding: 'utf8' })) as { id: string }[];
  if (updates.some((update) => update.id === 'web-launcher')) run(['update', 'web-launcher', '--vault', fixtureVault]);

  // An index built before PDF pages were cited by their file name with
  // spaces still holds the old titles; rebuild it from scratch once.
  const searchDB = path.join(fixtureVault, 'data', 'search.db');
  const stale = execFileSync('sqlite3', [searchDB, "select count(*) from articles where title like 'WHO!_Basic%' escape '!'"], { encoding: 'utf8' }).trim();
  if (stale !== '0') {
    for (const suffix of ['', '-wal', '-shm']) fs.rmSync(searchDB + suffix, { force: true });
    run(['index', '--vault', fixtureVault]);
  }
  // An index last written in WAL mode makes every reader create -shm and
  // -wal files beside it; the next index run leaves it in rollback mode.
  if (execFileSync('sqlite3', [searchDB, 'pragma journal_mode'], { encoding: 'utf8' }).trim() === 'wal') {
    run(['index', '--vault', fixtureVault]);
  }
});

// The manifest is plain YAML in a fixed layout: desired.items and
// realized.entries are lists indented eight spaces.
function desiredIds(manifest: string): Set<string> {
  const items = manifest.split('\nrealized:')[0].split('\n    items:\n')[1] ?? '';
  return new Set([...items.matchAll(/^        - (\S+)$/gm)].map((m) => m[1]));
}

function realizedIds(manifest: string): Set<string> {
  const realized = manifest.split('\nrealized:')[1] ?? '';
  return new Set([...realized.matchAll(/^        - id: (\S+)$/gm)].map((m) => m[1]));
}

function realizedEntry(manifest: string, id: string): string {
  const lines = manifest.split('\n');
  const start = lines.indexOf(`        - id: ${id}`);
  if (start < 0) throw new Error(`${id} has no realized entry in the shared vault`);
  let end = start + 1;
  while (end < lines.length && lines[end].startsWith('          ')) end++;
  return lines.slice(start, end).join('\n') + '\n';
}
