# Recipe relationships, stage 3: the editor, "Open with" and the drive surfaces — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The FreeSewing pattern editor installs as a companion app built on the user's computer. "Open with…" opens the exact item in its tool. The drive menu and the web page show each item's relations.

**Architecture:**
- **Node build layer:** a new `-node` tools image target adds one Node layer on top of the base image. `npm`/`node` steps always run there.
- **Builder staging:** the unused `build.builder` field is wired so a recipe can ship a builder folder (lockfile, sources) into its build.
- **"Open with" launch path:** each app already runs on its own localhost port with the drive as its root. So "Open with" only needs a launch path passed to the app server, which this stage also hardens.
- **Relations from one source:** the menu (`actions.json`) and the web inventory read relations from the host's resolution (`recipes.json`).

**Tech Stack:** Go (host-cli, drive-runtime), Dockerfile + GitHub Actions, Node 24/npm (esbuild, Tailwind 4, daisyUI 5) inside the tools image, vanilla JS (web launcher UI).

**Spec:** `docs/plans/2026-11-28-recipe-relationships-design.md`. Stages 1–2 are merged (`3523f3d`). Evidence from the editor bundling test is summarized under Task 3.

## Global Constraints

- Recipes never name a Docker image. Tool routing in `host-cli/internal/builder/pipeline.go toolsImage` picks it:
  - `zimit`/`warc2zim`/`browsertrix-crawler` → `-browser`
  - `npm`/`npx`/`node` → `-node`
  - everything else → base
- `npm`, `npx` and `node` never run from the host PATH, even when installed there.
- `ToolsImageVersion` goes from `0.6.0` to `0.7.0`. The publish workflow publishes `0.7.0`, `0.7.0-browser` and `0.7.0-node`.
- The editor makes no network request beyond its own origin when used: no CDN images, no backend, no fonts.
- The app server serves `GET`/`HEAD` only. It answers only to `localhost`/`127.0.0.1` at its own port, and refuses dot-segments and symlinks that leave the drive.
- Relations reach the drive only through `recipes.json` and `actions.json`. The drive runtime does no catalog lookups.
- The engine-stop warning in the design is already met by the web launcher's shared-service-key confirmation (`service-register.js controlServices`, `frontpage.js` item stop). No work here.
- Keep Aven refs out of commits. Run `scripts/sync-catalog.sh` after recipe changes.

## Review Focus

1. A data file whose path has spaces or `#`/`?` (`data/my data#1.sqlite`) must open in sqliteviz. That means `{item_url}` is percent-encoded once, and the tool loads it.
2. A launch path that is absolute, has a scheme, starts with `//`, or contains `..` (`//evil.example/`, `javascript:`, `../../.svalbard/`) is refused before the browser opens.
3. A request to the app server with `Host: evil.example` (DNS rebinding) is refused. A symlink inside `apps/<id>/` pointing outside the drive returns 404. So does a request for `/.svalbard/recipes.json`.
4. A host with npm installed still builds the editor in the `-node` container: the build log shows the image, and the host's `node_modules` is untouched.
5. The lockfile was resolved on macOS but must install on linux/amd64 and linux/arm64 containers. The esbuild and Tailwind oxide platform binaries must come from the lockfile, with no network fallback beyond the registry.

---

### Task 1: The `-node` tools layer and routing

**Files:**
- Modify: `Dockerfile` (new stage `tools-node` after `tools-base`: `FROM tools-base AS tools-node`, `RUN apk add --no-cache nodejs npm`, labels like `tools-browser`)
- Modify: `.github/workflows/publish-tools-image.yaml` (third build of `target: tools-node`, tags `<version>-node`, both platforms like base)
- Modify: `host-cli/internal/builder/builder.go:23-26` (`ToolsImageVersion = "0.7.0"`, new `NodeToolsImage`)
- Modify: `host-cli/internal/builder/pipeline.go` (`toolsImage`; the host-tool lookup before it)
- Test: `host-cli/internal/builder/pipeline_test.go`

**Interfaces:**
- Produces:
  - `const NodeToolsImage = "ghcr.io/pkronstrom/svalbard-tools:" + ToolsImageVersion + "-node"`
  - `toolsImage("npm"|"npx"|"node", "")` returns `NodeToolsImage`, and `NodeToolsImage` is an accepted requested image
  - `func hostToolAllowed(tool string) bool`, false for `npm`, `npx`, `node`, `zimit`, `warc2zim` and `browsertrix-crawler`

