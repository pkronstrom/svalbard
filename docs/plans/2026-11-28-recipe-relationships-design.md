# Recipe relationships: engines, tools, toolchains and companions

## Intent

Some resources arrive as a pair or a stack: something to read and something to use. FreeSewing is the first new case. Its documentation can become a crawled ZIM and its pattern editor an HTML app. Others already exist without being named: every ZIM needs Kiwix, every PMTiles map needs the map stack, the ESP32 toolchain is fifteen recipes that work as one shell, and sqliteviz can open any SQLite dataset.

The owner wants these combinations handled in one general way. The priority order is set:

1. Clean, separate, recipe-based dependency management.
2. A stick layout and apps that stay simple.
3. A web page, terminal menu, host CLI and setup wizard that all show the same relationships.

Each recipe stays a separate unit that installs into the folders that already exist. A relationship is a statement in a recipe. Every surface reads the relationships and none of them invents its own.

## Goals

- A small, fixed set of relationship kinds that covers the four patterns found in the catalog (below). Each kind has one meaning for selection, removal and display.
- The side of the relationship with fewer recipes declares it, so content recipes don't repeat what a type already implies.
- `recipes/dep-defaults.yaml` is replaced by the new vocabulary, with no change to what any preset installs.
- The stick receives the resolved relationships for realized recipes in one place. The drive menu and web page read them without catalog logic.
- FreeSewing ships as two recipes linked by the new vocabulary: a crawled docs ZIM and an editor app.

## Non-goals

- A combined "bundle" or "kit" recipe type, or any new top-level folder on the stick.
- Changing the saved-selection contract from the [preset checkpoint](2026-10-05-preset-customization-checkpoint.md). `desired.items` stays authoritative.
- Reworking the skills `requires:` check. It answers a different question ("is it realized on this stick?"); see the open questions.
- Version constraints between recipes. A relationship names a recipe or a type, never a version.
- Moving items between web sections because of a relationship.
- Folding `draft_for` into the new vocabulary. A drafter only works with the exact models it was trained against, so it's a model-pairing rule with its own checks, not a general relationship.

## Anti-goals

These would count as failure even if everything technically works:

- A relationship that installs something the user didn't pick, other than `deps` and default engines.
- Removing one half of a pair breaks the other half.
- A data recipe that must be edited to make a new tool open it.
- The web page or the drive menu re-deriving relationships from recipe YAML or file names, because they would then drift from the host's resolution.

## Patterns found in the catalog

| Pattern | Examples on main | How it's expressed today |
|---|---|---|
| A. Content and the engine that serves it | zim → kiwix-serve; pmtiles → go-pmtiles, maplibre-vendor, dufs; gguf → llama-server; python-package → svalbard-python; python-venv → uv | `recipes/dep-defaults.yaml`, by type |
| B. Many parts, one capability | platformio-espressif32 → 14 toolchain recipes; open-webui → svalbard-python, llama-server; skills-core → py-docs, js-core | `deps:` |
| C. One tool, any data of a kind | maplibre-vendor shows every PMTiles layer (`viewer:` names and styles each layer); sqliteviz opens SQLite data; the offline-map skill draws GeoPackages | sqlite → sqliteviz is hard-coded in the menu generator (`host-cli/internal/toolkit/toolkit.go` `typeDefaults["sqlite"]`, plus a special case that hides the entry without sqliteviz). The others are implicit |
| D. A companion pair | FreeSewing docs and editor; KiCad docs and a future KiCad app; JSCAD and CAD docs | Not expressible |

One more recipe-to-recipe relationship exists: `draft_for` on speculative-decoding drafters (qwen-27b-mtp, inkling-2-mini-dspark), with its own validation in `host-cli/internal/catalog/drafters.go`. It stays separate (see Non-goals).

## Current seams (main at a275580)

- `catalog.depsForItem` (`host-cli/internal/catalog/deps.go`) returns an item's explicit `deps` when it has any, and the type defaults otherwise.
  - Explicit deps therefore replace the type default, and `dep-defaults.yaml` documents `deps: []` as a way to opt out.
  - No recipe uses the opt-out.
  - Every recipe with explicit deps repeats its type default in its own list: makeityourself (zim) lists kiwix-serve; inkling-2-mini, minicpm5-2b and the mmproj and mtp models list llama-server; the python-package recipes list svalbard-python.
  - The other gguf models rely on the type default.
  - The gguf-embed models have no deps and pull in nothing.
