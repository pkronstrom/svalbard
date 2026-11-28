# Web vault configurator

`svalbard launch` opens a browser page on the host that creates a vault, opens an existing one, chooses and reads about its contents, and downloads, updates and removes them. It is a third frontend beside the CLI and the TUI. It uses the atlas's type, palette and density from the drive frontpage. Vault logic stays in `commands`, where the CLI also finds it.

This design builds on the web launcher, now on `main`: the atlas assets in `host-cli/internal/weblauncher/ui/`, the detached launcher in `drive-runtime/internal/frontpage/desktop.go` and the tray in `drive-runtime/cmd/svalbard-tray/`.

## Scope

In the first release:

- A new vault: choose a target disk and platforms, start from a preset, then edit the selection in the workbench and create the vault.
- An existing vault: open it, see its status, pending changes and updates, edit the selection, save or apply, and update installed items.
- Reading each item: description, preview summary and thumbnail, type, size, license, tags, what it requires and which preset includes it.
- Search index settings and rebuild, importing local files, target platforms, and opening the stick's own atlas.
- A tray icon while the server runs.

Out of scope: pasting links or playlists to build a personal vault (a later design; it will extend import), a host app bundle, Windows, access from other machines, and running the configurator from the stick. The host CLI is a separate release download (`scripts/build-release.sh`), so the stick cannot manage itself.

## Architecture

```text
 svalbard launch ──start or reuse──▶ configurator (host-cli/internal/configurator)
   opens browser via one-use link     HTTP + SSE, drafts, job runner
                                           │            ▲
           svalbard tray ──────────────────┘            │ browser
                                           │
 cli (cobra; maps onto hosttui types) ──▶ commands ◀── configurator
                                           │  vault change lock taken here
                                    apply · manifest · catalog
 launcher module (shared, via replace) ◀── drive-runtime/frontpage, configurator
```

The configurator is a new part, `host-cli/internal/configurator`. It uses `commands`, `catalog` and `volumes`, and it takes its assets from `weblauncher`. It cannot live in `weblauncher`, because `catalog`, `apply`, `builder` and `commands` import that package and a server there would close a cycle. It does not live in `internal/cli`, whose `root.go` is already over 1,200 lines.

The configurator does not go through `hosttui.DashboardDeps`. Those callbacks exist because `host-tui` cannot import `host-cli` (`host-tui/dashboarddeps.go`). Their types carry TUI vocabulary, such as index states mapped onto `tui.Status*`, and they drop detail the page needs: `LoadPlan` discards updates and rebuilds. Today several callback bodies hold vault logic inside `cli` closures: the status figures, the index status that opens `search.db`, and the plan mapping. Those bodies move into `commands` functions that return `commands` types. The `cli` closures shrink to mappings onto `hosttui` types, and the configurator calls the same functions. The configurator receives them through a small struct of its own, so handler tests can pass fakes as the TUI's tests do.

### What `commands` gains

The page needs some vault operations that no code offers today. They go in `commands`, so the CLI could offer them too:

- **Save a selection.** The CLI's `add`, `remove` and `SaveDesiredItems` load, change and save `manifest.yaml` in `cli` (`root.go:110,158,1137`). They move into `commands`, which already writes the manifest everywhere else (init, import, update, zim). `commands` becomes the only part that writes the manifest.
- **Describe a draft.** The page's plan for an unsaved selection is `DescribeVaultPlan` plus the document plans, given a copy of the manifest whose `desired.items` holds the draft. This is what `svalbard plan` shows (`root.go:196-204`).
- **Apply, then index.** `cli/output.go` already has `applyAndIndex`, which runs the configured indexing after a completed apply. It moves to `commands`, and the CLI and the configurator both call it. (The `svalbard init` wizard wires no indexing while the dashboard wizard does. That gap is recorded separately and is not part of this design.)
- **Set the index strategy and the platforms of an existing vault.** `Desired.Options.IndexStrategy` is only read today, and `HostPlatforms` is only set at init.
- **Item details.** The catalog's description, preview summary, license, tags, requirements and preset membership, as one record per recipe. `PackSource` carries only a name, a size and a description.

### Vault change lock

Today only indexing locks (`commands/index_lock.go`). Apply loads the manifest once and saves full snapshots while it runs, so a selection saved during an apply is silently overwritten. That already happens between two terminals.

`commands` takes one exclusive lock per vault inside its changing entry points: save a selection, apply, update, import, zim, init, mark current, and every index run. Indexing is included so that "one change at a time" is decided in one place, and a terminal cannot start `svalbard index` during a browser apply. The existing index writer lock stays inside it. **Save and apply** takes the lock once for both. Init takes the lock once the vault directory exists.