- [ ] **Step 1: Write the failing tests**

```go
func TestToolsImageRoutesNodeTools(t *testing.T)   // npm, npx, node → NodeToolsImage; zimit → BrowserToolsImage; tippecanoe → BaseToolsImage
func TestNodeToolsNeverRunFromHostPath(t *testing.T) // hostToolAllowed("npm") == false; hostToolAllowed("tippecanoe") == true
```

- [ ] **Step 2: Run to verify they fail:** `cd host-cli && go test ./internal/builder/ -run 'ToolsImageRoutesNodeTools|NodeToolsNeverRun'` → FAIL.

- [ ] **Step 3: Implement.** Check `hostToolAllowed` before `findTool` in the exec path. Add the Dockerfile stage and the workflow job.

- [ ] **Step 4: Build the image locally and check it:** `docker build --target tools-node -t svalbard-tools:dev-node .` and then `docker run --rm svalbard-tools:dev-node sh -c 'node --version && npm --version && tippecanoe --version'`. Expected: Node 24.x, npm, and the base tools all present. Record `docker image inspect` sizes: the node layer should be about 60 MB over base.

- [ ] **Step 5: Run:** `make verify` → PASS. Commit: `feat(builder): a node tools layer for npm builds`. Publishing `0.7.0*` happens through the workflow on merge and is the owner's push; note it in the handoff.

### Task 2: Stage a recipe's builder folder into its build

**Files:**
- Modify: `host-cli/internal/catalog/embed.go` (`BuilderFiles`)
- Modify: `host-cli/internal/builder/pipeline.go` (`runPipeline` before steps; `buildTemplateVars`)
- Test: `host-cli/internal/builder/pipeline_test.go`, `host-cli/internal/catalog/embed_test.go`

**Interfaces:**
- Produces:
  - `func BuilderFiles(name string) (fs.FS, error)`. Returns `embedded/recipes/builders/<name>` as a sub-FS when it's a folder, or a one-file FS when it's a file. Unknown names give an error naming the builder.
  - When `recipe.Build.Builder != ""`, the pipeline copies it to `<workdir>/builder/` before step 1 and sets `vars["builder"]` to that path. Docker steps then see `/work/builder`.

- [ ] **Step 1: Failing tests**

```go
func TestBuilderFilesFolderAndFile(t *testing.T)       // folder → files listed; "web-video-zim.py" → one file; "nope" → error containing "nope"
func TestPipelineStagesBuilderBeforeSteps(t *testing.T) // recipe with build.builder and an exec step whose args use {builder} → resolved arg is <workdir>/builder/...
```

- [ ] **Step 2: Verify they fail; Step 3: implement; Step 4:** `cd host-cli && go test ./internal/builder/ ./internal/catalog/` → PASS.

