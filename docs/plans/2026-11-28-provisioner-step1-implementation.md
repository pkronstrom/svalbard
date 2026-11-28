# Provisioner step 1 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rebuild the configurator page as the provisioner's shell and core flows: cover, create (target, edition), overview, recipes, updates, custom content, configuration, review, operations and completion, on the current engine.

**Architecture:** Drafts move from server memory to a host-side store and become the only thing the page edits; the drive is written only by one Synchronize job after review. The server derives every item's state, the ready check and target identity, so the page renders without logic of its own worth testing. The UI is rewritten as small ES modules, one per screen, inside one shell.

**Tech Stack:** Go 1.24 (`net/http`, `golang.org/x/sys/unix`), plain ES modules and CSS, no build step. Fonts and atlas assets from `weblauncher.AtlasFiles()` under `/atlas/`.

**Spec:** `docs/plans/2026-11-28-provisioner-design.md`, which rests on the owner's *Svalbard provisioner guide* and *cover addendum*.

## Global Constraints

- The page changes vaults only through `commands`; every write holds the vault's change lock (`commands.LockVault`).
- No drive writes while staging. The only writes: Synchronize (create or apply + staged updates + index), the explicit Add-a-file import, platform and search-index changes from Configuration (each behind its own confirm), flush and eject.
- Saved `desired.items` stays authoritative and preset names are provenance; explicit and automatic selections stay distinct (presets checkpoint).
- Keyword indexing stays automatic by default; `none` skips it (search checkpoint).
- Loopback security unchanged: exact Host, exact Origin on non-GET, session key header, one-use handoff.
- Tokens: paper `#F7F7F2`, ink `#171B1C`, teal `#35585E`, glacier `#B9C9C6`, ochre `#A18A64`; EB Garamond headings, IBM Plex Mono metadata, system sans only for dense controls; square corners, 1 px and double hairline rules; no cards, shadows, gradients, paper ageing, repeated illustrations, catalogue thumbnails.
- Geometry: spine 52 px, index column 240 px, main flexes with `min-width: 0`. Primary action bottom right in the footer bar. Two cover actions visible without scrolling at 1280×800.
- No colour-only meaning: every state has a word. Visible focus, labelled controls, `prefers-reduced-motion` respected, no hand-written file over 1000 lines.
- Never show a figure the engine does not have (no invented peak space, health, or progress).
- Test vaults: clones of `~/.cache/svalbard-scratch/shared-vault/` (`cp -c -R`), applied with `SVALBARD_CACHE_DIRS=~/.models`. Never open `~/svalbard` or `/Volumes/SVALBARD/svalbard`.

## Review Focus

1. A terminal `svalbard add/remove` while the page holds a staged draft: Synchronize must refuse with the outside change listed and offer Keep both, never overwrite. (Task 5 test `TestSyncRefusesOutsideChange`.)
2. The drive swapped or unplugged between Review and Synchronize, for both a new target and an existing vault: refused before any write. (Task 4 `TestTargetReplacedIsRefused`, Task 5 `TestSyncChecksIdentity`.)
3. Server restart with a staged draft and with a job running: the draft comes back intact; the job is gone and the vault shows its real state, not "running". (Task 2 `TestStoreSurvivesRestart`, Task 12 browser check.)
4. Unticking an item that a still-selected item needs: it stays, as Auto, with the needing item named. (Task 3 `TestStateNamesWhatNeedsAnAutoItem`.)
5. A deferred target that turns out too small, or a target that already holds a vault: Review blocks with the reason; a vault target offers Open instead. (Task 4 `TestTargetRules`.)

---

### Task 1: Edition labels

**Files:**
- Modify: `host-cli/internal/catalog/catalog.go` (`Preset`), `presets/*.yaml` (16 files), then `scripts/sync-catalog.sh` to mirror into `host-cli/internal/catalog/embedded/presets/`
- Modify: `host-cli/internal/commands/catalog_view.go` (`PresetView`)
- Test: `host-cli/internal/catalog/catalog_test.go`, `host-cli/internal/commands/catalog_view_test.go`

