# Contracts

The rules each finished area relies on. A change that breaks one needs a reason and a new rule
here. Read the section for the area you touch before planning a change to it.

## Vault state

- **`desired.items` is the saved truth.** It holds the effective selection, automatic
  dependencies included. Preset names are provenance only: editing a preset later never adds or
  removes items on a vault that started from it.
- **Explicit and automatic selections stay distinct while editing** (wizard, configurator).
  Removing the last item that needs a dependency drops the dependency, unless it was chosen
  explicitly.
- **Nothing is overwritten silently.** A save that meets a selection changed elsewhere (a CLI
  `add`, an import, another tab) reports what changed and offers to carry its own changes over.
- **Acquisition hashes, file checksums and builder cache fingerprints are separate.** Acquisition
  hashes are computed on recipe load and persisted in the manifest only after a successful
  install; updates are found by comparing them.
- **One change at a time per vault.** `vaultlock.Lock` (`host/cli/internal/vaultlock`) is
  taken by every changing entry point: save, apply, update, import, init and every index run.
  The configurator reports its own running job as "a job is running here", and only another
  process's lock as "another Svalbard window".
- **Apply is resumable.** A cancelled or killed apply is reconciled by the next one. An update
  sets the installed copy (and its unpacked tree) aside and restores it on failure. A failed
  build removes its output; a leftover output counts as built only when the recipe's verify
  steps pass.

## Recipes and acquisition

- **Builds that run npm, npx, node, zimit, warc2zim or browsertrix-crawler always run in the
  tools containers** (`-node`, `-browser`), never from the host `PATH`. The host pins the image in
  `ToolsImageVersion` (`host/cli/internal/builder/builder.go`); see
  [releasing.md](releasing.md).
- **`npm ci` runs with `--ignore-scripts`**: the vault is mounted read-write in the build
  container.
- **Relations reach the drive only through `recipes.json` and `actions.json`.** The drive reads
  no recipe files.
- **A vault's recipe copy never reads `path:` entries**, even when the path exists on this
  computer, so a vault handed over cannot make apply copy host files onto it.
- **Program archives unpack into `<archive>.unpacked/`**, and a bare `.gz` program into
  `<name>.gz.unpacked/`. Each tree belongs to its archive: it is removed, set aside and restored
  with it (`lib/bintree`).
- **A download stopped by the network is tried again**: a server error, a dropped connection or
  a stall is retried after 2, 10 and 30 s (`downloader.RetryDelays`), each attempt resuming the
  partial file. A failed write to the drive, a cancel or a wrong checksum is not retried.
- **An item made of several files reports progress as one**: its files add up, with no total
  of their own, so the page measures them against the item's planned size.

## Document collections

- **A collection's realized entries are its complete file set**, one per document under
  `books/<id>/`. A failed document fails the item, and the documents that arrived are still
  recorded.
- **A local source that cannot be read keeps its installed files** (`catalog.UnreadableSource`):
  a missing file, a missing or empty folder, and every `path:` entry of a vault's recipe copy.
- **Collection ids are unique regardless of letter case**, and file names must be storable on
  exFAT.

## Search

- **Keyword indexing is automatic by default;** `index_strategy: none` skips it. Meaning search
  and video speech are opt-in, off until a person chooses them, and saved in
  `desired.options.index` (`meaning`, `speech`, `model`, `exclude`, `speech_exclude`). A vault
  without that block reads `semantic` or `full` as meaning search on. Writing the block keeps
  `index_strategy` only as the keyword switch, because the drive reads it (`SkillsIndexed`). A run
  builds keyword, then video speech, then meaning search, under one writer lock. Speech without
  Docker is skipped with a message; it never fails the run.