- `ResolveDepsChecked` computes the automatic set. Callers:
  - `svalbard add` (`host-cli/internal/cli/root.go`) appends the automatic deps to `desired.items`, so once saved they look like explicit picks;
  - `svalbard init` does the same;
  - `svalbard remove` only warns through `StillRequired`;
  - the wizard (`host-tui/internal/wizard/packpicker.go recalcDeps`) and the browse view keep explicit and automatic picks apart while editing.
- `toolkit.Generate` writes `.svalbard/actions.json` (menu groups and actions) and `.svalbard/recipes.json`.
  - `recipes.json` holds one `recipeMetadata` per realized recipe (id, type, description, tags, viewer).
  - Two readers use it: the drive MCP server (`drive-runtime/internal/mcp/metadata.go`), and, on `web-launcher`, the web page's Datasets group (`drive-runtime/internal/frontpage/dataset.go`).
- `desired.items` doesn't record why an item is there. `add` saves automatic deps unmarked (`host-cli/internal/cli/root.go`), so the manifest can't tell a default engine from an explicit pick.
- The web launcher (branch `web-launcher`, not yet on main) assigns items to sections by action kind in `host-cli/internal/weblauncher/ui/frontpage.js`:
  - Reading room: Archives, Documents
  - Atlas: Maps
  - Instruments: Apps, Saved apps
  - Intelligence: Local AI, Skills
  - Libraries: Libraries, Datasets
  - Tools
  - Settings

  The owner's design brief asks for "a shared shell and viewer registry keyed by resource type". The implementation checkpoints ask the inspector to show dependencies, and a service stop to warn "if other views depend on it".
- The skills `requires:` check (`toolkit.RequirementsMet`) accepts a recipe id or `type:X` and is evaluated against realized entries.

## Approaches considered

