# Recipe relationships, stage 2: relations on the stick, CLI and wizard — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Apply writes resolved relationships into `.svalbard/recipes.json` and builds "Open with" menu entries from them. `svalbard add` and `svalbard catalog` show suggestions. The setup wizard pre-ticks companions and shows relations in its detail pane. FreeSewing's docs ship as a crawled ZIM recipe.

**Architecture:** One pure function, `catalog.ResolveRelations`, turns the recipe map and the realized ids into per-recipe relations. `toolkit.Generate` calls it once, and passes the result to both the `recipes.json` writer and the `actions.json` writer. The CLI and wizard use catalog methods from stage 1 plus `ToolsFor`. Pre-ticking lives in a small helper in the shared `tui` module, so the wizard and browse view behave the same.

**Tech Stack:** Go (host-cli, host-tui, tui modules), Bubble Tea, zimit (Docker) for the crawl recipe.

**Spec:** `docs/plans/2026-11-28-recipe-relationships-design.md` (sections "On the stick", "Surfaces", "First consumers"). Depends on stage 1: `docs/plans/2026-11-28-recipe-relationships-stage1-plan.md`.

## Global Constraints

- `recipes.json` keeps every field it has today. `relations` is additive, because the drive MCP server and the web page's Datasets group read the file.
- Relations list only realized recipes, with both directions filled in. Readers do no catalog work.
- `opens` without `launch` starts the tool on its own page, which is today's behaviour. Opening the item via `launch` is stage 3; stage 2 stores `launch` in `recipes.json`.
- Companions are pre-ticked in the wizard and browse view. Unticking leaves the partner ticked. The CLI never adds a companion by itself; it prints a suggestion.
- No relation installs anything except `deps` and engines (stage 1).
- CLI suggestion lines, exactly:
  - `Also opens this: <tool> (svalbard add <tool>)`
  - `Goes with: <id> (svalbard add <id>)`
- Drive-menu entries for companions, and "Open with" for any type other than sqlite, are stage 3. Stage 2 generalizes only the existing sqlite entry.
- The wizard shows `opens` and `companions` as notes in the detail pane. Only companions are pre-ticked; tools are never ticked automatically.
- Keep Aven refs out of commits. Run `scripts/sync-catalog.sh` after recipe changes.

## Review Focus

1. A vault with a tool and no matching data, for example sqliteviz alone: no empty "Open with" section, and the tool's `relations.opens` still lists its types.
2. A data recipe whose only tool was removed: the next apply drops the menu entry and empties `opened_by`. No stale entry stays in `actions.json`.
3. Toggling a whole pack in the wizard that contains one half of a pair must pre-tick the other half. A pack whose items are each other's companions must not toggle-loop.
4. A user who unticks a pre-ticked companion and then re-ticks its partner must not have the companion forced back on.
5. Apply on a vault whose `recipes.json` was written by an older version, without `relations`: the file is rewritten whole, and readers that ignore `relations` keep working.

---

### Task 1: Resolve relations for realized recipes

**Files:**
- Modify: `host-cli/internal/catalog/relations.go`
- Modify: `host-cli/internal/catalog/relations_test.go`

**Interfaces:**
- Consumes: `Item.Serves`, `Item.Opens`, `Item.Companions`, `OpenSpec` (stage 1).
- Produces:

```go
type Relations struct {
	Needs      []string   `json:"needs"`
	Serves     []string   `json:"serves"`
	Opens      []OpenSpec `json:"opens"`
	ServedBy   []string   `json:"served_by"`
	OpenedBy   []string   `json:"opened_by"`
	Companions []string   `json:"companions"`
}
func ResolveRelations(recipes map[string]Item, realized []string) map[string]Relations
func (c *Catalog) ToolsFor(typ string) []string // sorted ids whose Opens includes typ
```

  `OpenSpec` gets JSON tags `type` and `launch,omitempty`. Every slice is non-nil (`[]` in JSON), and every list is sorted. `ResolveRelations` derives engines from `recipes` itself, so it needs no `*Catalog`.

- [ ] **Step 1: Write the failing tests**

