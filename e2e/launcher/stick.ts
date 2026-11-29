// The exFAT test stick: a disk image under scratch, attached only at a
// scratch mount point (never under /Volumes), detached by the stick spec and
// again by the teardown.
import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { scratch } from '../support/env';

export const stickDir = path.join(scratch, 'stick');
export const stickImage = path.join(stickDir, 'stick.dmg');
export const stickMount = path.join(stickDir, 'mnt');
export const stickVault = path.join(stickMount, 'vault');

export function stickMounted(): boolean {
  return execFileSync('mount', { encoding: 'utf8' }).includes(` on ${stickMount} (`);
}

// detachStick detaches the image if it is attached and deletes it.
export function detachStick() {
  if (stickMounted()) {
    const result = spawnSync('hdiutil', ['detach', stickMount, '-force'], { encoding: 'utf8' });
    if (result.status !== 0 && !/not (currently )?(attached|mounted)/i.test(result.stderr)) throw new Error('hdiutil detach: ' + result.stderr);
  }
  if (stickMounted()) throw new Error(`${stickMount} is still mounted`);
  fs.rmSync(stickImage, { force: true });
}
