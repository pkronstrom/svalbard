// Applies the linux-arm64 vault, builds the helper and the image, and starts
// the container with the vault's atlas, the vault mounted read-only. The vault is kept between runs, so
// only the first run downloads (kiwix-tools and jq for Linux, 22 MB).
import { test as setup } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import net from 'node:net';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { cacheDirs, fixtureItems, svalbard, svalbardEnv } from '../support/env';
import { launch } from './atlas';
import {
  container,
  helperBinary,
  helperInContainer,
  image,
  label,
  launchDirInContainer,
  linuxHome,
  linuxScratch,
  linuxVault,
  proxyPort,
  vaultInContainer,
} from './env';

const here = path.dirname(fileURLToPath(import.meta.url));

setup('start the Linux atlas in a container', async () => {
  setup.setTimeout(10 * 60_000);
  try {
    execFileSync('docker', ['info'], { stdio: 'ignore' });
  } catch {
    throw new Error('Docker is not running; the linux project needs it');
  }

  fs.mkdirSync(linuxHome, { recursive: true });
  const run = (args: string[]) => execFileSync(svalbard, args, { env: svalbardEnv({ HOME: linuxHome, SVALBARD_CACHE_DIRS: cacheDirs }), stdio: 'inherit' });
  if (!fs.existsSync(path.join(linuxVault, 'manifest.yaml'))) {
    run(['init', linuxVault, '--add', fixtureItems.join(','), '--platform', 'linux-arm64']);
  }
  // A no-op once complete; it also installs a rebuilt drive runtime.
  run(['apply', '--vault', linuxVault]);

  fs.mkdirSync(linuxScratch, { recursive: true });
  fs.rmSync(path.join(linuxScratch, 'handoffs'), { recursive: true, force: true });
  execFileSync('go', ['build', '-trimpath', '-o', helperBinary, 'main.go'], {
    cwd: path.join(here, 'helper'),
    env: { ...process.env, CGO_ENABLED: '0', GOOS: 'linux', GOARCH: 'arm64' },
    stdio: 'inherit',
  });
  execFileSync('docker', ['build', '--quiet', '--label', label, '--tag', image, here], { stdio: 'inherit' });

  execFileSync('docker', ['rm', '--force', container], { stdio: 'ignore' });
  await portFree(proxyPort);
  execFileSync('docker', [
    'run', '--detach', '--init', '--label', label, '--name', container,
    // The vault read-only, as a write-protected stick.
    '--volume', `${linuxVault}:${vaultInContainer}:ro`,
    '--volume', `${linuxScratch}:${path.dirname(helperInContainer)}:ro`,
    '--env', `SVALBARD_LAUNCH_DIR=${launchDirInContainer}`,
    '--env', 'SVALBARD_NO_TRAY=1',
    '--publish', `127.0.0.1:${proxyPort}:${proxyPort}`,
    image, helperInContainer, 'proxy', `0.0.0.0:${proxyPort}`,
  ], { stdio: 'ignore' });
  execFileSync('docker', ['exec', container, 'mkdir', '-p', '-m', '700', launchDirInContainer]);
  launch();
});

function portFree(port: number): Promise<void> {
  return new Promise((resolve, reject) => {
    const server = net.createServer();
    server.once('error', () => reject(new Error(`port ${port} is in use; set E2E_LINUX_PROXY_PORT to a free one`)));
    server.listen(port, '127.0.0.1', () => server.close(() => resolve()));
  });
}