```go
func TestResolveRelationsFillsBothDirections(t *testing.T)
// recipes: kiwix(serves zim), docs(zim, companions [editor]), editor(app), sqliteviz(app, opens [sqlite]), fimea(sqlite)
// realized all → docs: ServedBy [kiwix], Companions [editor]; editor: Companions [docs];
// fimea: OpenedBy [sqliteviz]; sqliteviz: Opens [{sqlite ""}]
func TestResolveRelationsDropsUnrealizedTargets(t *testing.T) // realized without editor → docs.Companions == []
func TestResolveRelationsToolWithoutDataKeepsOpens(t *testing.T) // only sqliteviz → Opens [{sqlite}], no panic, no fimea key
func TestToolsForSortsAndMatchesType(t *testing.T)
```

- [ ] **Step 2: Run to verify they fail:** `cd host-cli && go test ./internal/catalog/ -run 'ResolveRelations|ToolsFor' -v` → FAIL.

- [ ] **Step 3: Implement `ResolveRelations` and `ToolsFor`.**

- [ ] **Step 4: Run to verify they pass:** same command → PASS.

- [ ] **Step 5: Commit:** `git commit -m "feat(catalog): resolve relations between realized recipes"`

### Task 2: Write relations to the stick; generate "Open with" entries from them

**Files:**
- Modify: `host-cli/internal/toolkit/recipes_metadata.go` (`recipeMetadata`, `writeRecipesMetadata`)
- Modify: `host-cli/internal/toolkit/toolkit.go` (`Generate` ~line 170; `typeDefaults["sqlite"]` line ~271; `writeActionsConfig` line ~381 and the sqliteviz special case ~426)
- Modify: `recipes/tools/sqliteviz.yaml`: `opens: [sqlite]`
- Test: `host-cli/internal/toolkit/menu_documents_test.go` (existing sqliteviz cases ~line 212), new cases in `host-cli/internal/toolkit/recipes_metadata_test.go`

**Interfaces:**
- Consumes: `catalog.ResolveRelations` (Task 1).
- Produces:
  - `recipeMetadata.Relations catalog.Relations \`json:"relations"\``.
  - `writeRecipesMetadata(root string, entries []manifest.RealizedEntry, recipes map[string]catalog.Item, relations map[string]catalog.Relations) error`.
  - `writeActionsConfig(root, entries, presetName, menus, recipes, relations map[string]catalog.Relations) error`.
  - `typeDefault.OpenWithTool bool`. When it's set, the entry's args are `{"app": relations[e.ID].OpenedBy[0]}`, and the entry is skipped when `OpenedBy` is empty. `sqlite` sets it and loses its hard-coded `ArgsFunc`.

- [ ] **Step 1: Write the failing tests**

```go
func TestRecipesMetadataIncludesRelations(t *testing.T)
// entries docs(zim), kiwix-serve(binary); recipes with serves/companions → JSON docs.relations.served_by == ["kiwix-serve"]; existing fields unchanged
func TestRecipesMetadataRelationsAreEmptyListsNotNull(t *testing.T) // JSON contains "companions": [] not null
func TestSqliteOpensWithItsTool(t *testing.T)       // fimea + sqliteviz(opens sqlite) → fimea row action apps, args app=sqliteviz (same as today)
func TestSqliteWithoutToolHasNoEntry(t *testing.T)  // fimea alone → no fimea row (same as today)
```

Keep the existing sqliteviz tests in `menu_documents_test.go` passing unchanged, apart from the recipe fixture gaining `opens: [sqlite]`.

- [ ] **Step 2: Run to verify they fail:** `cd host-cli && go test ./internal/toolkit/ -run 'RecipesMetadata|Sqlite|sqliteviz' -v` → FAIL.

- [ ] **Step 3: Implement.** In `Generate`, compute `relations := catalog.ResolveRelations(recipes, realizedIDs)` once and pass it to both writers. Delete the `e.Type == "sqlite" && !installed["sqliteviz"]` special case. Add `opens: [sqlite]` to `recipes/tools/sqliteviz.yaml` and run `scripts/sync-catalog.sh`.

