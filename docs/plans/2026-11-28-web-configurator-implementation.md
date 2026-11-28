# Web Vault Configurator Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `svalbard launch` opens a loopback web page on the host that creates and manages vaults through the same `commands` functions the CLI uses.

**Architecture:** Stages 1–2 move vault logic out of `host-cli/internal/cli` into `host-cli/internal/commands`, behind a new per-vault change lock. Stage 3 extracts the stick's launcher plumbing into a shared module. Stages 4–6 add `host-cli/internal/configurator` (HTTP + SSE + job runner), its page, and a tray.

**Tech Stack:** Go (cobra, `golang.org/x/sys/unix` flock, `net/http`, SSE), plain HTML/CSS/JS with no build step, `github.com/gogpu/systray`.

**Spec:** [2026-11-28-web-configurator-design.md](2026-11-28-web-configurator-design.md)

## Global Constraints

- `desired.items` holds the effective selection, automatic dependencies included. Preset names are provenance.
- Only `commands` writes `manifest.yaml`.
- One change at a time per vault, indexing included. A lock held elsewhere reports and never queues.
- Loopback only, exact Host and Origin, same-origin POSTs, session key from a one-use link.
- No framework or JS build step. Atlas type, palette and density, with standard web controls.
- `CGO_ENABLED=0` for the host release and the tray.
- Tests use the shared minimal vault (`~/.cache/svalbard-scratch/shared-vault/`), cloned with `cp -c -R`, with `SVALBARD_CACHE_DIRS=~/.models`. Never a full preset.
- This branch builds on `main` (which includes `web-launcher`). Two branches are in flight: `catalogue-kinds` edits `drive-runtime/internal/frontpage/` and the atlas UI, and `recipe-relationships` edits `cli/root.go` add/remove/init, `commands/{add,remove,init,plan}.go`, the wizard and dependency resolution (dropping `dep-defaults`). Merge the latest `main` before every stage. If `recipe-relationships` has not landed when Task 3 starts, Task 3 moves the add/remove bodies verbatim, so the later merge is a mechanical move. Once it lands, `ItemView` also carries its relations (`commands.RelationLines`), and the configurator resolves dependencies with whatever signature it leaves.
- `make verify` passes at the end of every stage.

## Review Focus

1. **A browser apply and a CLI command on one vault.** The second reports the vault busy and nothing is lost. Tested in Task 2 and Task 3.
2. **Saving a draft after the CLI changed the selection.** The page shows the outside change and never overwrites. Tested in Task 10.
3. **A stick unplugged or replaced mid-job.** The job stops and the draft closes. Tested in Task 11.
4. **Removing a platform from an existing vault.** Platform-dependent items are replaced and the old payloads go. Tested in Task 8.
5. **Reopening the tab during a download.** It shows live progress from the buffer, not an empty page. Tested in Task 11.

---

## Stage 1 — Vault change lock and manifest ownership

### Task 1: Vault change lock

**Files:**
- Create: `host-cli/internal/commands/vault_lock.go`
- Test: `host-cli/internal/commands/vault_lock_test.go`

**Interfaces:**
- Produces: `var ErrVaultBusy = errors.New("another Svalbard window is changing this vault")`, and `func LockVault(ctx context.Context, root string) (context.Context, func(), error)`. The returned context carries the lock. A call with a context that already holds the lock for the same canonical root returns that context and a no-op release.

- [ ] **Step 1: Write the failing tests**

```go
func TestLockVaultExcludesSecondHolder(t *testing.T) {
	root := t.TempDir()
	_, release, err := LockVault(context.Background(), root)
	if err != nil { t.Fatal(err) }
	if _, _, err := LockVault(context.Background(), root); !errors.Is(err, ErrVaultBusy) {
		t.Fatalf("second lock: got %v, want ErrVaultBusy", err)
	}
	release()
	_, again, err := LockVault(context.Background(), root)
	if err != nil { t.Fatalf("after release: %v", err) }
	again()
}

func TestLockVaultIsReentrantThroughContext(t *testing.T) {
	root := t.TempDir()
	ctx, release, _ := LockVault(context.Background(), root)
	defer release()
	inner, innerRelease, err := LockVault(ctx, root)
	if err != nil || inner != ctx { t.Fatalf("nested: %v", err) }
	innerRelease() // must not unlock the outer holder
	if _, _, err := LockVault(context.Background(), root); !errors.Is(err, ErrVaultBusy) {
		t.Fatal("inner release unlocked the vault")
	}
}

func TestLockVaultRootsAreIndependent(t *testing.T) // two TempDirs lock at once
func TestLockVaultFileLocation(t *testing.T)        // lock file is <root>/data/change.lock
```

