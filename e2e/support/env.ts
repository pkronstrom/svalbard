// Paths and environment shared by the setup and both suites.
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

export const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', '..');
export const svalbard = path.join(repoRoot, 'bin', 'svalbard');

// Scratch stays out of macOS /tmp (AGENTS.md). E2E_SCRATCH moves it.
export const scratch = process.env.E2E_SCRATCH ?? path.join(os.homedir(), '.cache', 'svalbard-scratch', 'e2e');

// The launcher suite's vault, built once by the global setup and kept
// between runs, so a rerun downloads nothing.
export const fixtureVault = path.join(scratch, 'fixture-vault');

// Each run's own homes: the configurator's drafts and recent vaults, and
// whatever the drive runtime keeps per user.
export const configuratorHome = path.join(scratch, 'home');
export const launcherHome = path.join(scratch, 'launcher-home');

// Where the configurator suite creates its vaults; emptied each run.
export const workVaults = path.join(scratch, 'vaults');

// The fixture's items: about 15 MB downloaded, plus kiwix-serve (22 MB),
// which the shared test vault already holds and cacheDirs lends.
export const fixtureItems = ['wikiciv', 'devdocs-jq', 'who-basic-emergency-care', 'jq', 'kiwix-serve', 'web-launcher'];

// Downloads are taken from these folders when they hold the same file
// (SVALBARD_CACHE_DIRS): the fixture vault itself, the shared test vault and
// the owner's model folder.
export const cacheDirs = [
  fixtureVault,
  path.join(os.homedir(), '.cache', 'svalbard-scratch', 'shared-vault'),
  path.join(os.homedir(), '.models'),
].join(':');

// The suites' own launch directory, so their configurator and atlas servers
// never meet the owner's (SVALBARD_LAUNCH_DIR). A socket path must stay
// under 104 bytes, so this one sits in /tmp, as the product's own does.
export const launchDir = `/tmp/svalbard-e2e-${process.getuid!()}`;

export function hostPlatform(): string {
  const osName = process.platform === 'darwin' ? 'macos' : 'linux';
  const arch = process.arch === 'arm64' ? 'arm64' : 'x86_64';
  return `${osName}-${arch}`;
}

// The environment for the CLI and the configurator.
export function svalbardEnv(extra: Record<string, string> = {}): NodeJS.ProcessEnv {
  return {
    ...process.env,
    HOME: configuratorHome,
    SVALBARD_CACHE_DIRS: cacheDirs,
    SVALBARD_NO_TRAY: '1',
    SVALBARD_LAUNCH_DIR: launchDir,
    // The configurator asks GitHub for the newest release; tests stay offline.
    SVALBARD_NO_UPDATE_CHECK: '1',
    ...extra,
  };
}

// The environment for a vault's ./run.
export function launcherEnv(): NodeJS.ProcessEnv {
  return svalbardEnv({ HOME: launcherHome });
}
