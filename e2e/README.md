# End-to-end suites

Playwright suites for the two web pages a person uses: the configurator (`svalbard launch`) and
the atlas a vault serves from the stick (`./run launch`). They drive the real binaries through the
same one-use launch handoff a browser gets, on small vaults, with the installed Google Chrome
(`channel: 'chrome'`), so no browser is downloaded.

```sh
cd e2e
npm ci
npx playwright test                                       # make build, then all three suites
E2E_SKIP_BUILD=1 npx playwright test --project=launcher   # one suite, binaries as built
```

| Project | What it covers | Needs |
|---|---|---|
| `configurator` | A new vault from scratch; update, add, remove and Save selection on an existing one; settings, import, computers, the atlas action; another tab, another window's lock, cancel and resume, a killed server or apply, a vault replaced or unreadable, a lost session | about 5 MB of downloads a run, counted by a local proxy (a spec fails past its budget) |
| `launcher` | Every kind of item on the atlas: ZIMs, PDFs, maps with a layer toggled, tools in the page's terminal, pi and chat against a mock model; keyword search and indexing a new ZIM; launch handoffs and their expiry, security checks, prepare and close; an exFAT stick image (also read-only), a read-only vault at a path with spaces and Unicode, no network (`sandbox-exec`), two vaults at once, a phone; and that browsing writes nothing to the stick but a reading position | macOS |
| `linux` | The atlas's core paths on the linux-arm64 drive runtime, in a container, with the vault mounted read-only | Docker |

To leave one out, name the others: `npx playwright test --project=configurator --project=launcher`.

- **Isolation:** the suites' servers use their own launch directory (`SVALBARD_LAUNCH_DIR`, under
  `/tmp/svalbard-e2e-<uid>`), so they run beside your own configurator and atlas windows. They
  stop only processes they started.
- **Scratch:** everything else is under `~/.cache/svalbard-scratch/e2e/` (`E2E_SCRATCH` moves it).
  The configurator's home and work vaults are wiped at the start of each run. The exFAT image is
  mounted only at a scratch folder, hidden from Finder, and always detached and deleted.
- **Fixture vaults** (`fixture-vault/`, `linux-vault/`) are kept between runs, so only the first
  run downloads anything: about 10 MB for the macOS one and 22 MB for the Linux one. Items the
  shared test vault (`~/.cache/svalbard-scratch/shared-vault/`) already holds are copied from it
  through `SVALBARD_CACHE_DIRS`: kiwix-serve, pi, go-pmtiles and a built map overlay.
- **AI:** pi and chat run against a mock `llama-server` (`launcher/fixtures/mock-llama-server.py`)
  that answers with a fixed reply; no model is loaded.
- **Docker:** the Linux suite builds one small image (`svalbard-e2e-linux`, labelled
  `svalbard-e2e=1`), runs one labelled container that publishes only `127.0.0.1:47380`, and
  removes the container afterwards. `docker image rm svalbard-e2e-linux` removes the image.

Delete `~/.cache/svalbard-scratch/e2e/` to start from nothing.