- [ ] **Step 4: Run the toolkit and catalog packages:** `cd host-cli && go test ./internal/toolkit/ ./internal/catalog/` → PASS (stage 1's golden test included).

- [ ] **Step 5: Check the user path on a scratch vault:**
  - Add `fimea` and apply: no sqlite menu row.
  - Add `sqliteviz` and apply: the row appears, and `jq '.fimea.relations.opened_by' <vault>/.svalbard/recipes.json` prints `["sqliteviz"]`.
  - Remove `sqliteviz` and apply: the row is gone and `opened_by` is `[]` (Review Focus 2).

- [ ] **Step 6: Commit:** `git commit -m "feat(toolkit): write recipe relations to the stick and open data through its tool"`

### Task 3: CLI suggestions and relation lines

**Files:**
- Create: `host-cli/internal/commands/suggest.go`, `host-cli/internal/commands/suggest_test.go`
- Modify: `host-cli/internal/cli/root.go` (`add` RunE after the "Added N item(s)" output, ~line 110; `newCatalogCommand` ~line 580; the `plan` output rows `  + <id>  <size>`)

**Interfaces:**
- Consumes: `cat.ToolsFor`, `cat.Companions`, `cat.EngineFor`, `RecipeByID`.
- Produces:

```go
type Suggestion struct{ Kind, ID, For string } // Kind: "opens" | "companion"
func Suggestions(cat *catalog.Catalog, desired, added []string) []Suggestion
func RelationLines(cat *catalog.Catalog, id string) []string
func EngineLabel(cat *catalog.Catalog, id string, desired []string) string // "engine for zim, pmtiles" or ""
```

  `EngineLabel` names the types the recipe serves that some other desired recipe has. It describes the recipe's role, not how it was picked.

  - `Suggestions` lists tools that open an added item's type and companions of added items, excluding ids already in `desired`. It's sorted by Kind then ID and de-duplicated.
  - `RelationLines` returns lines in this order, each omitted when empty:
    - `Needs: a, b`
    - `Engine: kiwix-serve`
    - `Serves: zim`
    - `Opens: sqlite`
    - `Opened with: sqliteviz`
    - `Goes with: freesewing-editor`

- [ ] **Step 1: Write the failing tests**

```go
func TestSuggestionsListToolsAndCompanionsNotYetSelected(t *testing.T)
// added [fimea, docs], desired [fimea, docs] → [{opens sqliteviz fimea} {companion editor docs}]
func TestSuggestionsSkipAlreadySelected(t *testing.T) // desired includes sqliteviz → no opens suggestion
func TestRelationLinesOrderAndOmission(t *testing.T)
func TestEngineLabelOnlyForServedTypesPresent(t *testing.T) // kiwix serves zim; desired has a zim → "engine for zim"; no zim → ""
```

- [ ] **Step 2: Run to verify they fail:** `cd host-cli && go test ./internal/commands/ -run 'Suggestions|RelationLines' -v` → FAIL.

- [ ] **Step 3: Implement.** In `add`, print one line per suggestion to stdout after the existing output: `Also opens this: <ID> (svalbard add <ID>)` for "opens" and `Goes with: <ID> (svalbard add <ID>)` for "companion". In `catalog`, when the arguments are exactly one word that is a recipe id, print `RelationLines` under the table, indented two spaces. In `plan`, append `  (engine for zim)` to a row when `EngineLabel` is non-empty.

- [ ] **Step 4: Run:** `cd host-cli && go test ./internal/commands/ ./internal/cli/` → PASS.

- [ ] **Step 5: Commit:** `git commit -m "feat(cli): suggest tools and companions on add; show relations in catalog"`

### Task 4: Wizard and browse view pre-tick companions and show relations

**Files:**
- Create: `tui/companions.go`, `tui/companions_test.go`
- Modify: `tui/treepicker.go` (`PackSource` gains `Notes []string`; `RenderDetail` renders each note muted under the description, after line ~683)
- Modify: `host-tui/internal/wizard/types.go` (`WizardConfig.Companions func(id string) []string`)
- Modify: `host-tui/internal/wizard/packpicker.go` (on `tui.UpdateToggled`, before `recalcDeps`)
- Modify: `host-tui/internal/browse/model.go` (same behaviour; its config gains `Companions`)
- Modify: `host-cli/internal/cli/root.go` (pack sources ~lines 883 and 910 get `Notes: commands.RelationLines(cat, id)`; wizard and browse configs get `Companions: cat.Companions`)

**Interfaces:**
- Consumes: `cat.Companions`, `commands.RelationLines` (Task 3).
- Produces:

```go
// CompanionTicks returns the ids to tick in addition to after: companions of
// ids newly selected (in after, not in before) that are neither selected nor declined.
func CompanionTicks(before, after map[string]bool, companions func(string) []string, declined map[string]bool) []string
```

  The models keep `declined map[string]bool` and `pretickedBy map[string]bool`. Unticking an id that is in `pretickedBy` adds it to `declined` (Review Focus 4). Pre-ticked ids enter the user selection through `TreePicker.ReplaceUserSelection`, so once saved they are ordinary explicit picks.

- [ ] **Step 1: Write the failing tests**

```go
func TestCompanionTicksAddsPartnerOfNewlySelected(t *testing.T) // before {}, after {docs}, companions docs→[editor] → [editor]
func TestCompanionTicksSkipsDeclinedAndSelected(t *testing.T)
func TestCompanionTicksNoLoopForMutualPairs(t *testing.T)     // after {a}, a→[b], b→[a] → [b] only
// packpicker_test.go:
func TestPackPickerPreticksCompanion(t *testing.T)             // toggle docs → user selection has docs, editor
func TestPackPickerUntickedCompanionStaysOff(t *testing.T)     // tick docs, untick editor, untick+retick docs → editor off
func TestPackPickerPackToggleTicksCompanions(t *testing.T)     // toggling a pack holding docs ticks editor (Review Focus 3)
func TestRenderDetailShowsNotes(t *testing.T)                  // tui: PackSource.Notes rendered under description
```

- [ ] **Step 2: Run to verify they fail:** `cd tui && go test ./... -run 'CompanionTicks|RenderDetailShowsNotes' && cd ../host-tui && go test ./internal/wizard/ ./internal/browse/ -run Companion` → FAIL.

- [ ] **Step 3: Implement** the helper, notes rendering, model changes and root.go wiring.

- [ ] **Step 4: Run:** `make verify` → PASS.

- [ ] **Step 5: Check by hand.** Run the wizard against a scratch vault (`svalbard init <scratch> ` interactive, or `svalbard` dashboard → customize). Tick `stackexchange-crafts`: its detail pane shows its notes. Tick a recipe pair from a test personal recipe with `companions` (Task 5 has none yet): the partner pre-ticks. Untick the partner and continue: only the first is saved in `manifest.yaml`.

- [ ] **Step 6: Commit:** `git commit -m "feat(tui): pre-tick companions and show recipe relations in the picker"`

### Task 5: FreeSewing docs as a crawled ZIM

**Files:**
- Create: `recipes/content/freesewing-docs.yaml`
- Modify: `presets/packs/homesteading.yaml` (under `# ── Sewing & crafts ──`)

**Interfaces:**
- Consumes: the zimit pipeline step shape from `host-cli/internal/commands/zim.go` `zimRecipe` (`exec: zimit`, `docker_image`, `args`, `verify`).
- Produces: recipe `freesewing-docs`, `type: zim`, `strategy: build`. No `companions` yet: the editor recipe arrives in stage 3 and declares `companions: [freesewing-docs]`, which links both ways.

- [ ] **Step 1: Pin the zimit image.** Run `docker pull ghcr.io/openzim/zimit:latest` and `docker inspect --format '{{index .RepoDigests 0}}' ghcr.io/openzim/zimit:latest`, and use the digest form in `docker_image`. Read `docker run --rm ghcr.io/openzim/zimit@<digest> zimit --help` to confirm the scope flag for crawling only below each seed (expected `--scopeType prefix`).

- [ ] **Step 2: Write the recipe.**
  - `display_group: practical`, `tags: [textiles, fabrication]`, `depth: comprehensive`.
  - Description: "FreeSewing documentation — sewing techniques, measurements and instructions for every FreeSewing design (crawled from freesewing.eu)".
  - `license: {id: MIT, attribution: Joost De Cock and FreeSewing contributors, url: https://codeberg.org/freesewing/freesewing}`.
  - `build.family: zimit`, `source_url: https://freesewing.eu/docs/`.
  - Steps: zimit with seeds `https://freesewing.eu/docs/,https://freesewing.eu/designs/`, the prefix scope flag, `--name freesewing-docs`, `--zim-file freesewing-docs.zim`, `--output {vault}/zim`, `--waitUntil domcontentloaded`; then `verify: {output}`, `min_size: 1000000`.
  - Set `size_gb` after Step 3 from the measured file.

- [ ] **Step 3: Build it into a scratch vault** with `svalbard add freesewing-docs` and `svalbard apply`. Record the size and crawl time. Check:
  - the ZIM opens in kiwix-serve through the drive menu;
  - search (`./run search seam allowance` or the MCP search tool) returns FreeSewing pages;
  - no `/showcase` or `/blog` pages are in the archive.

  Set `size_gb`, add the recipe to the homesteading pack, and run `scripts/sync-catalog.sh`.

- [ ] **Step 4: Run:** `make verify` → PASS.

- [ ] **Step 5: Commit:** `git commit -m "feat(catalog): add FreeSewing docs as a crawled ZIM"`
