// A vault the atlas cannot write to, at a path with spaces and non-ASCII
// letters: a copy of the fixture under scratch, write permission removed.
// The atlas still lists, reads and searches it, and both Unicode spellings
// of its path reach the same atlas.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { fixtureVault, scratch } from '../support/env';
import { corePaths, expect, launch, open, searchPaths, stopAtlas, test } from './atlas';

const vault = path.join(scratch, 'Mökki Vault ü'.normalize('NFC'));

function discard() {
  if (!fs.existsSync(vault)) return;
  execFileSync('chmod', ['-R', 'u+w', vault]);
  fs.rmSync(vault, { recursive: true, force: true });
}

test.beforeAll(async () => {
  test.setTimeout(2 * 60_000);
  await stopAtlas(vault).catch(() => {});
  discard();
  execFileSync('cp', ['-c', '-R', fixtureVault, vault]);
  // A stick indexed before the index was kept in rollback mode has it in WAL
  // mode, the harder case for a reader that cannot write beside it.
  execFileSync('sqlite3', [path.join(vault, 'data', 'search.db'), 'pragma journal_mode=wal']);
  expect(fs.readdirSync(path.join(vault, 'data')).filter((name) => /-(wal|shm)$/.test(name))).toEqual([]);
  execFileSync('chmod', ['-R', 'a-w', vault]);
});
test.afterAll(async () => {
  await stopAtlas(vault);
  discard();
});

test('a read-only vault at a path with spaces and Unicode works from its atlas', async ({ page }) => {
  expect(() => fs.writeFileSync(path.join(vault, 'probe'), '')).toThrow();
  await corePaths(page, vault, { search: false });
  // Nothing was written: the PDF position stays in the browser on such a drive.
  expect(fs.existsSync(path.join(vault, '.svalbard', 'reading.json'))).toBe(false);
});

// The index is opened immutable when its folder cannot be written and no
// -wal file is beside it.
test('search works on a read-only vault', async ({ page }) => {
  const url = launch({}, vault);
  await open(page, '', vault);
  await searchPaths(page, url);
});

test('the decomposed spelling of the path reaches the same atlas', async () => {
  const decomposed = vault.normalize('NFD');
  expect(decomposed).not.toBe(vault);
  expect(launch({}, decomposed)).toBe(launch({}, vault));
});