- [ ] **Step 2: Run** `cd host-cli && go test ./internal/commands -run LockVault`. Expected: FAIL, undefined `LockVault`.
- [ ] **Step 3: Implement.** Use `unix.Flock(LOCK_EX|LOCK_NB)` on `data/change.lock` as `acquireIndexWriterLock` does. The context key is an unexported type and the value is the canonical root (`filepath.EvalSymlinks` + `Abs`). Wrap `EWOULDBLOCK` as `ErrVaultBusy`.
- [ ] **Step 4: Run** the same command. Expected: PASS.
- [ ] **Step 5: Commit** `Add a per-vault change lock to commands`.

### Task 2: Lock the changing entry points

**Files:**
- Modify: `host-cli/internal/commands/apply.go` (`ApplyVault`), `update.go` (`UpdateVault`, `MarkCurrent`), `init.go` (`InitVault`, `InitVaultWithOptions`), `import.go` (`ImportAndMaybeAdd`), `zim.go` (`BuildZim`), `index.go` (`IndexVaultContext`), `index_semantic.go` (`IndexSemanticSelected`), `index_configured.go` (`RunConfiguredIndexWithVideos`)
- Modify callers of the changed signatures: `host-cli/internal/cli/root.go` (import command and `RunImport`)
- Test: `host-cli/internal/commands/vault_lock_entry_test.go`

**Interfaces:**
- Consumes: `LockVault`, `ErrVaultBusy` (Task 1).
- Produces: `func ImportAndMaybeAdd(ctx context.Context, workspace, source, outputName string, add bool, vaultRoot string) (string, error)` (gains `ctx`, checked between copy and manifest save). `MarkCurrent` gains a leading `ctx context.Context`. Every other signature is unchanged; each body starts with `ctx, release, err := LockVault(ctx, root)` and `defer release()`. The init functions lock after `os.MkdirAll` and before writing the manifest.

- [ ] **Step 1: Write the failing table test.** For each entry point, hold `LockVault(context.Background(), root)` on a fixture vault, call the entry point with `context.Background()`, and assert `errors.Is(err, ErrVaultBusy)`. Then call it with the holder's context and assert it does not return `ErrVaultBusy`. Use the fixture helpers already used by `apply_test.go` and `index_test.go`.
- [ ] **Step 2: Run** `go test ./internal/commands -run EntryPointsHonourVaultLock`. Expected: FAIL.
- [ ] **Step 3: Implement** the lock at each entry point as listed. Pass `ctx` through `RunConfiguredIndex` into `RunConfiguredIndexWithVideos` unchanged.
- [ ] **Step 4: Run** `go test ./...` in `host-cli` and `host-tui`. Expected: PASS, with the existing index lock tests unchanged.
- [ ] **Step 5: Commit** `Hold the vault change lock in every changing command`.

### Task 3: Desired-state edits go through commands

**Files:**
- Create: `host-cli/internal/commands/desired.go`
- Modify: `host-cli/internal/cli/root.go` (`add` and `remove` commands, `deps.SaveDesiredItems`)
- Test: `host-cli/internal/commands/desired_test.go`

**Interfaces:**
- Produces: `var ErrNoChange = errors.New("nothing to change")`, and `func EditDesired(ctx context.Context, root string, edit func(m *manifest.Manifest) error) (manifest.Manifest, error)`. It locks, loads, calls `edit`, and saves unless `edit` returned `ErrNoChange`. It returns the manifest as saved, or as loaded on `ErrNoChange`.

- [ ] **Step 1: Write the failing tests.** `TestEditDesiredSavesUnderLock`: the edit appends an ID, and the reload shows it. `TestEditDesiredBusy`: with the lock held elsewhere, `ErrVaultBusy` comes back and the file is unchanged. `TestEditDesiredNoChange`: the manifest's mtime is unchanged.
- [ ] **Step 2: Run** `go test ./internal/commands -run EditDesired`. Expected: FAIL.
- [ ] **Step 3: Implement** `EditDesired`. Rewrite the `add` and `remove` RunE bodies and `SaveDesiredItems` so their load-modify-save happens inside `edit`; "Already selected; nothing added" maps to `ErrNoChange`. User-facing output stays byte-identical.
- [ ] **Step 4: Run** `go test ./...` in `host-cli`. Expected: PASS, including `cli` integration tests. Then `grep -n "manifest.Save" host-cli/internal/cli`, which must return nothing.
- [ ] **Step 5: Commit** `Move desired-state edits from cli into commands`.

