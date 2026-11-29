// Paths and names for the Linux suite: the atlas of a linux-arm64 vault,
// run in a Debian container, driven from Chrome on this computer.
import path from 'node:path';
import { scratch } from '../support/env';

// A vault of the launcher fixture's items, for linux-arm64. Kept between
// runs; its first apply downloads kiwix-tools and jq for Linux (22 MB), and
// copies the rest from the fixture vault through SVALBARD_CACHE_DIRS.
export const linuxVault = path.join(scratch, 'linux-vault');
export const linuxHome = path.join(scratch, 'linux-home');
// The helper built for Linux, and the handoff pages copied out of the
// container.
export const linuxScratch = path.join(scratch, 'linux');
export const helperBinary = path.join(linuxScratch, 'helper');

export const container = 'svalbard-e2e-linux';
export const image = 'svalbard-e2e-linux';
// On the image and every container the suite makes.
export const label = 'svalbard-e2e=1';

// Where the container sees the vault and the helper, and keeps its launch
// sockets.
export const vaultInContainer = '/vault';
export const helperInContainer = '/opt/e2e/helper';
export const launchDirInContainer = '/tmp/launch';

// The helper's proxy, published on this computer's loopback: Chrome sends
// every 127.0.0.1 and localhost URL through it into the container, so the
// atlas and its readers see their own Host and Origin.
export const proxyPort = Number(process.env.E2E_LINUX_PROXY_PORT ?? 47380);
export const proxyServer = `http://127.0.0.1:${proxyPort}`;