- **Opt-in work is priced before it runs.** Review and the Search page show what each stage
  covers and an ETA (`commands.PlanIndex`) from rates measured on this computer
  (`~/Library/Caches/svalbard/index-rates.json` or the platform's cache dir), with built-in
  estimates until a run measures them.
- **Exclusions name recipes, not files**: an item ID, `item/<path in its ZIM>` (`item/` for the
  archive's own pages) or a document's vault path, so they survive an update that renames an
  archive. A built-in-index archive's pages cannot be embedded; its documents and videos can.
- **Sources are replaced atomically.** A source is extracted completely before its old articles
  are replaced, so a failed extraction keeps the previous searchable source. Removed sources are
  pruned with their vectors. A missing or unreadable `books/` or `zim/` is never a prune.
- **Identity is size and modification time** (and a ZIM's UUID). These are index cache keys,
  separate from file checksums and acquisition hashes.
- **Semantic data is published only when complete**, under the exact model's contract (path,
  hash, prefixes, dimensions). An interrupted build with the same contract resumes; a changed
  model rebuilds. A changed source selection does not: it drops the vectors of sources left out
  and embeds the ones added (`SemanticContract.Identity`), because re-embedding a vault for one
  ticked archive costs an hour. Readers that find incomplete or mismatched semantic data fall
  back to keyword search, visibly.
- **`source_selectors` is also the drive's retrieval switch.** Empty re-ranks keyword candidates
  by vector; a list adds independent vector matches (`engine.hybridContext`). Meaning search must
  find related articles that share no words, so a configured build always writes a non-empty
  list (`index.IncludeList`), even with nothing excluded.
- **Meaning matches keep a third of a blended list.** Results from the archives' own indexes are
  ranked by keyword evidence, which a meaning match often lacks. When the drive's own list was
  ranked by hybrid search, about a third of the places (2 of 5) go to its best matches, after the
  best keyword hit and alternating with the rest, in meaning order
  (`search.blendKeywordResults`).
- **Documents are sources named by vault path** (`books/...`), with one article per page
  (`page/N`, 1-based). ZIM source names never contain `/`. Per-document outcomes (scanned,
  password-protected, unreadable) never abort an index run; only cancellation and database errors
  do. `index.documentKinds` is the one place that maps an extension to its reader.
- **PDFium runs on the host only**, in wazero with no file system mounted. The drive has no PDF
  code and reads documents from `search.db`.
- **A search returns at most three pages of one document** unless it is limited to that document
  (`pagesPerDocument`, `drive/internal/search/engine/keyword.go`).

## The drive and its pages

- **Offline is the point.** Nothing on a built drive may depend on a network, and its pages load
  nothing from outside the computer (the e2e suite fails a test that tries).
- **Servers bind loopback only.** The atlas and the configurator check the exact Host and Origin;
  every change is a same-origin POST. The session key comes from a one-use launch handoff (a
  local file that POSTs a grant) and never appears in a URL or a log.
- **App and document servers are read-only and confined:** GET and HEAD only, a Host of
  `localhost` or `127.0.0.1` with the server's port, no dot segments, files read through
  `os.Root`. The drive's file server never serves `wiki/`, `workspace/` or hidden folders.
- **Maps open in the atlas.** Apply lists the installed map layers in `.svalbard/maps.json`
  (version 1) and writes no viewer page. The atlas serves tile archives directly under `maps/`
  with byte ranges and the three `maplibre-vendor` files by name, all through `os.Root` and its
  usual Host checks. Its content security policy allows `worker-src 'self' blob:` and
  `img-src 'self' data: blob:`, which MapLibre needs and nothing else uses. Basemap cartography
  is code in the atlas page, chosen from the tile schema; recipes style overlays. A runtime that
  finds an atlas page without `maps.js` says to update web-launcher instead of offering Maps.
- **Map collections are the person's GeoJSON** in `workspace/maps/<name>.geojson`, one
  FeatureCollection each, readable and writable by assistants and other tools. The atlas saves one
  only when the save names the version (a hash of the bytes) it started from, checked and written
  under one lock, atomically; a stale save is refused and the edit stays in the page, to reload or
  save as a copy. Other writers are not coordinated. Unknown members and properties are kept; a
  file the atlas cannot parse is listed with its problem and never overwritten. Deleting moves the
  file to `workspace/maps/.deleted/` with a timestamp.
- **Place indexes are SQLite files under `maps/`** listed in `maps.json`'s `places`, each with
  `meta.schema` 1: `places(id, name, names, kind, area, lat, lon, rank, elevation)`, `kinds`,
  `areas` and an FTS5 `places_fts` (unicode61, diacritics folded, prefixes 2–4). `rank` grows
  with the map scale a name belongs on. The runtime opens them read-only, refuses a newer schema,
  and reopens a file whose size or time changed. Every place source (MML names, later OSM
  addresses) writes this schema.
- **Routing graphs are `lib/routegraph` files under `maps/`** listed in `maps.json`'s `routing`
  (format version 1, with a build ID, and heights per junction and shape point when the recipe names a height model). The host's osm-routing family writes them; the drive
  answers `POST /api/maps/route` and `./run route` on the smallest graph covering every point,
  reloads a graph whose file changed, refuses a newer version, and says in a sentence why a
  route cannot be found.
- **An open atlas follows updates.** It lists what `.svalbard/actions.json`,
  `.svalbard/recipes.json` and `manifest.yaml` describe, and rebuilds that list when one of
  their sizes or times changes: it checks when the page polls `/api/registry` (every 10 s
  while the tab is visible, at once when it becomes visible), and the page fetches the
  inventory again when the registry's `inventory` generation moves. A rebuild keeps every
  service key it handed out, so a running service keeps its key. The check is three stats
  and writes nothing.
- **A launch may name a route.** The control socket's `open <route>` takes one lowercase word
  (at most 16 letters); the redeemed page opens at `/#<route>`.
- **One app server, one origin, per app.** `{item_url}` is the item's absolute URL, escaped as a
  query value, and valid only in a launch path's query. `{origin}` is filled by the drive
  (`apps.LaunchURL`, `appAddress` in `frontpage.js`), never by the host.
- **Each page closes its own server.** A same-origin `POST /api/quit` stops the atlas with its
  services, or the configurator; the configurator refuses while work runs unless the page asks
  again with `force`, after saying the work would stop. `svalbard launch` and `./run launch`
  start no menu bar icon; only the drive's click wrappers (Svalbard.app, the Linux wrapper) do.
- **Launchers are found by their socket, never by PID or port.** One instance per vault directory
  (device and inode) for the atlas, one per user for the configurator, each with its lock, socket
  and log in a private directory under `/tmp` (`SVALBARD_LAUNCH_DIR` moves it).
- **The atlas runs from a copy on this computer.** `./run launch` copies `svalbard-drive` into
  the instance's `<key>.run/` beside its socket and starts the server from there: macOS revokes a
  running program's own file when its volume is unmounted, and the process then spins without
  answering. The server closes when its vault directory is unmounted or replaced (checked every
  5 s, forced out after 15 s) and removes the copy before it releases the lock. A launch that
  finds a server holding the lock but not answering says how to quit it.
- **The drive's own programs come first** in every shell it opens (`./activate`, the sb shell, the
  embedded shell), and that environment is applied after the user's startup files.

## Offline PlatformIO

- **Ready generations are immutable** and keyed by vault path and archive content; a moved vault
  prepares a new one. Cancellation removes the incomplete generation and leaves no process.
- **The cache path is canonical.** espressif32 7.1.3 breaks on a symlinked cache or one under
  macOS `/tmp`, so the runtime resolves the cache root and refuses `/tmp`.
- **Claims about uploading and monitoring depend on hardware;** state them only when tested on a
  board.
