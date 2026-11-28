# Recipe relationships, stage 1: vocabulary and resolution — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Recipes can declare `serves`, `opens` and `companions`; the catalog resolves automatic selections from `deps` plus each type's engine; `recipes/dep-defaults.yaml` is gone, with every preset installing exactly what it installs today.

**Architecture:** New fields on `catalog.Item`, validated in `LoadFromFS` the way `draft_for` is. The catalog keeps an engine index (type → recipe id) built from `serves`. `ResolveDepsChecked` loses its `DepDefaults` parameter and uses the index. A golden file of every built-in preset's and pack's automatic set, generated from the old code before the switch, proves the migration changed nothing.

**Tech Stack:** Go (host-cli, host-tui modules), gopkg.in/yaml.v3.

**Spec:** `docs/plans/2026-11-28-recipe-relationships-design.md`

## Global Constraints

- `serves` and `opens` take recipe types; `companions` takes recipe ids.
- One engine per type: two built-in recipes listing the same type under `serves` is a load error.
- An item's automatic set is the closure of its explicit `deps` plus the engine for its type. Explicit `deps` no longer replace the engine; the `deps: []` opt-out is removed.
- Personal recipes may declare `companions` only; `serves` or `opens` on a personal recipe is a skip reason.
- Migration (exact):
  - `kiwix-serve`: `serves: [zim]`
  - `maplibre-vendor`: `serves: [pmtiles]`, `deps: [go-pmtiles, dufs]`
  - `llama-server`: `serves: [gguf]`
  - `svalbard-python`: `serves: [python-package]`
  - `uv`: `serves: [python-venv]`
- No user-visible change in this stage: same automatic sets, same CLI output, same menus.
- Keep Aven refs out of commits and committed docs. Run `scripts/sync-catalog.sh` after every recipe change; `make verify` checks it.

## Review Focus

