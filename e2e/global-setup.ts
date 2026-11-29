// Builds the CLI and the drive runtime once per run. Each suite's own setup
// project prepares its state, so the suites can also run on their own.
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import { launchDir, repoRoot } from './support/env';

export default async function globalSetup() {
  fs.mkdirSync(launchDir, { recursive: true, mode: 0o700 });
  if (!process.env.E2E_SKIP_BUILD) {
    console.log('[e2e] make build');
    execFileSync('make', ['build'], { cwd: repoRoot, stdio: 'inherit' });
  }
}