**Interfaces:**
- Produces: `catalog.Preset.Label string` (`yaml:"label,omitempty"`); `commands.PresetView.Label string`, `PresetView.Finnish string` (the `finland-<size>` preset that extends this default one, empty if none).

- [ ] **Step 1:** Test `TestBuiltinPresetsHaveLabels`: every built-in default and finland preset has a non-empty Label; `default-128` is "Scholar", `default-2tb` "Repository", `finland-128` "Scholar".
- [ ] **Step 2:** Test `TestPresetViewPairsFinnishEdition`: in `BuildCatalogView`, the `default-128` view has `Finnish == "finland-128"`; `finland-128` has `Finnish == ""`.
- [ ] **Step 3:** Run both; expected FAIL (no field).
- [ ] **Step 4:** Add the field and labels (2 Essentials, 32 Expedition, 64 Pioneer, 128 Scholar, 256 Polymath, 512 Custodian, 1tb Archivist, 2tb Repository; finland files get the same label), run `scripts/sync-catalog.sh`, fill `Label`/`Finnish` in `BuildCatalogView` (pair by a finland preset whose `Extends` contains the default's name).
- [ ] **Step 5:** `cd host-cli && go test ./internal/catalog/ ./internal/commands/` and `scripts/sync-catalog.sh --check`; expected PASS.
- [ ] **Step 6:** Commit "Give presets edition labels".

### Task 2: Draft store

**Files:**
- Create: `host-cli/internal/configurator/store.go`, `store_test.go`

**Interfaces:**
- Produces:
  - `type Store struct{ Dir string }`, `func NewStore(dir string) *Store`, `func DefaultStoreDir() (string, error)` (`os.UserConfigDir()/svalbard/configurator`)
  - `func (s *Store) SaveDraft(d *draft) error` (atomic: temp file + rename, 0600), `LoadDrafts() ([]*draft, error)` (skips unreadable files, reporting them), `DeleteDraft(id string) error`
  - `type Recent struct{ Root, Label string; Opened time.Time }`, `func (s *Store) TouchRecent(root, label string) error`, `Recents() ([]Recent, error)` (newest first, at most 8)

- [ ] **Step 1:** Tests: `TestStoreRoundTrip` (all draft fields survive), `TestStoreSurvivesRestart` (a new `Store` on the same dir loads what the first saved), `TestStoreSkipsCorruptFile`, `TestRecentsNewestFirstAndCapped`.
- [ ] **Step 2:** Run; FAIL.
- [ ] **Step 3:** Implement. `draft` gets JSON tags; its maps serialize as sorted lists.
- [ ] **Step 4:** `go test ./internal/configurator/ -run Store`; PASS.
- [ ] **Step 5:** Commit "Keep provisioner drafts on this computer".

### Task 3: Drafts by id, item states, staged updates

**Files:**
- Modify: `host-cli/internal/configurator/draft.go`, `api.go`, `server.go`, `deps.go`, `server_test.go`
- Create: `host-cli/internal/configurator/state.go`, `state_test.go`

**Interfaces:**
- Consumes: `Store` (Task 2); `commands.PlanDetail`.
- Produces:
  - `draft` gains `ID string`, `Updates map[string]bool`, `Label string`, `Stage string`, `Target targetInfo` (Task 4 fills it); `Root` may be empty for a new draft.
  - `func itemStates(d *draft, installed map[string]bool, available []string, needs map[string][]string) map[string]ItemState` where `type ItemState struct{ State string; NeededBy []string }` and State is one of `installed`, `add`, `auto`, `remove`, `update`, `update-available`.
  - `Deps.Installed func(root string) (map[string]bool, error)` (ids with realized entries); `Deps.Needs func(ids []string) map[string][]string` (for each automatic id, the selected ids that require it).
  - `DraftView` gains `ID`, `States map[string]ItemState`, `Updates []string` (staged), `Available []commands.PlanItem` (updates available), `Changes int` (add + remove + update counts), `Label`, `Stage`, `Target`; drops `Unsaved`.
  - Routes (all POST bodies carry `rev`; stale → 409):
    `POST /api/drafts/new {preset, region, platforms}` · `POST /api/drafts/open {root}` (reuses the draft already stored for that root) ·
    `GET /api/drafts/{id}` · `POST /api/drafts/{id}/items {ids, on}` · `POST /api/drafts/{id}/updates {ids, on}` ·
    `POST /api/drafts/{id}/edition {preset}` (new drafts: replaces explicit items with the preset's) · `POST /api/drafts/{id}/stage {stage}` ·
    `POST /api/drafts/{id}/rebase` · `POST /api/drafts/{id}/discard` (deletes the draft) .
    `/api/draft*` routes and `/api/draft/save` are removed.
  - `GET /api/state` returns `volumes`, `vaults` (detected), `recents` (only those whose manifest still loads, each with `available bool`), `drafts` (new-vault drafts to resume: id, label, edition, stage, updated).

- [ ] **Step 1:** State tests in `state_test.go`: `TestStateOfSelectedInstalledItem` (installed), `TestStateOfNewSelection` (add), `TestStateNamesWhatNeedsAnAutoItem` (auto, NeededBy = ["zim-wikem"]), `TestStateOfDroppedInstalledItem` (remove), `TestStagedUpdate` (update), `TestUnstagedUpdate` (update-available); unselected uninstalled items are absent from the map.
- [ ] **Step 2:** Server tests rewritten onto ids: `TestOpenTwiceReusesTheDraft`, `TestStaleRevisionIsRefused`, `TestNewDraftNeedsNoTarget`, `TestEditionReplacesExplicitItems`, `TestStagingWritesNothing` (after items, updates and edition changes the fake vault's manifest is unchanged), `TestDiscardDeletesTheStoredDraft`, `TestStateListsResumableDrafts`, `TestReopeningAVaultPicksUpOutsideChanges` (kept, onto ids), `TestRebaseKeepsBoth` (from the old save-conflict test, now driven through rebase only).
- [ ] **Step 3:** Run; FAIL.
- [ ] **Step 4:** Implement: `Server` holds `store *Store` and `drafts map[string]*draft`; every successful change saves the draft; `New(deps, key, store)`. Ids: `v-` + first 16 hex of sha256(canonical root) for vaults, random `n-` + 16 hex for new drafts.
- [ ] **Step 5:** `go test ./internal/configurator/`; PASS.
- [ ] **Step 6:** Commit "Stage vault changes in stored drafts with per-item state".

### Task 4: Targets and their identity

**Files:**
- Modify: `host-cli/internal/volumes/detect.go` (+ test), `host-cli/internal/configurator/api.go`
- Create: `host-cli/internal/configurator/target.go`, `target_test.go`

**Interfaces:**
- Produces:
  - `volumes.Volume` gains `FSType string`, `Removable bool` (where the platform says so; false otherwise).
  - `type targetInfo struct{ Path string; Volume string; FSType string; FreeBytes int64; FSID string }` (FSID from `unix.Statfs` of the nearest existing ancestor, as hex).
  - `func inspectTarget(path string) (targetInfo, error)` — errors: not absolute; a vault already there (`errVaultAtTarget`, with the root); not writable.
  - `func (t targetInfo) stillSame() error` → `ErrVaultReplaced` when the FSID or presence changed.
  - `POST /api/drafts/{id}/target {target}`: new drafts only; stores `targetInfo`, recomputes free space for the plan.
  - `volumeInfo` gains `fs_type`, `free_bytes`, `vault` (root if it already holds one).

- [ ] **Step 1:** Tests: `TestTargetRules` (relative path refused; existing vault refused with its root; a fresh dir under t.TempDir accepted with FreeBytes > 0), `TestTargetReplacedIsRefused` (record, then replace the ancestor dir by another mount stand-in via a seam `statfsID` → `stillSame` errors), `TestDetectReportsFSType` (Linux/macOS mount parsing fixture).
- [ ] **Step 2:** Run; FAIL.
- [ ] **Step 3:** Implement.
- [ ] **Step 4:** `go test ./internal/volumes/ ./internal/configurator/`; PASS.
- [ ] **Step 5:** Commit "Choose a new vault's target separately and check it before writing".

### Task 5: Synchronize

**Files:**
- Create: `host-cli/internal/commands/sync.go`, `sync_test.go`
- Modify: `host-cli/internal/configurator/jobroutes.go`, `deps.go`, `jobs.go`, `jobs_test.go`

**Interfaces:**
- Produces:
  - `func SyncVault(ctx context.Context, root string, cat *catalog.Catalog, updates []string, onApply apply.ProgressFunc, idx IndexReport) error` — one lock span: `ApplyVault`, then `updateVault(ids, replace=false)` when ids, then `IndexAfter(..., "Synchronize", idx)`.
  - `Deps.Sync func(ctx, root string, updates []string, onApply apply.ProgressFunc, idx commands.IndexReport) error`.
  - Job kinds: `sync` (create when the draft is new, else apply), `import`, `index`, `platforms`. Kinds `apply`, `create`, `update` are removed.
  - `JobView` gains `Request json.RawMessage` (the body that started it) so the page retries the same job.
  - After a successful sync the draft's `Base`, `Updates` and `New` reset and the draft is deleted from the store when it holds no changes; the vault is touched in Recents.

- [ ] **Step 1:** `commands` test `TestSyncVaultHoldsOneLockSpan` (apply, update and index all see the lock; mirrors `TestUpdateAndIndexHoldsOneLockSpan`), `TestSyncVaultSkipsUpdateWithoutIds`.
- [ ] **Step 2:** configurator tests: `TestSyncRefusesOutsideChange` (409 with outside ids, manifest untouched), `TestSyncChecksIdentity`, `TestSyncRefusesStaleRev`, `TestSyncCreatesANewVaultAtItsTarget` (Init called with the draft's items, preset, region, platforms), `TestSyncWithoutTargetIsRefused`, `TestRetryCarriesTheRequest`, `TestLockReleasedWhenStartRefuses` (kept from the old suite, onto sync).
- [ ] **Step 3:** Run; FAIL.
- [ ] **Step 4:** Implement; remove the replaced kinds and their tests' old names.
- [ ] **Step 5:** `go test ./internal/commands/ ./internal/configurator/`; PASS.
- [ ] **Step 6:** Commit "Write a vault only through one reviewed Synchronize job".

### Task 6: Ready check, flush and eject

**Files:**
- Create: `host-cli/internal/configurator/ready.go`, `ready_test.go`, `eject_darwin.go`, `eject_other.go`

**Interfaces:**
- Produces:
  - `type ReadyReport struct{ Ready bool; Checks []Check }`, `type Check struct{ Name, Detail string; OK bool }` with checks "Nothing left to download or remove", "Staged updates installed", "Search index built" (omitted when strategy is `none`).
  - `func readyReport(m manifest.Manifest, plan commands.PlanDetail, staged []string, index commands.IndexState) ReadyReport`
  - `GET /api/vaults/ready?root=` · `POST /api/vaults/eject {root}`: flushes (`unix.Sync`), then on darwin runs `diskutil eject <mount>` only when root is under `/Volumes/<name>`; returns `{ejected bool, message}`; other platforms return `ejected:false` and the instruction text.

- [ ] **Step 1:** Tests: `TestReadyWhenNothingPending`, `TestNotReadyListsWhatRemains`, `TestIndexCheckSkippedForNone`, `TestEjectRefusesPathsOutsideVolumes` (via the `ejectCommand` seam; no command runs for `/Users/x/svalbard`), `TestEjectRunsDiskutilForVolumes` (seam records `diskutil eject /Volumes/KINGSTON`).
- [ ] **Step 2:** Run; FAIL. **Step 3:** Implement. **Step 4:** PASS.
- [ ] **Step 5:** Commit "Report a ready check and prepare a drive for removal".

### Task 7: Shell, routing and cover

**Files:**
- Replace: `host-cli/internal/configurator/ui/index.html`, `style.css` → `ui/base.css` (tokens, type, controls), `ui/shell.css` (spine, index, footer bar, drawer), `ui/pages.css`
- Replace: `ui/app.js` → `ui/app.js` (state, api client with key header, router, shell render), `ui/cover.js`
- Delete: `ui/workbench.js`, `ui/jobs.js` (their parts move to the screen modules of Tasks 8–11)
- Modify: `host-cli/internal/configurator/ui_test.go` (asset list), `ui.go` (no-cache headers on UI assets)

**Interfaces:**
- Produces (in `app.js`): `app` (catalog, state, draft, vault, jobs), `api(method, path, body)`, `route()` parsing `#/…`, `go(path)`, `el`, `icon`, `gb`, `shell({index, main, footer})`, `footerBar({status, primary, secondary})`, `banner(text, kind)`. Every screen module exports `render(params) → {index?, main, footer}`.
- Routes: `#/` cover · `#/new/target/<id>` · `#/new/edition/<id>` · `#/d/<id>/overview|recipes|custom|updates|config|review|ops|done`.

- [ ] **Step 1:** Update `TestServesThePageAndAtlasAssets` with the new asset list and `Cache-Control: no-cache` on `/app.js`; FAIL; implement `ui.go`; PASS.
- [ ] **Step 2:** Build the shell and cover per the addendum: masthead ("SVALBARD / OFFLINE KNOWLEDGE ARCHIVE", "VOL. II / THE PROVISIONER"), double hairline, "The Assembly Room" + subtitle, Create a new vault (primary, "Assemble a Svalbard edition") and Open existing vault ("Update, extend or repair", opens a list of detected vaults plus "Choose a folder…"), Recent vaults and Detected storage columns, footer line, engraving slot (Task 13 fills it). Resumable drafts list under Recent vaults when any. Storage rows: a volume with a vault opens it; blank media starts Create with that target.
- [ ] **Step 3:** Browser check at 1440×900, 1280×800, 768: both actions above the fold; Tab order masthead → actions → lists.
- [ ] **Step 4:** Commit "Rebuild the provisioner shell and cover".

### Task 8: Create: target and edition

**Files:**
- Create: `ui/create.js`

**Interfaces:**
- Consumes: `POST /api/drafts/new`, `/target`, `/edition`, `/stage`; `PresetView.Label`, `.Finnish`, `.ContentGB`, `.TargetGB`.

- [ ] **Step 1:** Target screen (plate 02): detected volumes as a register (name, filesystem, free bytes in one unit, "holds a vault · Open" for taken ones), "Choose a folder…" path field, and "Decide later" as the secondary action. Never formats; selecting writes nothing.
- [ ] **Step 2:** Edition screen (plate 03): register of editions (label, "Designed for 128 GB", resolved estimate "about 98 GB", fit note against the target when known), "Add Finnish material" checkbox, the selected edition's description and illustration slot. Primary "Use Scholar" → Review; secondary "Customize contents" → Recipes.
- [ ] **Step 3:** Browser check of both screens at three widths; Back/reload keep the draft and stage.
- [ ] **Step 4:** Commit "Create a vault: target and edition".

### Task 9: Overview

**Files:** Create `ui/overview.js`

- [ ] **Step 1:** Plate 04 and the preferred render: title = label, "Scholar · customized edition" line, one storage line "Installed 6.7 GB · Free 8.7 GB" with a bar, then intent links: "N updates available", "Add or remove recipes", "Add custom content", "Open the atlas" (existing vault only). "Review N changes" in the footer only when the draft has changes; no checkboxes, previews or second storage panel.
- [ ] **Step 2:** Browser check; commit "Vault overview".

### Task 10: Recipes register

**Files:** Create `ui/recipes.js`

- [ ] **Step 1:** Plate 05/06: heading with All / Installed / Available / Modified (Modified = has a change), search; collections as collapsible groups (open when filtered, remembered per draft), pack bands with a pack checkbox whose scope is the visible rows when filtered ("Add 3 matching"); rows: checkbox, label (or id) and description, state word from `States` (Installed / Add / Auto · needed by X / Remove / Update), size right-aligned. A row expands in place: description, what it needs, what needs it, presets that include it, license, provenance (strategy), size per platform. Unticking an Auto row explains why it stays.
- [ ] **Step 2:** Footer: "Draft · 3 changes staged · Undo all" (discard after confirm) and "Review changes".
- [ ] **Step 3:** Browser check incl. keyboard (Space toggles, Enter expands); commit "Recipes register with per-item state".

### Task 11: Updates, custom content, configuration

**Files:** Create `ui/updates.js`, `ui/custom.js`, `ui/config.js`

- [ ] **Step 1:** Updates (plate 16, step-1 subset): register of available updates (id, size) with stage checkboxes and "Stage all"; staged ones show "Update" in Recipes and REPLACE in Review. No versions or pins yet (blocker list).
- [ ] **Step 2:** Custom content (plate 07, step-1 subset): register of `local:` items (name, size, imported date from realized entries), "Add a file" dialog (absolute path, validation inside the dialog, closes only when the job is accepted, says it writes to the vault now); removal is staged like any recipe.
- [ ] **Step 3:** Configuration (plate 17 subset): target (path, filesystem, free), platforms with the re-download estimate and an explicit Apply-now confirm, search index with "Save" and "Save and rebuild" (rebuild uses the chosen mode).
- [ ] **Step 4:** Browser check; commit "Updates, custom content and configuration".

### Task 12: Review, operations, completion

**Files:** Create `ui/review.js`, `ui/ops.js`, `ui/done.js`

- [ ] **Step 1:** Review (plate 19): target identity line (path, filesystem, free), then ADD / REPLACE / REMOVE / RETAINED sections grouped by collection with sizes, automatic additions named with what needs them; totals "Download 98 GB · Remove 1.2 GB · Free afterwards 141 GB · Build space 3 GB" (build figures only when the plan has them); blocked plans (no target, does not fit, target holds a vault, missing items) say why and disable the action; removals need a second explicit "Also remove N items" confirm. Primary: "Create vault" or "Synchronize vault".
- [ ] **Step 2:** Operations (plate 20): one job view for every kind: overall "42 of 212 items", current item progress, stage (Download / Build / Index), log tail behind "Details", Stop, retry with the original request; reattaches after reload; shows the server's real state after a restart.
- [ ] **Step 3:** Completion (plate 21): the ready report's checks, "Archive ready" only when Ready, warnings otherwise; Open the atlas, Back to the vault, Eject / how to eject.
- [ ] **Step 4:** Flow checks on scratch clones (design doc's list); commit "Review, operations and completion".

### Task 13: Artwork

**Files:** Create `ui/art/field-kit.webp`, `ui/art/edition-<label>.webp` (7), referenced by `cover.js` and `create.js`

- [ ] **Step 1:** Generate the field-kit engraving and the seven edition engravings with Codex image generation (fine black linework on transparent/paper ground, matching the guide's plate 30 and the addendum's Fig. 01; no text in the image), or draw SVGs if those read better. Keep each under 200 KB.
- [ ] **Step 2:** Check at 1440 and 768 that the cover engraving stays beside the actions and hides below 768; one edition illustration at a time; none in work views.
- [ ] **Step 3:** Commit "Add the provisioner's engravings".

### Task 14: Acceptance and docs

**Files:** Modify `docs/usage.md` (launch section); create nothing else in the repo.

- [ ] **Step 1:** `make verify`; PASS.
- [ ] **Step 2:** Screenshots of every step-1 plate at 1440×900, 1280×720, 768 into `.impeccable/audit/accept/` (scratch, not committed) and a PASS / FAIL / BLOCKED / N/A table per plate for the owner, with unsupported features listed as blockers.
- [ ] **Step 3:** Update the `svalbard launch` section of `docs/usage.md` for the new flows; commit "Document the provisioner".