The lock is a file lock, so it does not know which window holds it. The configurator checks its own running job first and reports "a job is running here". Only a lock held by another process reports "another Svalbard window is changing this vault". Neither case queues.

### Jobs

At most one long operation (create, apply, update, import, index) runs per vault in the configurator. The lock decides exclusivity. The job runner keeps a bounded buffer of events, so a reopened tab or the tray reads current progress. It also holds the cancel function. Apply, update and index stop through their context, and apply resumes on the next run. Import and init take no context today. Init is short and is not cancellable. Import gains a context so that a large import can stop.

### Process

`svalbard launch` starts or reuses the user's configurator, waits until it answers, and opens the default browser through a short-lived one-use link. `svalbard launch status` prints its address. `svalbard launch stop` cancels any job and stops the server. Plain `svalbard` still opens the TUI.

The server is detached from the terminal, so closing the terminal or the tab does not stop a download. Instances coordinate through one lock and Unix socket per user. Like the stick's, they go in a short per-user directory under `/tmp`, because a socket path under a long cache directory can exceed the 104-byte limit. Two launches share one server, and the server can open several vaults.

The tray runs from the same `svalbard` binary using `gogpu/systray`, which builds with `CGO_ENABLED=0` like the host release. Its menu opens the page, shows the current job's progress, cancels it, and quits. Quitting during a job cancels it after the menu says so. `SVALBARD_NO_TRAY=1` skips the tray, as on the stick.

### Shared launcher module

The stick's launcher implements the lock, socket, readiness wait, one-use link and redemption in `drive-runtime/internal/frontpage/desktop.go`. That code moves into a small shared module that both runtimes import, the way `host-cli` already uses `tui` and `bintree` through `replace`. The module is parameterized by the instance key, the directory and the serve command. The stick keeps its per-vault device-and-inode key, `launch --serve` and its atlas check. The configurator uses the user ID and `launch --serve` on the host binary.

The module gets its own tests through its exported calls. The stick's launcher tests currently call private names (`pathsFor`, `tryLock`, `desktopSession`), so they are rewritten to drive `Launch` and `ServeDesktop` from outside. The stick's behavior must not change, and its rewritten suite proves it.

### Security

The server binds loopback only and checks the exact Host and Origin. Every change is a same-origin POST. The session key comes from the one-use link, and the browser never sees it in a URL afterwards. These are the atlas's rules; the configurator writes to disks, so it needs them at least as much.

## The page

The atlas lends four things: its type, palette and density, and one signature move chosen at build time. Navigation and controls are standard web components. The layout follows what a web page does well, not the TUI's screens.

```text
New:  Target ─ Start from preset ─┐
Open: pick a vault ───────────────┴─▶ Workbench

┌ Svalbard · KINGSTON 64 GB · default-32 ───── Downloads 2/14 ┐
│ [filter…]  type▾ tags▾  [Tree|Cards]                         │
├───────────────────────────────┬──────────────────────────────┤
│ Medicine               3/7    │ Selection        41.2 / 58 GB│
│  [x] WikEM         0.2 GB  ▸  │ [██████████████░░░░░░]       │
│  [x] NHS medicines 0.1 GB  ▸  │ + 12 to download   18.4 GB   │
│  [ ] MSD manual    3.1 GB  ▸  │ - 2 to remove       1.1 GB   │
│  [~] kiwix-serve   automatic  │ * 3 updates         0.6 GB   │
│ Maps & Geodata         0/12   │ Search index: keyword        │
│ AI models              1/9    │ [ Review ]                   │
└───────────────────────────────┴──────────────────────────────┘
```

- **Welcome** lists detected vaults with their preset, item count and pending updates, and offers a new vault.
- **New vault** asks for the target (detected volumes, a typed path with its free space, and target platforms), then a starting preset and region. Both lead to the workbench with the preset's items selected.
- **Workbench** is one screen for new and existing vaults. The list shows the catalog as a tree of groups and packs, or as cards. A specialization pack can be ticked as a whole, which is the pack builder the earlier brief asked for (`docs/plans/2026-09-30-minimal-configuration-web-ui-design.md`). Filters work by text, type and tag. Opening an item shows its details in place of the selection rail. The rail shows what the draft changes against what is installed: downloads, removals, updates and the space left. Header actions open import, platforms, search index settings and the stick's atlas when the vault has the `web-launcher` recipe.
- **Review** lists the plan with build requirements, document plans and the storage note. It offers **Save selection** for an existing vault, and **Apply now** or **Create vault** to start the job.
- **Downloads** shows each item's state and progress, failed items with their errors and a retry, and a cancel. It stays reachable from the header while a job runs.

Thumbnails are fetched during apply today, so an item that is not installed has none. The configurator fetches a recipe's preview on demand into the user's cache with the same normalization `toolkit` uses for the drive. It falls back to the atlas's engraving for the item's type when offline or when the recipe has no image.

