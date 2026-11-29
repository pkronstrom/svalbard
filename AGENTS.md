# Svalbard: agent instructions

Svalbard builds portable offline vaults. Recipes (`catalog/recipes/`, with presets in `catalog/presets/`) describe acquisition, the host CLI and TUI (`host/cli`, `host/tui`) manage desired and realized state, and the Go drive runtime (`drive`) provides offline access from the stick. `make verify` runs every module's tests (host/cli embeds `catalog/` and checks it holds only tracked files); `make build` builds the runtimes and the CLI. The Playwright suites in `e2e/` test the configurator and the atlas end to end.

## Tasks

Task tracker: aven

Open work lives in Aven (project `svalbard`). `aven list --ready` isn't sorted by
priority, so check `aven list --ready --priority urgent`, then `high`, then the rest.
File follow-ups you discover as `--status inbox`; the user triages them.
Keep Aven refs out of commits, PRs and committed docs; tasks point at repo paths and SHAs.

To add a task, run this from the repo, which sets the project (there are no assignees):
`aven add "<verb-first title>" --status <status> --priority <priority> --label <label> --description "<problem, done-when, repo paths>"`

- **Status:** `todo` when the user asked for it and it can start, `backlog` for later, `active` once started.
- **Priority:** `urgent` for a live failure, data loss or security exposure; `high` if overdue, due within two weeks, or blocking `high` work; `medium` for planned work with a clear next step; `low` for an improvement with no driver; `none` for an unranked idea.
- **Labels:** `catalog` (recipes, presets, packs), `host-cli` (host CLI and TUI), `runtime` (drive runtime), `search`, `ai`, `maps`, `embedded`, `docs`. Other labels fail until created with `aven label create`, so add one only for a lasting area.
- **Epic:** if it serves one in `aven list --epics`, run `aven epic add <task> <epic>` afterwards. Create an epic only for three or more tasks toward one result that will finish.
- **Order and dates:** `aven dep add <waiting> <blocker>` when one must finish first; `--available-at <date>` for not before; `--due <date>` for a true deadline.

## Planning rules

- Plan and verify through the user's paths: create and resume a vault, customize its contents, use each installed pack from the stick, update installed recipes, and add or remove items later. User paths, not the presence of recipe files or menu entries, define completion.
- Verify and repair existing implementations before rebuilding them, and audit the existing seams before planning changes.
- Test on a minimal vault, never a full preset: only the recipes the change needs and the smallest content that exercises them, such as `qwen-4b`, `wikem` and `nhs-medicines`; `test-comprehensive` is the upper bound. Prefer the shared test vault at `~/.cache/svalbard-scratch/shared-vault/` to a new one: add only what is missing, and clone it (`cp -c -R` on APFS) for a run that changes it. Apply with `SVALBARD_CACHE_DIRS=~/.models`, where the owner keeps downloaded models, so a model already there is cloned into the vault instead of fetched; put any new large model there first. Keep scratch out of macOS `/tmp`, delete clones when the work merges, and say before downloading more than a few GB.
- Each epic gets its own discovery and implementation plan when it is reached. Triage is not authorization to build every wishlist idea.
- Opinionated defaults and clear, easy operation are acceptance criteria for every change. So are saying what each item is and what it costs before it is chosen, and nothing on a built drive depending on a network.
- Keep the rules in [docs/contracts.md](docs/contracts.md): vault state, acquisition, documents, search, the drive's pages and servers, and offline PlatformIO. Read the section for the area you touch before planning a change; a change that breaks a rule records its reason and the new rule there.

## Docs

- [docs/contracts.md](docs/contracts.md): the rules each finished area relies on.
- [docs/architecture/](docs/architecture/): how the modules fit together.
- [docs/usage.md](docs/usage.md) and [docs/web-launcher.md](docs/web-launcher.md): what a user does.
- [docs/releasing.md](docs/releasing.md) and [e2e/README.md](e2e/README.md): releases and the end-to-end suites.

## Plans and working notes

Plans, designs, checkpoints and research are working notes kept on this
computer under `local/` (gitignored), never committed; write new ones to
`local/plans/`. What must outlive a plan goes into the docs above or into
Aven, never only into `local/`.