1. **Named fields per relationship kind** (chosen). `deps`, `serves`, `opens` and `companions`, each with fixed semantics. (The conversation sketched `serves` with a `default: true` flag. The builder check showed that one flag can't make llama-server the engine for `gguf` while only optionally handling `gguf-embed`, so engine and tool became two fields.) The YAML reads plainly, each kind validates simply, and different install and display behaviour stays explicit. A future fifth kind needs a schema change.
2. **One generic `relations:` list** (`{kind: companion, to: x}`). New kinds need no schema change, but the per-kind differences in direction, symmetry and install behaviour hide behind a string. Recipes get harder to read and mistakes pass validation.
3. **Pairings in packs.** No recipe changes, but "Kiwix serves every ZIM" cannot be said in a pack, and the pairing disappears as soon as items are picked one by one. Packs stay the curation tool, not the relationship model.

The owner chose approach 1.

## Design

### Vocabulary

| Field | Written on | Target | Installs automatically | Removal | Display |
|---|---|---|---|---|---|
| `deps: [id]` (existing) | the recipe that needs the parts | recipe ids | Yes | `remove` warns while a selected recipe still needs it (unchanged) | Parts hidden; the capability shows once. The inspector lists them as "Needs" |
| `serves: [type]` | the engine | recipe types | Yes, whenever any selected recipe has a served type | as `deps` | Engine hidden from sections. Content gets "Serve & open"; the engine's service record lists what it serves |
| `opens: [type]`, each entry with an optional `launch` template | the tool | recipe types | No, suggested | never blocks | "Open with…" on matching data opens that item in the tool; the tool's page lists the realized data it can open |
| `companions: [id]` | either recipe; the link counts both ways | recipe ids | Pre-ticked in the setup wizard, which the user can untick; only suggested in the CLI | never blocks | "Goes with" on both items, naming the partner's section |

Rules:

- **One engine per type.** `make verify` fails when two built-in recipes list the same type under `serves`. A recipe may list a type under `serves` and other types under `opens` (llama-server: `serves: [gguf]`, `opens: [gguf-mmproj, gguf-mtp]` if that proves useful).
- **`deps` and the engine are combined, not overridden.** An item's automatic set is the closure of its explicit `deps` plus the engine for its type. This removes the override quirk in `depsForItem` and the `deps: []` opt-out. No recipe uses the opt-out. Personal recipes are PDF collections, and no engine serves `pdf`. Every current recipe with explicit deps already lists its type's engine, so the resolved sets don't change.
- **Each kind has one target kind.** `serves` and `opens` take types; `companions` takes ids. A tool that belongs to one specific recipe uses `companions`.
- **Personal recipes may declare `companions` only.** A personal recipe with `serves` or `opens` is skipped with a reason, as other invalid personal recipes are. A `companions` id the catalog doesn't know is a verify error for built-in recipes and a skip warning for personal ones.
- **"Open with…" opens the item.** An `opens` entry is either a bare type or `{type, launch}`. `launch` is the path and query the tool is opened at, with `{item_url}` replaced by the item's URL. Example: `opens: [{type: sqlite, launch: "<sqliteviz's load-from-URL route>?…={item_url}"}]`; the exact route has to be checked against the pinned sqliteviz. Without `launch`, "Open with…" starts the tool on its own page and says which file to load. The item must be readable from the tool's origin: the drive serves the item read-only next to the app, without weakening the web page's isolation of apps on a separate origin. The menu and the web page build the URL from `recipes.json`, never from file names.
- **Companions are pre-ticked in the wizard.** Picking one half of a pair ticks the other as a suggestion the user can untick. Once saved it's an ordinary pick. The CLI never adds companions on its own; `add` prints them.
- **Other suggestions are never saved.** Accepting a suggestion is an ordinary explicit pick. Labels such as "engine for ZIM" describe a recipe's role, worked out from the relationships. They don't claim how it was picked, because `desired.items` doesn't record that.

### Migration

| Type | Engine after the change | Notes |
|---|---|---|
| zim | `kiwix-serve`: `serves: [zim]` | |
| pmtiles | `maplibre-vendor`: `serves: [pmtiles]`, `deps: [go-pmtiles, dufs]` | The three-recipe stack becomes one engine with its own parts |
| gguf | `llama-server`: `serves: [gguf]` | gguf-embed stays engine-less, as today |
| python-package | `svalbard-python`: `serves: [python-package]` | |
| python-venv | `uv`: `serves: [python-venv]` | `svalbard-python` is itself python-venv, so it keeps pulling in `uv` |
| sqlite | `sqliteviz`: `opens: [sqlite]` | Replaces the hard-coded `typeDefaults["sqlite"]` entry and its "hide without sqliteviz" special case in `toolkit.go` |

The equivalence test resolves every built-in preset and pack with the old and the new model and requires identical automatic sets. `dep-defaults.yaml`, `LoadDepDefaultsAuto` and the `DepDefaults` parameter are then removed, and the catalog derives engines from the recipes.

### On the stick

Apply resolves relationships once on the host and writes the result in two places from that one resolution:

1. **`recipes.json` gains a `relations` object** per realized recipe. It's filtered to realized recipes and has both directions filled in, so readers do no catalog work. The field is additive: the MCP server and the web page's Datasets group keep reading the fields they read today.

   ```json
   "freesewing-docs": {
     "id": "freesewing-docs", "type": "zim", "...": "...",
     "relations": {"needs": [], "served_by": ["kiwix-serve"], "opened_by": [], "companions": ["freesewing-editor"]}
   },
   "freesewing-editor": {
     "id": "freesewing-editor", "type": "app",
     "relations": {"needs": [], "serves": [], "opens": [], "companions": ["freesewing-docs"]}
   }
   ```

   | Field | Meaning |
   |---|---|
   | `needs` | explicit `deps` |
   | `serves`, `opens` | the types this recipe serves or opens; `opens` entries keep their `launch` template |
   | `served_by` | the realized engine for this recipe's type |
   | `opened_by` | realized tools that open this recipe's type |
   | `companions` | realized partners, symmetric |

   A relation to something not realized is left out.

2. **`actions.json` menu entries are generated from the same resolution.** The sqlite special case goes away. A data item gets its "Open with…" entries from `opened_by`, and a companion gets an entry under its partner. The drive menu then has one source, as the web page does.

The design adds no new file and no new folder.

### Surfaces

| Kind | Setup wizard and browse (host TUI) | Host CLI | Drive terminal menu | Web page |
|---|---|---|---|---|
| `deps` | Ticked, locked, "needed by X" (as today) | `add` pulls in; `remove` warns (as today) | Hidden | Inspector "Needs" |
| `serves` | Ticked automatically, "engine for ZIM" | `plan` labels it "engine for zim" | Hidden; content opens through it | Hidden from sections. Service record lists served items; stopping it warns with that list |
| `opens` | When matching data is picked: "Can be opened with sqliteviz [ ]" | `add` prints `Also opens this: sqliteviz (svalbard add sqliteviz)` | "Open with…" under the data item opens it in the tool | "Open with…" on the data item opens it in the tool, in the main panel; the tool's page lists openable data |
| `companions` | "Goes with: FreeSewing docs [x]", pre-ticked when either is picked | `add` prints `Goes with: freesewing-docs`; `catalog <id>` lists relations | Entry for the partner under each item | "Goes with" on both, naming the partner's section |

Sections stay assigned by each item's own type. A companion never moves an item: the FreeSewing docs stay in Reading room and the editor in Instruments, each linking to the other. The brief's "viewer registry keyed by resource type" is the web launcher's built-in viewers (ZIM frame, PDF, EPUB, dataset) plus every realized tool's `opens` list.

### First consumers

- **freesewing-docs:** `type: zim`, `strategy: build`, with a pinned-digest zimit build step limited to `/docs` and `/designs` on freesewing.eu (MIT). It inherits Kiwix through `serves` and declares `companions: [freesewing-editor]`.
- **freesewing-editor:** `type: app`. Its build step bundles `@freesewing/react` and the designs from a pinned lockfile into `apps/freesewing-editor/`, with the backend switched off. Measurements are typed by hand. A throwaway bundling test comes first and decides whether this is M or L. The relationship work doesn't wait for it: the companion path is proven with test fixtures and the docs recipe, and the editor joins when it builds.
- **sqliteviz:** `opens: [sqlite]` (the migration above).
- **Map stack:** `maplibre-vendor` as above. The per-layer `viewer:` block stays as it is; it describes how a layer looks in the engine.
- **kicad-docs:** no relation until a KiCad app recipe exists.

### Verification through user paths

- **Unchanged installs.** Every built-in preset resolves to the same automatic set before and after the migration (equivalence test). A fresh `default-32` vault still gets kiwix-serve, and a map vault still gets the map stack.
- **Unchanged menus.** A vault with fimea and sqliteviz shows the same menu entry it shows today. A vault with fimea and no sqliteviz shows none.
- **Companion suggested, not installed.** `svalbard add freesewing-docs` installs the docs and Kiwix only, and prints the editor as a suggestion. Adding the editor writes both `companions` entries into `recipes.json`. The web page shows "Goes with" on both, in their own sections.
- **Removal leaves the partner working.** Removing the docs leaves the editor installed and working, and its `companions` list becomes empty after apply.
- **Tool and data in either order.** A vault with `sqliteviz` and one SQLite dataset shows "Open with sqliteviz" on the dataset, in the terminal menu and on the web page, and choosing it opens sqliteviz with that dataset loaded. Adding a second dataset needs no recipe change, and each opens its own file.
- **Companion pre-ticked.** In the setup wizard, ticking the FreeSewing docs ticks the editor. Unticking the editor leaves the docs ticked, and only the docs are saved.
- **Stopping an engine warns.** With two ZIMs open, stopping Kiwix from the web page names both before stopping.
- **Personal recipes.** A personal recipe with `companions` pointing at a built-in recipe shows the link both ways. One pointing at an unknown id, or declaring `serves`, is skipped with a reason.

## Staging

The work is L as a whole: it changes how selections resolve and adds stored data on the stick.

1. **Vocabulary and resolution (M).** New fields, validation in `make verify`, the `dep-defaults.yaml` migration and the equivalence test. No user-visible change.
2. **On-stick relations, CLI and TUI (M).** `recipes.json` relations, `add` and `catalog` output, and wizard and browse suggestions with companions pre-ticked. The FreeSewing docs recipe and the sqliteviz `opens` migration land here.
3. **Drive menu and web page (M, L if serving items to the app origin needs new server routes).** Submenus, inspector rows, "Open with…" with `launch` templates, "Goes with", and the service-stop warning. This waits for the web launcher to reach main. The FreeSewing editor lands here, after its bundling test.

## Left to the builder

- Wording of CLI and wizard suggestion lines, and their position on screen.
- Whether the drive menu's "Open with…" appears as a submenu or inline rows.
- Whether llama-server `opens` the gguf subtypes, once it's clear what that would show.
- How the zimit image digest is pinned and refreshed.

## Calls made without the owner

- Engines and tools are two fields (`serves`, `opens`) instead of `serves` with a `default` flag, so one recipe can be the engine for one type and an optional tool for another.
- `serves` and `opens` target types only, and `companions` targets ids only.
- Explicit `deps` are combined with the type's engine instead of replacing it, which drops the unused `deps: []` opt-out.
- Personal recipes may declare `companions` only.
- Relations live in `recipes.json`. `actions.json` is generated from the same resolution, which retires the hard-coded sqlite → sqliteviz entry.
- `draft_for` and the skills `requires:` check stay as they are.
- The relationship work doesn't wait for the FreeSewing editor's bundling test.

## Decided by the owner

- "Open with…" opens that item in the tool, not just the tool.
- The setup wizard pre-ticks a companion when its partner is picked.

## Open questions for the owner

- Should skills' `requires:` later become `serves`/`deps` statements, so the web page can show "skills that use this"?