1. A recipe that is itself an engine for its own type (`svalbard-python` is python-venv and serves python-package; a hypothetical engine of a type it serves) must not list itself as its own dependency, or loop.
2. An `opens` entry written as a mapping with no `type` should fail at load with the recipe id in the message, not parse as an empty type.
3. A personal recipe whose `companions` names an id that only exists as another personal recipe must load (personal recipes load after built-ins; validation must see both).
4. Presets that remove an engine with `-kiwix-serve` while keeping ZIMs: the golden test fixes whatever today's behaviour is, and the new resolver must match it.
5. Missing-recipe reporting from `ResolveDepsChecked` (an engine id that doesn't exist, from a broken catalog) must still list the missing id rather than drop it silently.

---

### Task 1: Relationship fields, parsing and validation

**Files:**
- Create: `host-cli/internal/catalog/relations.go`
- Create: `host-cli/internal/catalog/relations_test.go`
- Modify: `host-cli/internal/catalog/catalog.go` (`Item` struct near `Deps`/`DraftFor`, lines 72–75; `Catalog` struct; `LoadFromFS` after `validateDraftTargets`)
- Modify: `host-cli/internal/catalog/userrecipes.go` (`prepareUserRecipe`, and the companions check in `loadRecipeDir` after all user dirs load)

**Interfaces:**
- Produces:
  - `type OpenSpec struct { Type string \`yaml:"type"\`; Launch string \`yaml:"launch,omitempty"\` }` with `UnmarshalYAML(*yaml.Node) error` accepting a scalar (`sqlite`) or a mapping.
  - `Item.Serves []string \`yaml:"serves,omitempty"\``, `Item.Opens []OpenSpec \`yaml:"opens,omitempty"\``, `Item.Companions []string \`yaml:"companions,omitempty"\``.
  - `func (c *Catalog) EngineFor(typ string) (string, bool)`, backed by `Catalog.engines map[string]string`, filled in `LoadFromFS`.
  - `func (c *Catalog) Companions(id string) []string` — sorted union of the recipe's declared companions and every recipe that declares it; only ids the catalog has.
  - `func (c *Catalog) validateRelations() error`.

- [ ] **Step 1: Write the failing tests** in `relations_test.go`, using an `fstest.MapFS` helper like `drafterCatalog`:

```go
func TestItemParsesRelationFields(t *testing.T) // serves: [zim]; opens: [sqlite, {type: gpkg, launch: "view.html?f={item_url}"}]; companions: [b]
// want Serves=[zim], Opens=[{sqlite ""} {gpkg "view.html?f={item_url}"}], Companions=[b]
func TestOpensMappingWithoutTypeFails(t *testing.T)   // opens: [{launch: x}] → error contains recipe id and "opens"
func TestLoadRejectsTwoEnginesForOneType(t *testing.T) // a.serves=[zim], b.serves=[zim] → error names zim, a and b
func TestLoadRejectsUnknownCompanion(t *testing.T)     // companions: [nope] → error contains "nope"
func TestEngineForAndCompanionsAreSymmetric(t *testing.T)
// kiwix: serves [zim]; docs: companions [editor]; editor: no field
// EngineFor("zim") == ("kiwix", true); EngineFor("pdf") ok == false
// Companions("docs") == [editor]; Companions("editor") == [docs]
func TestUserRecipeWithServesIsSkipped(t *testing.T)   // personal recipe with serves → SkippedRecipe reason contains "serves"
func TestUserRecipeCompanionToUnknownIsSkipped(t *testing.T)
func TestUserRecipeCompanionToBuiltinLoads(t *testing.T) // personal companions: [docs] → Companions("docs") includes the personal id
```

- [ ] **Step 2: Run them to verify they fail**

Run: `cd host-cli && go test ./internal/catalog/ -run 'Relation|Engine|Companion|Opens|TwoEngines|UserRecipeWithServes|UserRecipeCompanion' -v`
Expected: FAIL (undefined fields and functions).

- [ ] **Step 3: Implement** the fields, `OpenSpec.UnmarshalYAML`, `validateRelations` (called in `LoadFromFS` right after `validateDraftTargets`; it builds `c.engines`), `EngineFor`, `Companions`. In `prepareUserRecipe`, return `"a user recipe may declare companions, not serves or opens"` when either is set. Check personal `companions` ids after every user dir has loaded, so a companion that names another personal recipe resolves (Review Focus 3); unknown ids skip the recipe with a reason naming the id.

- [ ] **Step 4: Run the tests to verify they pass**, then the whole package: `cd host-cli && go test ./internal/catalog/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add host-cli/internal/catalog/relations.go host-cli/internal/catalog/relations_test.go host-cli/internal/catalog/catalog.go host-cli/internal/catalog/userrecipes.go
git commit -m "feat(catalog): recipes can declare serves, opens and companions"
```

### Task 2: Golden automatic sets from today's resolver

**Files:**
- Create: `host-cli/internal/catalog/autodeps_golden_test.go`
- Create: `host-cli/internal/catalog/testdata/auto-deps.golden.json`

**Interfaces:**
- Consumes: today's `ResolveDepsChecked(selected, defaults)` and `LoadDepDefaultsAuto()`.
- Produces: `testdata/auto-deps.golden.json`, a JSON object keyed by preset/pack name, each value `{"auto": [sorted ids], "missing": [sorted ids]}`. Task 3 re-reads it.

- [ ] **Step 1: Write the test** `TestAutoDepsMatchGolden`. It loads `NewTestCatalog(t)`; for every name in `PresetNames()` it calls `ResolvePreset(name)`, builds the selected set from the preset's item ids, resolves, and compares with the golden entry. It takes a package-level `var update = flag.Bool("update", false, ...)`; with `-update` it rewrites the file. Selection resolution goes through one helper, `goldenResolve(cat *Catalog, selected map[string]bool) (auto map[string]bool, missing []string)`, so Task 3 changes one line.

- [ ] **Step 2: Generate the golden file from the current code**

Run: `cd host-cli && go test ./internal/catalog/ -run TestAutoDepsMatchGolden -update && go test ./internal/catalog/ -run TestAutoDepsMatchGolden`
Expected: the second run PASSes; the file lists every preset and pack.

- [ ] **Step 3: Sanity-check the golden file by hand**

Run: `jq '."default-32".auto' host-cli/internal/catalog/testdata/auto-deps.golden.json`
Expected: includes `kiwix-serve`; `jq '."fi-maps".auto'` includes `go-pmtiles`, `maplibre-vendor`, `dufs`.

- [ ] **Step 4: Commit**

```bash
git add host-cli/internal/catalog/autodeps_golden_test.go host-cli/internal/catalog/testdata/auto-deps.golden.json
git commit -m "test(catalog): pin every preset's automatic selection before the resolver changes"
```

### Task 3: Resolve from engines; retire dep-defaults.yaml

**Files:**
- Modify: `recipes/tools/kiwix-serve.yaml`, `recipes/tools/maplibre-vendor.yaml`, `llama-server` recipe, `svalbard-python` recipe, `uv` recipe (locate with `grep -rl '^id: <id>$' recipes`): add the fields in Global Constraints.
- Delete: `recipes/dep-defaults.yaml` (and its embedded copy via `scripts/sync-catalog.sh`)
- Modify: `host-cli/internal/catalog/deps.go` (drop `DepDefaults`, `parseDepDefaults`, `LoadDepDefaults`; change `depsForItem`, `ResolveDeps`, `ResolveDepsChecked`)
- Modify: `host-cli/internal/catalog/embed.go` (drop `loadDepDefaultsFromFS`, `LoadDepDefaultsAuto`)
- Modify: `host-cli/internal/catalog/deps_test.go` (replace override/empty-opt-out tests)
- Modify: `host-cli/internal/catalog/autodeps_golden_test.go` (`goldenResolve` calls the new signature)
- Modify callers:
  - `host-cli/internal/commands/add.go` `RequiredDependencies(cat, ids)`
  - `host-cli/internal/commands/remove.go` `StillRequired(cat, remaining, removed)`
  - `host-cli/internal/commands/init.go` `ResolveInitSelection(cat, presetName, add, remove)`
  - `host-cli/internal/cli/root.go` at lines 89, 163, 450, 789–826: drop the `LoadDepDefaultsAuto` calls; the wizard resolver closure becomes `cat.ResolveDepsChecked`
  - their tests

**Interfaces:**
- Consumes: `EngineFor` (Task 1); golden file (Task 2).
- Produces:
  - `func depsForItem(c *Catalog, item Item) []string` — `item.Deps` plus `EngineFor(item.Type)` when that engine exists and isn't `item.ID`, de-duplicated, order: deps first.
  - `func (c *Catalog) ResolveDeps(selectedIDs map[string]bool) map[string]bool`
  - `func (c *Catalog) ResolveDepsChecked(selectedIDs map[string]bool) (map[string]bool, []string)`
  - `RequiredDependencies(cat *catalog.Catalog, ids []string) (deps, missing []string)`
  - `StillRequired(cat *catalog.Catalog, remaining, removed []string) []string`
  - `ResolveInitSelection(cat *catalog.Catalog, presetName string, add, remove []string) ([]string, string, error)`
  - The host-tui `DepResolver` type is unchanged; only the closure in root.go changes.

- [ ] **Step 1: Replace the semantics tests in `deps_test.go`**

```go
func TestResolveDepsAddsEngineForType(t *testing.T)        // kiwix serves zim; selecting a zim → auto {kiwix}
func TestResolveDepsCombinesExplicitDepsWithEngine(t *testing.T) // zim with deps [7z] → auto {kiwix, 7z}
func TestResolveDepsEngineOfOwnTypeIsNotSelfDep(t *testing.T)    // engine of type X that serves X → auto excludes itself, no loop
func TestResolveDepsTransitiveThroughEngineDeps(t *testing.T)   // pmtiles → maplibre-vendor → go-pmtiles, dufs
func TestResolveDepsCheckedReportsMissingEngineDep(t *testing.T) // engine with deps [ghost] → missing [ghost]
```

Delete `TestLoadDepDefaults`, `TestLoadDepDefaultsMissing`, `TestResolveDepsExplicitOverride` and `TestResolveDepsExplicitEmpty`.

- [ ] **Step 2: Run to verify they fail**

Run: `cd host-cli && go test ./internal/catalog/ -run TestResolveDeps -v`
Expected: FAIL (signature mismatch / missing engines).

- [ ] **Step 3: Add the fields to the five engine recipes, delete `recipes/dep-defaults.yaml`, change `deps.go`/`embed.go` and every caller listed above.** Run `scripts/sync-catalog.sh`.

- [ ] **Step 4: Run the golden test unchanged against the new resolver**

Run: `cd host-cli && go test ./internal/catalog/ -run 'TestResolveDeps|TestAutoDepsMatchGolden' -v`
Expected: PASS. Do not regenerate the golden file. A difference here is a migration bug to fix, unless it's a missing-set entry that only moved between `auto` and an explicit preset item.

- [ ] **Step 5: Run everything**

Run: `make verify`
Expected: all modules pass; `grep -rn 'dep-defaults\|DepDefaults' --include='*.go' --include='*.sh' --include='*.md' host-cli host-tui scripts recipes` prints only historical docs.

- [ ] **Step 6: Check the user path on a scratch vault** (clone of `~/.cache/svalbard-scratch/shared-vault`, per AGENTS.md): `svalbard add <a zim id>` adds kiwix-serve if absent, and `svalbard add osm-uusimaa` adds `maplibre-vendor`, `go-pmtiles` and `dufs`. Output wording is unchanged from main.

- [ ] **Step 7: Commit**

```bash
git add -A recipes host-cli/internal/catalog host-cli/internal/commands host-cli/internal/cli
git commit -m "refactor(catalog): engines declare the types they serve; retire dep-defaults.yaml"
```