- [ ] **Step 5:** Check the existing recipe that already names a builder, `recipes/maps/foraging-habitats-fi.yaml` (`builder: foraging-habitats-fi-pmtiles.py`). Its key is at the recipe's top level, not under `build:`, so leave it unchanged and note it for its own task. Commit: `feat(builder): stage a recipe's builder files into its workdir`.

### Task 3: The FreeSewing editor recipe

The bundling test (2026-11-28, throwaway) proved these, all in an isolated Chrome:
- **The bundle:** `@freesewing/react` 4.10.2's `Editor`, bundled with esbuild into a 5.6 MB `main.js` and a separate 1.6 MB `export-worker.js`, with 157 KB of CSS from Tailwind 4 + daisyUI 5 using FreeSewing's own `sites/org/src/css/*.css`.
- **Offline use:** it renders with the backend off (`config.enableBackend: false`). Typed measurements draft Aaron. A4-tiled PDF export (554 KB) runs in the worker from the same origin.
- **Packaging fixes it needed:**
  - Install the `@freesewing/*` siblings the react package imports without declaring them: config, utils, i18n, plugin-i18n, plugin-svgattr, plugin-theme, plugin-timing and plugin-transform, plus `react-markdown`.
  - npm override `@uiw/codemirror-themes-all@4.25.12`. 4.25.13 depends on an unpublished theme.
  - `he@1.2.0`. 2.0 has no default export.
  - Alias `@docusaurus/theme-common` (`useColorMode`) and `@theme/Admonition` to small local stand-ins.
  - Bundle the worker at `export-worker.js` next to `main.js`. It's loaded by `new URL('./export-worker.js', import.meta.url)`.
- **Remaining external requests:** 74 design photos from `cdn.freesewing.eu/design/*.webp`.

**Files:**
- Create the builder folder `recipes/builders/freesewing-editor/` with:
  - `package.json` and `package-lock.json` (pinned, integrity hashes, the override above)
  - `build.mjs` (esbuild JS API plus the Tailwind CLI; `node build.mjs <outdir>`)
  - `src/main.jsx`
  - `src/shims/theme-common.js` and `src/shims/admonition.js`
  - `css/*.css`: FreeSewing's theme CSS from a pinned commit, MIT, with a header naming the commit
  - `index.html`
  - `README.md`: what it is, how to update the pins, and the commit the CSS came from
- Create: `recipes/tools/freesewing-editor.yaml`
- Modify: `presets/packs/homesteading.yaml` (after `freesewing-docs`)

**Interfaces:**
- Consumes: Task 1 routing and Task 2 `build.builder` / `{builder}`.
- Produces: recipe `freesewing-editor` with these fields:
  - `type: app`, `strategy: build`, `companions: [freesewing-docs]`
  - `menu` in Apps, label "FreeSewing pattern editor"
  - `build: {family: app-bundle, builder: freesewing-editor, network: true}` with steps:
    1. `exec: npm`, `args: [ci, --prefix, "{builder}", --no-audit, --no-fund]`
    2. `exec: node`, `args: ["{builder}/build.mjs", "{output_dir}"]`
    3. `verify: "{output_dir}"`, `not_empty: true`
  - `license: MIT`, attribution "Joost De Cock and FreeSewing contributors"

- [ ] **Step 1: Make the editor default to line drawings and leave out the CDN photos.** Find the design picker's photo/line-drawing state in `@freesewing/react` (`components/Editor/components/views/DesignsView.mjs`). Default it to line drawings via `preload`/`config`, or through an esbuild `define`/plugin that rewrites the `cdn.freesewing.eu/design/` URL builder to the bundled line drawing. Record which in the README.

- [ ] **Step 2: Write the builder folder and recipe;** run `scripts/sync-catalog.sh`.

- [ ] **Step 3: Build on a scratch vault** (clone of `~/.cache/svalbard-scratch/shared-vault`) with the locally built `svalbard-tools:dev-node` image. Tag it as `0.7.0-node` locally, because the build resolves `NodeToolsImage`. Run `svalbard add freesewing-editor && svalbard apply`. Expected:
  - the build log names the `-node` image;
  - `apps/freesewing-editor/` holds `index.html`, `main.js`, `export-worker.js` and `main.css`;
  - the size is recorded in `size_gb`.

- [ ] **Step 4: Check offline in an isolated browser** (chrome-devtools-mcp), started through the drive's apps action on the scratch vault:
  - the design picker shows line drawings;
  - typed measurements draft Aaron;
  - A4 PDF export downloads a non-empty `application/pdf`;
  - `list_network_requests` shows only the app's own origin.

- [ ] **Step 5:** Run `make verify` → PASS. Commit: `feat(catalog): add the FreeSewing pattern editor as a companion app`.

### Task 4: The app server takes a launch path and is confined

**Files:**
- Modify: `drive-runtime/internal/apps/apps.go`. `Run` currently serves `http.FileServer(http.Dir(driveRoot))` and opens `/apps/<id>/`.
- Modify: `drive-runtime/internal/frontpage/inventory.go` (`specFor` "apps": pass `args["path"]`), `drive-runtime/cmd/svalbard-drive/main.go` (the apps builtin)
- Test: `drive-runtime/internal/apps/apps_test.go`

**Interfaces:**
- Produces:
  - `func LaunchURL(base, appID, path string) (string, error)`. With an empty path it returns `base + "/apps/<id>/"`. Otherwise the path is joined under `/apps/<id>/`, and any path that is absolute, has a scheme, starts with `//`, or contains a `..` segment is refused.
  - `func Handler(driveRoot string, port int) http.Handler`. It allows `GET`/`HEAD` only and checks Host against `localhost:<port>` and `127.0.0.1:<port>`. It refuses any path segment starting with `.`, and serves through `os.Root(driveRoot)`, so symlinks leaving the drive fail.
  - The apps builtin action accepts `args["path"]`.

- [ ] **Step 1: Failing tests**

```go
func TestLaunchURLJoinsPathUnderApp(t *testing.T)   // ("http://localhost:8083","sqliteviz","index.html#/load?data_url=%2Fdata%2Ffimea.sqlite&data_format=sqlite")
func TestLaunchURLRefusesEscapes(t *testing.T)      // "//evil.example/", "javascript:alert(1)", "../../.svalbard/x", "/abs" → error
func TestHandlerRefusesForeignHost(t *testing.T)    // Host: evil.example → 421 or 403
func TestHandlerHidesDotfilesAndOutsideSymlinks(t *testing.T) // /.svalbard/recipes.json → 404; apps/x/link -> /etc → 404; /data/fimea.sqlite → 200
```

- [ ] **Step 2: Verify they fail; Step 3: implement; Step 4:** `cd drive-runtime && go test ./internal/apps/ ./internal/frontpage/` → PASS.

- [ ] **Step 5:** Check that the maps server (`drive-runtime/internal/maps/maps.go`), which serves the drive root the same way, can use `Handler`. If it can, switch it in the same commit. If its viewer needs dot-paths, leave it and file it in the Aven inbox. Commit: `fix(apps): confine the app server and accept a launch path`.

### Task 5: "Open with" opens the item; companions show in the drive menu

**Files:**
- Modify: `host-cli/internal/toolkit/toolkit.go` (the `OpenWithTool` row building, ~line 498; `relationsForEntries`)
- Modify: `host-cli/internal/catalog/relations.go` (`ResolveRelations`: `OpenedBy` excludes the recipe itself)
- Modify: `recipes/tools/sqliteviz.yaml`: `opens: [{type: sqlite, launch: "index.html#/load?data_url={item_url}&data_format=sqlite"}]` (route confirmed in sqliteviz 0.32.1 `src/router.js` and `LoadView.vue`)
- Test: `host-cli/internal/toolkit/relations_test.go`, `host-cli/internal/catalog/relations_test.go`

**Interfaces:**
- Consumes: Task 4's apps `path` arg.
- Produces:
  - Menu rows for data a tool opens:
    - The item's own row opens in the first app tool, `apps{app: <tool>, path: <launch with {item_url} = url.PathEscape-per-segment("/" + RelativePath)>}`.
    - Every further app tool adds a row with id `<item>@<tool>` and label `<item label> — open with <tool label>`.
    - Tools that aren't `type: app` are left out of these rows (deferred review minor 1).
  - `ResolveRelations`: `OpenedBy` never contains the recipe's own id (deferred minor 4).
  - Menu rows of recipes with realized companions get `note: "goes with <partner label>"`. The terminal menu has no submenus (`drive-runtime/internal/config/config.go MenuItem`), so the partner's own row stays where its type puts it.

- [ ] **Step 1: Failing tests**

```go
func TestOpenWithRowCarriesLaunchPath(t *testing.T)     // fimea + sqliteviz(launch) → args app=sqliteviz, path contains "data_url=%2Fdata%2Ffimea.sqlite"
func TestOpenWithEncodesSpacesAndHashes(t *testing.T)   // RelativePath "data/my data#1.sqlite" → "%2Fdata%2Fmy%20data%231.sqlite" (Review Focus 1)
func TestOpenWithSkipsNonAppTools(t *testing.T)         // sqlite3(binary, opens sqlite) + sqliteviz → row opens sqliteviz; no sqlite3 row
func TestOpenWithAddsRowPerExtraTool(t *testing.T)      // two app tools → item row + "<item>@<tool2>" row
func TestCompanionNoteOnMenuRows(t *testing.T)          // docs + editor realized → docs row note "goes with FreeSewing pattern editor"
func TestOpenedByExcludesSelf(t *testing.T)             // catalog test: a tool that opens its own type
```

- [ ] **Step 2: Verify they fail; Step 3: implement; Step 4:** `cd host-cli && go test ./internal/toolkit/ ./internal/catalog/` → PASS. Run `scripts/sync-catalog.sh`.

- [ ] **Step 5: User path on a scratch vault** with fimea and sqliteviz. Run `./run`, choose the fimea row, and sqliteviz opens with the Fimea tables loaded. Check it in the isolated browser. Commit: `feat(toolkit): open data in its tool, and note companions in the menu`.

### Task 6: Relations on the web page

**Files:**
- Modify: `drive-runtime/internal/mcp/metadata.go` (`RecipeMeta` gains `Relations`)
- Modify: `drive-runtime/internal/frontpage/inventory.go` (`entry` gains `Relations`), `drive-runtime/internal/frontpage/previews.go` (`addRecipePreview` copies it)
- Modify: `host-cli/internal/weblauncher/ui/frontpage.js` (`renderRoute`/`renderItem`: fill `#item-recipe`, which today is only cleared, ~line 819), `host-cli/internal/weblauncher/ui/index.html` only if `#item-recipe` needs a heading
- Test: `drive-runtime/internal/frontpage/server_test.go`, `drive-runtime/internal/mcp/metadata_test.go`

**Interfaces:**
- Produces:
  - `mcp.Relations{Needs, Serves []string; Opens []OpenSpec{Type, Launch}; ServedBy, OpenedBy, Companions []string}` with the JSON field names of `host-cli` `catalog.Relations`.
  - `entry.Relations *mcp.Relations \`json:"relations,omitempty"\``, set when `RecipeID` is set.
  - The item page's `#item-recipe` shows, each only when non-empty:
    - "Needs: …" and "Served by: …", as labels;
    - "Goes with: …", as links to the partner entries, found by `recipeId`, each naming the partner's section;
    - "Open with: …", as buttons that start the matching menu entry (`<item>` or `<item>@<tool>`) through the existing open action.

- [ ] **Step 1: Failing tests**

```go
func TestLoadMetadataReadsRelations(t *testing.T)          // recipes.json with relations → RecipeMeta.Relations filled; without → nil, no error (old vaults)
func TestInventoryEntryCarriesRelations(t *testing.T)      // GET /api/inventory → the docs entry has relations.companions == ["freesewing-editor"]
```

- [ ] **Step 2: Verify they fail; Step 3: implement the Go side and the JS rendering; Step 4:** `cd drive-runtime && go test ./internal/mcp/ ./internal/frontpage/` → PASS.

- [ ] **Step 5: Check in a browser** with `./run web --no-open` on the scratch vault holding fimea, sqliteviz, freesewing-docs and freesewing-editor, using chrome-devtools-mcp:
  - FreeSewing docs (Reading room) shows "Goes with: FreeSewing pattern editor · Instruments", and the link opens the editor's item.
  - Fimea shows "Open with: sqliteviz", which loads the database.
  - A ZIM shows "Served by: kiwix-serve".

  Take screenshots for the owner. Commit: `feat(frontpage): show recipe relations on the item page`.

### Task 7: The remaining review minors

**Files:**
- Modify: `host-cli/internal/cli/root.go`:
  - `catalog <id>` lines get a `<id>:` prefix;
  - `init --add` prints `commands.Suggestions` like `add` does.
- Modify: `host-cli/internal/catalog/relations.go` (`validateRelations`):
  - `serves: [zim, zim]` reports "recipe kiwix lists zim twice";
  - unknown keys in an `opens` mapping fail, via `yaml.Node` decoding with `KnownFields`.
- Modify: `host-cli/internal/catalog/relations_test.go`: the personal-to-personal companion test uses a declaring file that sorts first (`a.yaml` naming `z`).
- Modify: `host-tui/internal/wizard/model.go`: keep the `tui.CompanionTicker` on the wizard model, not the pack picker, so declined companions survive stepping back.
- Modify: `docs/usage.md`, "Personal recipes" (~line 342). Say that `companions:` is allowed, and that `serves`/`opens` or an unknown companion skips the recipe.

- [ ] **Step 1: One failing test per code change:**

```go
func TestCatalogRelationLinesNameTheRecipe(t *testing.T)
func TestInitAddPrintsSuggestions(t *testing.T)
func TestServesDuplicateTypeMessage(t *testing.T)
func TestOpensMappingUnknownKeyFails(t *testing.T)
func TestUserCompanionDeclaredBeforeItsTargetLoads(t *testing.T)
func TestWizardKeepsDeclinedCompanionAcrossSteps(t *testing.T)
```

- [ ] **Step 2: Verify they fail; Step 3: implement; Step 4:** `make verify` → PASS. Commit: `fix: relationship polish from the stage 2 review`.