### Task 4: Apply, then index, in one place

**Files:**
- Create: `host-cli/internal/commands/apply_index.go`
- Modify: `host-cli/internal/cli/output.go` (delete `applyAndIndex` and `indexAfter`), `host-cli/internal/cli/root.go:264,491,584` (callers)
- Test: `host-cli/internal/commands/apply_index_test.go`

**Interfaces:**
- Produces:
  - `type IndexReport struct { Out io.Writer; Keyword func(IndexProgress); Semantic func(SemanticProgress); Videos VideoIndexOptions }`
  - `func ApplyAndIndex(ctx context.Context, root string, cat *catalog.Catalog, onApply apply.ProgressFunc, idx IndexReport) error`
  - `func IndexAfter(ctx context.Context, root, what string, idx IndexReport) error`. This is today's `indexAfter`, including the `"<what> completed but indexing failed: %w"` wrapping and the final `"<What> complete"` line written to `idx.Out`.
  - `ApplyAndIndex` holds one `LockVault` span across apply and index.

- [ ] **Step 1: Write the failing tests.** `TestApplyAndIndexHoldsOneLockSpan`: during the index phase, a `LockVault` from a fresh context returns `ErrVaultBusy`; use a keyword progress callback to probe. `TestApplyAndIndexSkipsNone`: with strategy `none` and no videos, no `search.db` appears.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement**, moving the bodies from `output.go`. Point the three `cli` callers at the new functions, passing `IndexReport{Out: out, Videos: videos}`.
- [ ] **Step 4: Run** `go test ./...` in `host-cli`. Expected: PASS, and `svalbard apply` output stays byte-identical in `integration_test.go`.
- [ ] **Step 5: Commit** `Lift apply-then-index into commands`.

## Stage 2 — Vault reads and catalog views in commands

### Task 5: Catalog loading in commands

**Files:**
- Create: `host-cli/internal/commands/catalog_load.go`
- Modify: `host-cli/internal/cli/root.go` (delete `loadCatalog` and `loadVaultCatalog` and redirect all calls)

**Interfaces:**
- Produces: `func LoadCatalog(w io.Writer) (*catalog.Catalog, error)` and `func LoadVaultCatalog(w io.Writer, root string) (*catalog.Catalog, error)`, with the same warnings and notes the `cli` versions print today.

- [ ] **Step 1:** Move both functions unchanged. Add `TestLoadVaultCatalogNotesVaultCopy`, ported from the existing `cli` test if one exists, else a fixture vault with a recipe under `catalog.VaultRecipeDir`.
- [ ] **Step 2: Run** `go test ./...` in `host-cli`. Expected: PASS.
- [ ] **Step 3: Commit** `Load catalogs through commands`.

### Task 6: Vault summary and index state

**Files:**
- Create: `host-cli/internal/commands/vault_summary.go`
- Modify: `host-cli/internal/cli/root.go` (`deps.LoadStatus`, `deps.LoadIndexStatus` become mappings)
- Test: `host-cli/internal/commands/vault_summary_test.go`

**Interfaces:**
- Produces:
  - `type VaultSummary struct { Root, Name, Preset string; Desired, Realized, Pending, Updates, Withdrawn int; UsedGB, FreeGB float64; LastApplied string; Platforms []string; IndexStrategy string }`, and `func SummarizeVault(root string, cat *catalog.Catalog) (VaultSummary, error)`. `cat` may be nil, which leaves the catalog-derived counts as the raw manifest figures, as `LoadStatus` does today.
  - `type IndexState struct { Keyword bool; Sources, Articles int64; LastBuilt string; Semantic bool; SemanticNote, Model string; Dims int }`, and `func ReadIndexState(root string) (IndexState, error)`.

