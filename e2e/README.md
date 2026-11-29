# End-to-end suites

Playwright suites for the two web pages a person uses: the configurator (`svalbard launch`) and
the atlas a vault serves from the stick (`./run launch`). They drive the real binaries through the
same one-use launch handoff a browser gets, on small vaults, with the installed Google Chrome
(`channel: 'chrome'`), so no browser is downloaded.

```sh
cd e2e
npm ci
npx playwright test                         # builds with make build, then both suites
E2E_SKIP_BUILD=1 npx playwright test --project=launcher
```

- **Isolation:** the suites' servers use their own launch directory (`SVALBARD_LAUNCH_DIR`, under
  `/tmp/svalbard-e2e-<uid>`), so they run beside your own configurator and atlas windows.
- **Scratch:** everything else is under `~/.cache/svalbard-scratch/e2e/` (`E2E_SCRATCH` moves it).
  The configurator's home and work vaults are wiped at the start of each run.
- **The fixture vault** (`fixture-vault/`) is kept between runs, so only the first run downloads
  anything, about 10 MB. Items the shared test vault (`~/.cache/svalbard-scratch/shared-vault/`)
  already holds are copied from it through `SVALBARD_CACHE_DIRS`: kiwix-serve, pi, go-pmtiles, and
  a built map overlay.
- **AI:** the atlas suite runs pi against a mock `llama-server`
  (`launcher/fixtures/mock-llama-server.py`) that answers with a fixed reply; no model is loaded.
- **Downloads:** the configurator suite counts its downloads through a local proxy, and fails
  when a run exceeds 20 MB.

Delete `~/.cache/svalbard-scratch/e2e/` to start from nothing.