## State

The manifest's `desired.items` stays the only saved truth, and a preset name is only provenance. The planner treats `desired.items` as the complete set (`planner/plan.go`), so it holds the effective selection, automatic dependencies included, as the wizard saves it today (`selectedIDList`, `host-tui/internal/wizard/model.go`). Explicit and automatic IDs are kept apart only while editing. The page resolves dependencies on each change and shows automatic items apart, and removing the last item that needs a dependency drops that dependency from the draft. When an existing vault opens, the items that the rest of the selection requires are shown as automatic.

The draft (selection, region, platforms) lives in the configurator per open vault, so every tab and the tray see the same draft. It carries a revision number, and each change names the revision it was made against. A change against an older revision is refused and the tab refreshes. The draft also keeps the saved `desired.items` it started from. On save, under the change lock, the configurator reloads the manifest. If `desired.items` changed since the draft began, for example by a CLI `add` or an import, the page shows what changed elsewhere. It offers to carry the draft's own additions and removals over onto the current selection; it never overwrites silently. An unsaved draft is lost when the server stops, and leaving it in the page asks first.

A new vault touches the disk only at **Create**, which initializes the vault with the effective IDs, preset, region and platforms and then starts apply and index. **Save selection** writes `desired.items` under the change lock. **Apply now** saves, applies and indexes under one lock span, as `svalbard apply` does.

### Platforms on an existing vault

Saving new platforms alone changes nothing on disk. The planner counts an item as installed when any entry has its ID, and only `web-launcher` is repaired for a platform mismatch today (`commands/plan_documents.go`). So a platform change also schedules an update of every installed recipe whose payload depends on the platform. When a platform is removed, those updates replace the installed copies, so the old platform's files go. Review lists these updates with their sizes before anything runs. Verification uses a real multi-platform binary recipe, not only `web-launcher`.

### Vault identity

A vault is identified by its root directory's device and inode when it opens, the way the stick's tray already checks (`sameVault`, `drive-runtime/cmd/svalbard-tray/main.go`). The configurator checks that identity before every job, and the running job checks it between items. If the identity changes or the root is gone, the job is cancelled and the vault's draft is closed with a message. This keeps an unplugged stick, or a different disk mounted at the same path, from receiving the rest of a job. Writers still create parent directories by path (`downloader.go`, `apply.go`), so a write already in progress when the disk goes can land on the empty mount point. That narrow window is a known limit.

## Failures

- A failed item stays in the job log with its error. Other items continue, as apply does now.
- Recovery depends on the operation. A cancelled or killed apply leaves the vault resumable, and the next apply reconciles it. A cancelled or failed update restores the old copy (`apply.go`), and apply never schedules updates, so the item keeps its old version. The updates list still shows it, because updates are found from changed recipes, and the user retries from there. An interrupted index is started again from search index settings. No operation's intent is stored across a server restart, and none needs to be.
- A vault that disappears or changes identity during a job ends the job with an error (see Vault identity). The server stays up.
- A vault whose manifest or recipe copy cannot load shows its error on the welcome screen and does not block other vaults.
- A change lock held by another process reports the other window and does not queue.
- A tab that loses the server shows that the session ended and how to run `svalbard launch` again.

## Build order

1. Move the manifest writes from `cli` into `commands`, add the vault change lock to the `commands` entry points, and lift `applyAndIndex` into `commands`. This fixes today's lost-save race on its own.
2. Move the vault logic in the `cli` callback bodies into `commands` functions, and add the draft plan, index strategy, platforms and item-details functions. The TUI's tests must pass unchanged.
3. Extract the shared launcher module and rewrite the stick's launcher tests to go through its exported calls.
4. Configurator server: API, job runner, SSE and `svalbard launch`.
5. Page. Start with impeccable's `init` (writes `PRODUCT.md`) and a round of candidate workbench layouts inside the atlas style, then build.
6. Tray.

## Verification

- Handler tests against a fake of the configurator's struct of `commands` functions.
- Lock tests in which the CLI and the server compete for one vault, including an index run, and a draft saved after a CLI `add` changed the selection.
- An identity test that replaces the vault directory at the same path during a job.
- An end-to-end run on a clone of the shared minimal vault (`~/.cache/svalbard-scratch/shared-vault/`), adding `wikem` and `nhs-medicines` to the clone if they are missing: create, edit, save, apply, close and reopen the tab, update, remove and import, with `SVALBARD_CACHE_DIRS=~/.models`.
- Screenshots at 1440 and 390 pixels wide, and impeccable's `detect` over the finished UI.
- The stick launcher's suite, the TUI's suite and `make verify`.