- [ ] **Step 1:** Write `TestSummarizeVaultCounts`, porting the figures `LoadStatus` computes (a desired item for another platform is excluded from Desired), and `TestReadIndexStateNoDB` / `TestReadIndexStateWithModel`.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement** by moving the closure bodies, and reduce the closures to field mappings onto `hosttui` types.
- [ ] **Step 4: Run** `go test ./...` in `host-cli` and `host-tui`. Expected: PASS, with the TUI tests unchanged.
- [ ] **Step 5: Commit** `Summarize vaults and index state in commands`.

### Task 7: Catalog view and item details

**Files:**
- Create: `host-cli/internal/commands/catalog_view.go`
- Modify: `host-cli/internal/cli/root.go` (`wizardCatalog` becomes a mapping from `CatalogView`)
- Test: `host-cli/internal/commands/catalog_view_test.go`

**Interfaces:**
- Produces:
  - `type ItemView struct { ID, Type, Strategy, Description, Summary, License string; Tags, Requires, InPresets []string; SizeGB float64; PerPlatform bool; PreviewURL, PreviewAlt string }`
  - `type PackView struct { Name, Description string; Items []string }`, `type GroupView struct { Name string; Packs []PackView }`
  - `type PresetView struct { Name, Description, Region string; ContentGB, TargetGB float64; Items []string; Custom bool }`
  - `type CatalogView struct { Items map[string]ItemView; Groups []GroupView; Presets []PresetView; Regions []string }`
  - `func BuildCatalogView(cat *catalog.Catalog, platforms []string) CatalogView`. Grouping and the loose "Other / individual-items" pack match `wizardCatalog` exactly. `InPresets` lists every preset whose resolved sources include the ID.

- [ ] **Step 1:** Write `TestCatalogViewMatchesWizard`: the embedded catalog's group, pack and source IDs equal what `wizardCatalog` produced before the change. Capture them in the test from the current function before refactoring. Write `TestItemViewDetails` for `wikem`: license, summary, tags and `InPresets` non-empty.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement**, reading license, preview and tags from `catalog.Item`. Rewrite `wizardCatalog` over the view.
- [ ] **Step 4: Run** `go test ./...` in `host-cli` and `host-tui`. Expected: PASS.
- [ ] **Step 5: Commit** `Describe the catalog as a view with item details`.

### Task 8: Draft plans, platforms and index strategy

**Files:**
- Create: `host-cli/internal/commands/draft.go`, `host-cli/internal/commands/vault_options.go`
- Test: `host-cli/internal/commands/draft_test.go`, `host-cli/internal/commands/vault_options_test.go`

**Interfaces:**
- Produces:
  - `type DraftPlan struct { Detail PlanDetail; Documents []DocumentPlan; FreeGB float64 }`, and `func DescribeDraft(root string, cat *catalog.Catalog, m manifest.Manifest, items, platforms []string) DraftPlan`. It works on a copy of `m` with `Desired.Items = items` and `Desired.Options.HostPlatforms = platforms`, using `DescribeVaultPlan` and `BuildPlan`'s document plans. `root == ""` means a new vault: no realized entries and free space from the target path.
  - `func PlatformUpdates(cat *catalog.Catalog, m manifest.Manifest, platforms []string) []string`: installed IDs whose recipe is `PerPlatform()` and whose installed platforms differ from `platforms`.
  - `func SetPlatforms(ctx context.Context, root string, cat *catalog.Catalog, platforms []string, onProgress apply.ProgressFunc) error`: under one lock span, `EditDesired` to save the platforms, then `UpdateVault(ctx, root, cat, PlatformUpdates(...), replace, onProgress)`, where `replace` is true when a platform was removed.
  - `func SetIndexStrategy(ctx context.Context, root, strategy string) error`, accepting `keyword`, `semantic`, `full` and `none` (the values `RunConfiguredIndexWithVideos` accepts), through `EditDesired`.

- [ ] **Step 1:** Write `TestDescribeDraftDoesNotTouchDisk` (manifest bytes are identical after), `TestDescribeDraftNewVault`, `TestPlatformUpdatesFindsPerPlatformRecipe` (a fixture binary recipe with macOS and Linux payloads, installed for macOS only, with Linux added), `TestSetPlatformsRemovalReplaces` (a fake progress run asserts `replace=true`), `TestSetIndexStrategyRejectsUnknown`, and `TestDraftMatchesSavedPlan`: `DescribeDraft` for a selection equals `DescribeVaultPlan` after `EditDesired` saves that selection.
- [ ] **Step 2: Run.** Expected: FAIL.
- [ ] **Step 3: Implement.**
- [ ] **Step 4: Run** `go test ./...` in `host-cli`. Expected: PASS. Run `make verify`.
- [ ] **Step 5: Commit** `Plan drafts and change vault platforms and index strategy`.

## Stage 3 — Shared launcher module

Merge the latest `main` first and re-read `drive-runtime/internal/frontpage/desktop.go`. If the other session changed the launcher, reconcile before extracting. Detail this stage's steps against the file as it is then.

### Task 9: Extract `launcher` module

**Files:**
- Create: `launcher/go.mod` (`module github.com/pkronstrom/svalbard/launcher`), `launcher/instance.go`, `launcher/handoff.go`, `launcher/instance_test.go`, `launcher/handoff_test.go`
- Modify: `drive-runtime/go.mod`, `host-cli/go.mod` (add `replace ... => ../launcher`), `drive-runtime/internal/frontpage/desktop.go`, `drive-runtime/internal/frontpage/desktop_test.go`, `Makefile` (`verify` runs the module's tests)

**Interfaces:**
- Produces, settled when the stage starts against the merged file:
  - `type Instance struct { Dir, Key string }`
  - `func (Instance) TryLock() (*os.File, bool, error)`
  - `func (Instance) Request(command string) (Reply, error)`
  - `func (Instance) StartDetached(exe string, args, env []string, lock *os.File) (*os.Process, <-chan error, error)`
  - `type Handoff`: `New`, `Grant() (string, error)`, `Redeem(w, r)`, `Forget(grant)`
  - The stick keeps `pathsFor` as a thin key derivation: device and inode under `/tmp/svalbard-desktop-<uid>`.
- Tests: the module's tests go through exported calls only. The frontpage tests drive `Launch` and `ServeDesktop`, and every case they covered before still passes.

## Stage 4 — Configurator server

### Task 10: Drafts and API

**Files:**
- Create: `host-cli/internal/configurator/{server.go,api.go,draft.go,deps.go}` with tests beside them
- Modify: `host-cli/internal/cli/root.go` (adds `launch` with `status` and `stop`, and the hidden `launch --serve`)

**Interfaces:**
- `type Deps struct` holds function fields typed with `commands` types:
  - `Catalog func(platforms []string) commands.CatalogView`
  - `Volumes func() []volumes.Volume`
  - `Summary func(root string) (commands.VaultSummary, error)`
  - `Draft func(root string, m manifest.Manifest, items, platforms []string) commands.DraftPlan`
  - `Resolve func(ids map[string]bool) (auto map[string]bool, missing []string)`
  - `Edit func(ctx context.Context, root string, edit func(*manifest.Manifest) error) (manifest.Manifest, error)`
  - `Init`, `ApplyAndIndex`, `Update`, `Import`, `SetPlatforms`, `SetIndexStrategy`, `IndexState`, `Updates`
  - `NewDeps()` wires the real `commands` functions.
- Draft: `{Rev int; Base []string; Items map[string]bool; Explicit map[string]bool; Platforms []string; Region, Preset string}`. A mutation names `rev`, and a stale one gets 409 with the current draft. Save runs `Edit` with a function that compares `m.Desired.Items` to `Base` and returns `ErrDraftConflict{Outside []string}` when they differ.
- Routes (JSON; every POST checks Origin and the session cookie): `GET /api/catalog?platforms=`, `GET /api/vaults`, `POST /api/vaults/open`, `POST /api/vaults/new`, `GET|POST /api/draft`, `POST /api/draft/save`, `POST /api/draft/rebase`, `POST /api/jobs/{apply,create,update,import,index,platforms}`, `POST /api/jobs/cancel`, `GET /api/events` (SSE), `GET /api/items/{id}/preview`, `POST /api/vaults/atlas`.
- Preview: export the fetch-and-normalize step of `toolkit.prepareRecipePreview` as `toolkit.FetchPreview(ctx, recipe catalog.Item, dir string) (file string, err error)`, with the same transform `jpeg-480x300-v1`. The route caches into `os.UserCacheDir()/svalbard/previews/` and returns 404 when there is no image or no network; the page then shows the type's engraving.
- Atlas: runs `<root>/run launch` (the stick's own launcher), and returns 409 when the vault has no `web-launcher` recipe realized.
- Welcome's vault list: `volumes.Detect()` plus the home volume, keeping roots that hold a `manifest.yaml` at the top level or in `svalbard/`, plus vaults opened earlier in this server's lifetime.
- Tests: handler tests with fake `Deps`. Stale rev → 409. A save after an outside edit → 409 with `outside`. Bad Origin → 403. Missing session → 401. A Host other than the bound loopback → 400.

### Task 11: Job runner, identity and events

**Files:**
- Create: `host-cli/internal/configurator/{jobs.go,identity.go,events.go}` with tests

**Interfaces:**
- `type Job struct { ID, Kind, Root string; State string /* running|done|failed|cancelled */; Err string }`
- `func (r *Runner) Start(kind, root string, run func(ctx context.Context, emit func(Event)) error) (Job, error)` returns `ErrJobRunning` when the root has a job. It maps `commands.ErrVaultBusy` to the "another Svalbard window" message.
- The event buffer is a ring of 2,000 events per job. `GET /api/events?since=N` replays from N and then streams.
- `identity.go`: `type VaultID struct { Dev, Ino uint64 }`, `func IdentityOf(root string) (VaultID, error)`. The runner checks it before start and on every apply progress event, and cancels with `ErrVaultReplaced` on mismatch or absence.
- Tests: a reconnect replays progress (Review Focus 5). Replacing the directory mid-job cancels it and closes the draft (Review Focus 3). A held `LockVault` makes `Start` report busy (Review Focus 1).

## Stage 5 — Page

Merge the latest `main` first, including the atlas changes from `catalogue-kinds` if they have landed. Then run impeccable from the vault (`~/.skill-vault/frontend/impeccable/.pi/skills/impeccable`): `context`, then `init` to write `PRODUCT.md` with the user, then a surface `concept-seed` round of workbench structures inside the atlas world. The user locks one before any UI code. Detail this stage's tasks from the locked structure.

### Task 12: Page shell, welcome, new vault and workbench

**Files:**
- Create: `host-cli/internal/configurator/ui/{index.html,style.css,app.js,workbench.js,detail.js,jobs.js}`, embedded with `//go:embed`. Each hand-written file stays under 1,000 lines.
- Reuse the atlas fonts and engravings from `host-cli/internal/weblauncher/ui/vendor/atlas/` and `engraving-*.webp` by embedding them from that package, not by copying them.

**Required behavior** (from the spec): welcome with detected vaults; new vault with target, platforms, preset and region; the workbench with a Tree|Cards toggle, filters by text, type and tag, details in place of the rail, and a rail showing downloads, removals, updates and space; review with Save selection, Apply now or Create vault; downloads with retry and cancel; and header actions for import, platforms, index settings and the stick's atlas.

**Verification:** screenshots at 1440 and 390 pixels wide, `impeccable detect --json` over `ui/`, and keyboard-only operation of the workbench.

## Stage 6 — Tray

### Task 13: `svalbard tray`

**Files:**
- Create: `host-cli/internal/configurator/tray.go` (build-tagged for darwin and linux) and `host-cli/internal/cli/tray.go` (hidden `tray` command)
- Modify: `host-cli/go.mod` (adds `github.com/gogpu/systray`)

**Behavior:** `svalbard launch` starts the tray unless `SVALBARD_NO_TRAY=1`. The menu offers Open, the current job's progress line, Cancel job, and Quit (cancels the job; the menu says so). The tray reads `/api/events` over the per-user socket.

**Verification:** `CGO_ENABLED=0` cross-builds for the four release targets in `scripts/build-release.sh`. A manual macOS check that the menu appears and Quit stops the server.

## End-to-end acceptance

On a clone of the shared minimal vault (add `wikem` and `nhs-medicines` if missing), with `SVALBARD_CACHE_DIRS=~/.models`:

1. `svalbard launch` opens the page, and a second `svalbard launch` reuses it.
2. Create a new vault in a scratch directory from a small selection, then close and reopen the tab during the download.
3. Open the cloned vault, add and remove an item, Save, then run `svalbard add` in a terminal and try to save a second draft. The conflict shows.
4. Apply while `svalbard apply` runs in a terminal. One reports busy.
5. Update an item, import a local PDF, switch the index strategy and rebuild.
6. `svalbard launch stop` cancels the running job and the next apply resumes it.
7. `make verify`. Delete the clone.
