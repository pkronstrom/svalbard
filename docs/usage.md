# Svalbard Usage Guide

This guide describes the Go host CLI shipped as the `svalbard` binary.

The model:

- A vault is a plain directory with `manifest.yaml`, downloaded artifacts, generated toolkit files, and the on-drive runtime.
- The host CLI reconciles desired state against realized state.
- Python is used only by specialized builder scripts under `catalog/recipes/builders/`, which run inside the `svalbard-tools` container during build-from-source recipes. The host CLI itself has no Python dependency.

Commands below assume `svalbard` is on your `PATH` (see [README — Install](../README.md#install)). When developing from source you can substitute `go run ./host/cli/cmd/svalbard` for `svalbard`.

## Core Flow

1. Run the guided wizard to create a vault and select a preset.
2. Wait for the wizard's apply step to download and materialize content.
3. Build the search index.
4. Run the generated `./run` launcher from the vault root.

Example:

```bash
svalbard init /Volumes/MyDrive   # opens interactive wizard — pick preset, apply
svalbard index --vault /Volumes/MyDrive
cd /Volumes/MyDrive && ./run
```

Run `./run web` from the vault for a browser dashboard. The sidebar lists installed actions and HTML pages under the vault's `workspace/`. In the catalogue, filter installed items by name, description, tag, or format and view them by collection, under the menu's headings, or A–Z. Archives, documents and apps open in the page when selected. Maps open in the dashboard's **Maps** view: the margin becomes the layer panel (basemap, overlays grouped by kind with their descriptions and sizes, the graticule), tapping the map shows what is there with its WGS84 and ETRS-TM35FIN coordinates, and the locate button asks the browser for this computer's position. `./run maps` opens the dashboard at Maps. Its **Pins** tab keeps your own places, areas and lines in named collections: **⚑ Pin** on a tapped place pins it, **Draw area** and **Draw line** add shapes, and each collection exports as GeoJSON or GPX for a phone or GPS. Collections are GeoJSON files in `workspace/maps/`, so the drive's assistants can read them too. The search box above the panel finds typed coordinates (decimal degrees, degrees and minutes, or ETRS-TM35FIN), your pins, and, with `mml-places-fi` installed, about 800 000 Finnish place names; `./run places <name>` searches the same names from a terminal. The **Print** tab shows the page's ground footprint on the map for a chosen paper (A5, A4, A3, Letter), orientation and scale (1:10 000 to 1:250 000); pan to place it, or tap two corners to fit an area. **Save PDF** gives a true-scale page with an ETRS-TM35FIN grid, scale bar, north arrow, layers, sources and the page's measured edge distortion; **Save PNG** gives the map alone. Both are made in the browser at up to 300 dpi. With a routing recipe such as `osm-routing-uusimaa` installed, the **Route** tab plans routes on foot, by bike or by car: **Route from** and **Route to** on a place's card, or taps on the map while the tab is open, set the start and end; stops can be added, and the route's length, time, climb and descent, a height profile, its steps and the shelters, water points, huts and shops along the way show beside the map. A route saves into the Routes collection, exports as GPX and prints. From a terminal, `./run route [--foot|--bike|--car] <from> <to>` gives a route with its steps, from places named on the map or `latitude,longitude` points. AI clients and models open in the dashboard's terminal with their own command, such as `./run opencode` or `./run qwen-4b`; a model's **Chat in browser** opens it in Open WebUI. **Wiki** opens the SilverBullet Markdown editor when installed. **Serve everything** starts the vault's available services and provides a local link to browse drive files. **Share on local network** starts the file server on the network.

`./run <name>` opens any menu entry directly, by one of its aliases or its id. `./run --help` lists the commands and each entry's name.

Use the activity count near the foot of the rail to open the service drawer. **Full register** shows service state, endpoints, affected resources and recorded lifecycle events. Two archives sharing one Kiwix listener count as one running service. Stop or restart the whole listener from the register, or release a single archive from its Inspector. **Prepare for removal** pauses new launches, closes managed services and checks for remaining drive users. Close the dashboard and use the operating system’s eject command. A shared viewer such as the saved-apps workspace has one stop control. A catalogue row marked **Serving** uses a running service. Closing a reader lets it keep serving other tabs.

PDFs in the document collection open in the atlas reader with page, zoom and find controls. Wikiciv articles have a reading view with archive search, linked headings and images. **Original** restores the archived layout inside the dashboard. Archives with unsupported layouts use their original content. Its own navigation can add Back steps. Use the Catalogue breadcrumb to return directly to the filtered list. **Open original** opens the original viewer in a separate tab.

Archives listed in Overview and their search hits open through the dashboard's shared Kiwix library when the bundled Kiwix tools are installed. **Stop serving** removes an archive after its last active service releases it. Use `./run web --no-open` to print the dashboard URL without opening a browser. Use Ctrl+C to stop the dashboard and its services.

Open the private link printed by `./run web` and select **Terminal** to start your interactive shell in the vault folder. If the dashboard is already open in another tab, paste the private link into **Unlock terminal** there. The key expires when the dashboard stops. The shell runs as your local user. Opening it from **Settings** prefills `./run settings`. Press Enter to run it. **Activate sb Shell** opens a separate shell with the drive's `sb` command available. The terminal renders ANSI colors, including syntax highlighting provided by your shell or tools.

Everything the wizard and the TUI screens do has a command, so scripts and agents never need the TUI:

```bash
svalbard init /Volumes/MyDrive --preset default-64 --apply   # create and download in one step
svalbard catalog wikipedia                                   # find item ids
svalbard add wikipedia-en-100 --vault /Volumes/MyDrive       # select more, with dependencies
svalbard plan --vault /Volumes/MyDrive                       # what apply would do, with sizes
svalbard apply --vault /Volumes/MyDrive
svalbard status --vault /Volumes/MyDrive
```

`plan`, `status`, `catalog`, `preset list` and `preset show` take `--json`. Commands run inside a vault directory find it without `--vault`.

## Preparing a stick

USB sticks come formatted as exFAT, often with 128 KB clusters. Every file takes at least one cluster, so content made of many small files takes several times its size: Open WebUI's slim install takes 3.20 GB per platform at 128 KB clusters and about 0.6 GB at 4 KB. Large files such as ZIM archives and models lose almost nothing.

`svalbard init` warns when the disk's clusters are 32 KB or larger and estimates what they cost the selection. `svalbard status` shows the vault's size in files beside the space it takes on disk.

To avoid the cost, format the stick with 4 KB clusters before creating the vault. **Formatting erases everything on the disk you name: check the disk number or drive letter twice.**

macOS (here the stick is `disk4`):

```bash
diskutil list external                              # find the stick by its size and name
diskutil eraseDisk ExFAT SVALBARD GPT /dev/disk4    # erases the whole stick
diskutil list /dev/disk4                            # the partition named SVALBARD, e.g. disk4s2
diskutil unmountDisk /dev/disk4
sudo newfs_exfat -R -v SVALBARD -b 4096 /dev/rdisk4s2
diskutil mountDisk /dev/disk4
```

`diskutil eraseDisk` picks the cluster size itself; `newfs_exfat -b` then rewrites the partition with 4 KB clusters. If `diskutil list` shows no EFI partition (small sticks have none), the exFAT partition is `disk4s1`.

Windows (here the stick is `E:`), in an administrator prompt:

```bat
format E: /FS:exFAT /A:4096 /Q /V:SVALBARD
```

Linux (here the stick's partition is `/dev/sdX1`; find it with `lsblk` and unmount it first):

```bash
sudo mkfs.exfat -c 4K -L SVALBARD /dev/sdX1
```

## Catalog And Presets

The CLI loads the built-in catalog embedded from `catalog/recipes/` and `catalog/presets/`.

A recipe can supply an optional summary and image for the drive dashboard. Set either field or both.

```yaml
preview:
  summary: Field guide to coastal trails and river crossings.
  image:
    url: https://example.org/coastal-trails.jpg
    alt: Contour map of the coastal trail network
```

During apply, the host downloads the image and caches an offline JPEG within 480 × 300 pixels and 128 KiB. The dashboard uses the recipe description when the summary is absent and a notebook illustration by type when an image is unavailable.

- `svalbard preset list` shows the embedded preset names and your custom presets.
- `svalbard preset copy <source> <target>` starts a custom preset in `~/.config/svalbard/presets/` that extends `<source>`.
- The init wizard offers the embedded presets and every valid custom preset.

A custom preset that fails validation is skipped with a warning naming the file and the reason; see "Custom presets" in the README.

Each built-in preset has a `label`, the edition name the provisioner page shows (`default-128` is Scholar). A region adds its material on top of the default editions: its presets extend the default preset of the same size (`finland-128` extends `default-128`), and a region file of `kind: region`, named after the region, says what it adds. The page offers that material as an addition to every edition with a counterpart in the region, so a new region needs only its presets and this file:

```yaml
name: sweden
kind: region
label: Swedish material
description: Swedish encyclopedias, guides and maps on top of the edition
sources: []
```

## Vault Layout

After `apply`, a vault typically contains:

- `manifest.yaml`: desired and realized state
- `library/`: imported local files and library metadata
- `zim/`, `maps/`, `models/`, `tools/`: realized content, depending on selected items
- `wiki/`: your own wiki pages, one Markdown file per page, created the first time the wiki is used
- `.svalbard/`: runtime metadata, embedded runtime binaries, and generated action config
- `run` and `activate`: launcher scripts for the on-drive runtime
- `.svalbard/maps.json`: the map layers the dashboard's Maps view draws, when map content is present

## Commands

### `svalbard launch [status|stop] [--no-open] [--foreground]`

Opens the Assembly Room in your browser: a local page for creating a vault and keeping it current. **Create a new vault** chooses where it goes (or leaves that for later), an edition (Essentials for a 2 GB stick up to Repository for 2 TB, optionally with Finnish material), and, if you like, the recipes themselves; Review then shows exactly what will be downloaded and how much space is left before anything is written. **Open existing vault** shows what the vault holds and lets you add or remove recipes, stage updates, add your own files, change the computers it runs on and its search setup.

Changes are staged in a draft kept on this computer, not on the drive: nothing is written until you review them and press Synchronize (or Create vault), and a draft survives closing the page or restarting the server. Each recipe says what will happen to it: installed, add, added for another recipe, remove or update. After writing, the page checks that nothing is left to download and that the search index is built, and on a Mac can eject the drive.

The page's server keeps running after you close the terminal or the tab, so a download carries on; reopening the page picks up its progress. **Close the Assembly Room**, at the foot of the page's left bar and on its first page, stops it; while a download runs, the page says so first and closes only when you choose **Close anyway**. `svalbard launch status` prints the page's address, and `svalbard launch stop` cancels any running work and stops the server; the next apply carries on where it stopped. The page shows this computer's Svalbard version and, once an hour while online, asks GitHub for the newest release and links to it when it is newer; set `SVALBARD_NO_UPDATE_CHECK=1` to turn that check off. A vault's overview says which Svalbard is on the drive, and when it is older than this computer's, **Update Svalbard on the drive** installs this one (any apply does). `svalbard launch --foreground` instead runs the server in the terminal you start it from until you press Ctrl-C, which also cancels any running work; `svalbard launch` and `svalbard launch status` from another terminal find it meanwhile.

Only one change runs on a vault at a time. If the terminal, the TUI or the page is already changing a vault, the others say so instead of waiting. When the vault's selection was changed somewhere else, such as with `svalbard add`, Synchronize stops, shows what changed and offers to keep both instead of overwriting it.

### `svalbard init [path]`

Without flags, open the guided setup wizard. The wizard handles preset selection, vault directory creation, manifest seeding, and the initial download/apply in one flow. The optional `path` argument pre-fills the destination so you don't have to type it in the wizard.

With `--preset` or `--add`, create the vault without the wizard and with the same result:

- `--preset <name>`: the preset to start from
- `--add <ids>` / `--remove <ids>`: recipe ids, packs or presets to add or leave out; required dependencies are included
- `--platform <names>`: platforms the vault runs on, or `all` (default: this computer's)
- `--apply`: download the content and build the search index right away

Example:

```bash
svalbard init /Volumes/MyDrive
svalbard init /Volumes/MyDrive --preset default-64 --add ai/harnesses --platform all --apply
```

### `svalbard catalog [words...] [--json]`

List the items a vault can hold: id, type, size, the packs that include it and a description. Every word given must appear in one of those fields.

### `svalbard add <item...> --vault <path>`

Add items to the vault's desired state, together with the dependencies they need (a ZIM brings `kiwix-serve`). An id the catalog does not have is an error and changes nothing.

Each argument is one of:

- a recipe id from `svalbard catalog`
- a preset or pack name, which adds every item in it
- a local imported item such as `local:manual`

### `svalbard remove <item...> --vault <path>`

Remove items (or every item of a preset or pack) from desired state. It warns when a remaining item still needs one you removed, and fails if none of the named items was selected.

### `svalbard plan --vault <path> [--json]`

Show what `apply` would download or remove, with sizes and build requirements.

Use this before `apply` when you want to inspect the reconciliation result.

### `svalbard apply --vault <path>`

Execute the reconciliation plan:

- resolve item URLs
- download artifacts
- update realized entries in `manifest.yaml`
- regenerate runtime metadata and launch scripts
- print one line per item as it starts, finishes or fails
- build the vault's configured search index
- list the realized PMTiles layers for the dashboard's Maps view, and say when web-launcher has an update to match the drive's runtime

### `svalbard update [item...] [--all] [--replace] [--mark-current] [--json]`

Update installed items whose recipe changed since they were installed. `apply` never does this: it only downloads what is missing and deletes what was deselected.

- no arguments: list the items with an update available
- `--all`: update every one of them
- item ids: acquire those items again whatever their state, which also picks up a newer upstream file for a recipe that follows the latest release

Each installed copy is kept until its new one is in place, and put back if the download or build fails. That needs room for both copies; `--replace` deletes the installed copy first, and a failed `--replace` leaves the item pending.

The dashboard's Updates screen does the same: every listed item starts ticked, Space unticks one, and `r` deletes installed copies first. That choice starts on when the vault lacks room for both copies.

`status` shows a version for every installed item:

- `current`: installed from the recipe as it is now
- `update available`: the recipe changed
- `unknown`: installed before versions were recorded. `svalbard update <id>` downloads it again; `svalbard update --mark-current` records it as current without downloading, for the ids given or for every unknown item. Use that when you trust the installed copy matches today's recipe. An item whose recipe pins a checksum the installed file does not have is left unknown
- `withdrawn, kept`: no longer in the catalog. It cannot be updated, stays on the vault through `apply` and `update`, and goes only if you `remove` it
- `local`: a file you imported
- `by document`: a document collection. `apply` fetches its new and changed documents, and `update` leaves it alone

Python tools are updated in place: each tool is reinstalled beside its installed copy, which is kept if that fails, so `--replace` makes no difference to them. Updating `svalbard-python` reinstalls every Python tool on the vault.

### `svalbard status --vault <path> [--json]`

Print the vault name, preset, desired count, realized count, pending count, and a per-item table.

An item whose recipe has no download for any of the vault's platforms, such as a Linux-only tool on a vault made for macOS, is listed as `other platform`. A selected item that was never installed and is not in the catalog on this computer is listed as `unavailable`. `apply` skips both, says so, and neither counts as pending.

### `svalbard import <file> --vault <path> [--add] [--name <name>]`

Import a local file into the vault library.

- `--add` also appends the new `local:*` id to desired state
- `--name` overrides the derived output name

Example:

```bash
svalbard import ../manual.pdf --vault /Volumes/MyDrive --add --name field-manual
svalbard apply --vault /Volumes/MyDrive
```

The current implementation imports local files only — remote web/media ingestion is not part of the host CLI.

### `svalbard preset list [--json]`

List preset and pack names. `--json` adds kind, region, size, item count and description.

### `svalbard preset show <name> [--json]`

List the items a preset or pack contains.

### `svalbard preset copy <source> <target>`

Write a preset YAML file to the target path.

Example:

```bash
svalbard preset copy default-128 ../tmp/default-128.yaml
```

### `svalbard skill print` / `svalbard skill install --agent <agent>`

Teach a coding agent to create and manage vaults with the commands above. The skill is a short `SKILL.md` built into the binary; nothing installs it for you.

- `print`: write the skill to standard output
- `install --agent claude|codex|opencode|pi`: write it to that agent's skills directory in your home folder
- `install --dir <path>`: write it to `<path>/svalbard/SKILL.md` instead

Installing again replaces the previous copy, which is how you pick up a newer version after upgrading `svalbard`.

### `svalbard index --vault <path> [--type keyword|semantic|full] [--plan]`

Build the SQLite search index from the vault's ZIM files and documents: the keyword index by default, `semantic` for embeddings (needs an embedding model on the vault), `full` for both.

`--plan` builds nothing. It says what meaning search and video speech would cover on this vault with its saved exclusions, and how long each takes on this computer:

```text
Meaning search (off): embeddinggemma-2, 107247 of about 108693 passages left, about 60 min (estimate)
Video speech (off): 106 of 330 videos transcribed, 224 left, about 2 h 29 min (estimate)
  Wikibooks                                  54329 passages left    0 videos  about 30 min (estimate)
  Wikipedia                                   1069 passages left    0 videos  under a minute
```

Estimates become measurements after the first real run on a computer. To turn meaning search or video speech on, or to leave archives out of them, use the Search page in `svalbard launch`: both are off until chosen, and the choice is kept in the manifest (`desired.options.index`) for every later apply and update. Large archives searched through their own index, such as Wikipedia, are keyword only; the documents and videos inside them can still be chosen.

The generated database is written under `data/search.db`.

The PDFs and EPUBs stored inside a ZIM are indexed page by page too. Some archives are mostly documents: the zimgit series (water, medicine, knots, food preparation, post-disaster) and `usda-2015`, the USDA home canning guide, are a small web app around a set of PDFs, and WikEM carries 48 clinical PDFs. The index skips the archive's own web-app files (scripts, styles, source maps, templates) and reports the documents per archive:

```text
Documents in zimgit-post-disaster_en_2024-05.zim:
  zimgit-post-disaster_en_2024-05: 108 documents, 11466 pages; 6 not searchable
    files/Foraging (5).pdf  not searchable: scanned: no text layer, needs OCR
```

An EPUB that is the same book as an HTML page of the archive, as in Gutenberg ZIMs, is left out: its text is indexed already. An index built by an older `svalbard` picks the documents up at the next `index` or `apply`, which reads again only the archives that hold documents or web-app files.

### Search inside archived videos

Video indexing is optional on both `apply` and `index`. Import your own ZIM
with `svalbard import <file.zim> --add --vault <path>` to place it among the
vault's searchable archives.

```bash
svalbard apply --vault /Volumes/MyDrive --video-index captions
svalbard apply --vault /Volumes/MyDrive --video-index transcribe \
  --video-zim your-video-archive.zim --video-limit 1
```

`captions` indexes supported WebVTT and SRT tracks and timestamped chapter
labels. `transcribe` also generates speech text for videos that lack usable
captions. The first transcription builds a dedicated FFmpeg and Parakeet
Docker image and caches the 465 MiB model download on the host. Later runs
reuse the image, the model, and completed video entries in the vault.

`--video-zim` selects one installed archive. `--video-limit` limits new
transcriptions in a run, so you can continue with the same command. Use
`SVALBARD_VIDEO_MODEL_DIR` to point at an already extracted Parakeet v3 int8
model directory. Search hits link to the original video at the passage's
timestamp.

## Your own documents

A document collection puts your own PDFs on a vault and makes every page searchable: manuals, datasheets, guides, by URL or from your disk. You describe the collection in one small file; `svalbard apply` fetches what is missing and indexes it.

### 1. Write the collection file

Create `~/.config/svalbard/recipes/car-manuals.yaml` (the file name is the collection's id):

```yaml
description: Owner and workshop manuals for our vehicles
tags: [vehicles, repair]
documents:
  - title: Volvo 240 Owner's Manual (1990)
    url: https://example.org/manuals/volvo-240-1990.pdf
  - title: HMMWV Operator's Manual
    url: https://www.liberatedmanuals.com/TM-9-2320-280-10.pdf
    filename: hmmwv-operator.pdf          # optional: the name on the vault
    sha256: 2a2f590ff8b0f81b4570191d9b4ef0271e2771da62b3dfb53a8d77971675a1fe   # optional pin
  - title: Trailer manual
    path: ~/Documents/manuals/trailer.pdf
  - path: ~/Documents/manuals/workshop/   # every PDF below, subfolders kept
```

- Each entry is a `url:`, a local file, or a local folder. `title:` is how the document is cited in search results; without it the PDF's own title or the file name is used.
- A relative `path:` starts at the folder of the collection file; `~` is your home folder.
- A file that cannot be used is skipped with a warning that names the file and the reason, for example two documents that would be saved under the same name (`set filename:`).

### 2. Add and apply

```bash
svalbard add car-manuals --vault /Volumes/MyDrive
svalbard plan --vault /Volumes/MyDrive      # new car-manuals: 4 documents
svalbard apply --vault /Volumes/MyDrive
```

The files land in `books/car-manuals/` on the vault, and apply reports each document as it is indexed:

```text
Indexing documents:
  car-manuals/volvo-240-1990.pdf   312 pages
  car-manuals/hmmwv-operator.pdf   421 pages
  car-manuals/trailer.pdf          not searchable: scanned: no text layer, needs OCR
  car-manuals/workshop/brakes.pdf  44 pages; 12 of 56 pages are scanned images without text
```

| The line says | What it means |
|---|---|
| `312 pages` | Every page with text is searchable. |
| `not searchable: scanned: no text layer, needs OCR` | The PDF is pictures of pages. Run it through an OCR tool and apply again. |
| `44 pages; 12 of 56 pages are scanned images without text` | Part of it is searchable. |
| `not searchable: password-protected` | It needs a password to open. Save a copy without one. A PDF that is only locked against printing or editing reads normally. |
| `not searchable: unreadable PDF: ...` | The file is damaged or not a PDF. |
| `skipped: cannot read file: ...` | The file could not be read this time; the next index tries again. |

Documents that are not searchable are listed at every index run until they are fixed or removed. They are still on the vault and open normally.

### 3. Change it later

Edit the file and apply again. Only the difference is fetched, deleted and indexed:

```bash
svalbard plan --vault /Volumes/MyDrive      # update car-manuals: +1 document, -1 document
svalbard apply --vault /Volumes/MyDrive
```

- A document taken out of the file is deleted from the vault. `svalbard remove car-manuals` followed by apply removes the whole collection.
- A local file is copied again when its size changes; a `url:` document when its `sha256:` pin changes. To fetch a changed document from the same URL, give it a new `filename:` or pin it.
- If one document fails (a dead link, or a page that asks you to log in instead of the PDF), apply stops with an error that names its URL. The documents that arrived stay; fix or remove the entry and apply again. `svalbard index` makes what arrived searchable in the meantime.

### On the drive

Search finds document pages next to archive articles, the pages of documents inside archives among them. A hit is one page, titled with the document, the page number and, when the PDF has an outline, the section:

```text
  1. [car-manuals/volvo-240-1990.pdf] Volvo 240 Owner's Manual (1990), p. 112 · Cooling system
     ...»Coolant« »capacity« incl. heater: 9.5 litres. Use only type C...
```

Opening it shows the PDF in your browser at that page. A search lists at most three pages of one document, so one long manual does not push everything else out.

AI tools connected to the drive get the same pages through `search` and `search_read`, with the page number to cite. They can limit a search to one document or to a whole collection (`books/car-manuals`).

A document inside an archive is named after the archive and its path there, `usda-2015_en_2025-04.zim/files/GUIDE04_HomeCan_rev0715.pdf`, and cited by the title the archive gives it ("USDA Guide to Home Canning, Part 4: Vegetables and Vegetable Products, p. 5"). A search limited to the archive (`usda-2015`) covers its documents, `search_read` of the archive lists them, and opening a hit from the search screen shows the PDF from kiwix-serve at its page.

An EPUB under `books/` is indexed as well, in parts of a chapter each ("Fixture Book, ch. 2"). Collection files take PDFs only for now. Browsers do not show EPUBs, so opening one from the search screen hands the file over without a position.

The collection also has its own entry in the drive's menu, under `Library` → `Documents`, with the number of documents beside it. Opening it lists the collection's files in your browser, and so does `./run car-manuals`. The entry is named after the id ("Car Manuals") and described by the `description:`; to name it yourself, add this to the collection file:

```yaml
menu:
  label: Car and trailer manuals
```

### Another computer, a missing folder

- **The vault keeps a copy of the collection file** in `.svalbard/recipes/`. On a computer that does not have your file, plan and apply use that copy and say so. Your own file wins when it exists.
- **Documents from your disk are never taken from another computer.** With the vault's copy, `path:` entries are not read, even if the same path exists there; the installed files stay and are listed as `kept ...: local source, not refreshed from the vault's copy`. Their `url:` documents are fetched as usual.
- **A folder or file that cannot be read keeps its documents.** If a `path:` is missing, on an unplugged disk, or a folder is empty because it has not synced, nothing is deleted; plan lists each document as `kept`. To remove them, take the entry out of the file.

### Personal recipes

The same folder takes any other recipe that does not belong in the public catalog, such as a personal mirror or a source that may not be redistributed: one recipe YAML per file, in the format of `catalog/recipes/`, with a `type` and something to download (`url`, `url_pattern`, `platforms`, `bundle`, `build` or `packages`). Development builds also read the repo's gitignored `local/recipes/`. `svalbard add <id>` and custom presets use them like built-ins, and the vault keeps a copy as it does for a collection. A file is skipped with a warning if its id matches a built-in or an earlier personal recipe, starts with `local:` (reserved for imports), or it has no `type` or nothing to download. A personal recipe may name `companions:` (other recipes that go with it), but one that sets `serves` or `opens`, or names a companion the catalog does not have, is skipped with a warning.

## The wiki

A drive built from a default preset has a wiki: a place for your own notes, next to the reference library. Add it to another vault with `svalbard add silverbullet` and apply.

- **Open it** with **Wiki** in the drive's menu (under Apps), or `./run wiki`. It opens in the browser on `http://localhost:8088`, with a start page and no login. Ctrl+C stops it.
- **The pages are plain Markdown files** in `wiki/` on the drive: page `Projects/Garden plan` is the file `wiki/Projects/Garden plan.md`. They can be read, edited and copied without the wiki running. A page changed on disk shows in an open browser tab, and in the wiki's search, within a second.
- **The AI clients can read and write the pages.** pi, Goose, opencode and Open WebUI get eight tools from the drive: `wiki_list`, `wiki_read`, `wiki_search`, `wiki_create`, `wiki_append`, `wiki_edit`, `wiki_move` and `wiki_delete`. Ask one to "summarise what the vault says about burns into a wiki page", and the page appears. The wiki does not have to be open for this; while it is, the answer carries a link to the page. In Open WebUI the wiki tools are part of **Svalbard vault** and switch on and off with it.
- **A page an AI client deletes is not erased.** It is moved to `.svalbard/state/wiki-trash/` on the drive, under its name and the time. Move the file back into `wiki/` to restore it. Edits, appends and moves are not versioned.
- **Page names**: no `.md`, `/` for folders. A new name cannot contain `@ # | < > $ " * : ?`, start with a dot, or end like a file type (`Version 1.2`); the tools say what to send instead. A page you named yourself keeps its name.
- **Live pages.** A page can compute what it shows: a list of the pages in a folder, a count, the open tasks. The page `Help/Live pages` in the wiki shows how, with working examples, and the AI clients can write such pages too. If you would rather they wrote plain text only, switch off **Agents may write live pages** (`silverbullet.live_pages`): the tools then save `${` as `\${`, which is shown and not run, and leave `Library/` alone.
- **What that means.** A live page is a small program that runs in your browser when you open it. An AI client that was fed misleading text from the library could write one that changes or erases pages. It cannot reach your computer's files, and requests from the wiki's page to any other address are blocked.
- **The wiki's page talks to the wiki only.** An image or script from another address in a page is not loaded.
- **Settings**, under Wiki in the Settings screen or with `./run settings`: `silverbullet.open_browser` (on), `silverbullet.fs_watch` (`auto`; set `poll` if pages changed on the stick do not show up in the open wiki) and `silverbullet.live_pages` (on).
- **The browser keeps nothing.** When you close the tab, no copy of your notes stays in that browser, so the wiki is safe to open on a borrowed computer. It indexes the pages again each time it is opened, which takes about a second for a few hundred pages.
- **Serve everything starts the wiki too, on this computer only**, whatever address the other services use: the wiki has no login. The files in `wiki/` are still part of the drive that Files shares read-only.

The wiki is [SilverBullet](https://silverbullet.md) 3.0.1. It keeps nothing on the drive but the pages: its index and settings are rebuilt in a temporary folder on the computer at each start and removed when it stops.

## Open WebUI attachments and workspace

Attach a small text-bearing PDF to a chat and ask about a page. Open WebUI processes it locally and includes the physical page numbers in the extracted text. The launch sets a text budget for the model's context size. Use a [document collection](#your-own-documents) for long documents that you want to search a page at a time.

With **File tools** enabled and a JS library installed, ask the assistant to pack a workspace page as offline HTML. It can return a link to `<name>.packed.html`, which opens from the workspace or as a standalone file.

## Online search

Web search is off by default. Enable **Web search** under **Local AI** in the drive's Settings screen and launch your client again. Open WebUI shows the provider as a separate tool connection, so you can switch it off for a chat and keep the vault tools.

```sh
./run settings ai.web_search true
./run web-search "Go release notes"
```

Set **SearXNG URL** to use a server with JSON search enabled. With that setting empty, Svalbard uses Tavily Basic when the launch environment includes `TAVILY_API_KEY`. Otherwise it uses DuckDuckGo's public HTML search, which may refuse automated requests. [SearXNG JSON search](https://docs.searxng.org/dev/search_api.html) · [Tavily Search API](https://docs.tavily.com/documentation/api-reference/endpoint/search)

Set the Tavily key in the host environment before starting the drive launcher. If you keep the key in the `secret` store, run `secret exec TAVILY_API_KEY -- ./run` and open your client from the menu. The drive settings store the web search toggle and the SearXNG URL.

## Builder Scripts

Some recipes build their artifacts from source rather than downloading prebuilt outputs (e.g. ZIM scraping, geodata processing). These steps are implemented as Python scripts under `catalog/recipes/builders/` and run inside the `svalbard-tools` container — the host CLI invokes them through Docker on demand.

You only need Docker and the `svalbard-tools` image when working with build recipes; standard download-based provisioning has no Python or Docker dependency.

`makeityourself` (family `content-archive`) archives the 900+ links in the Make It Yourself PDF. Printables models come from the Printables GraphQL API, Thingiverse things from the Thingiverse API when `THINGIVERSE_TOKEN` is set, YouTube links as WebM video via `yt-dlp`, and links that fail live from the Wayback Machine. A project's chapter pages on the same site (a guide's steps, a Hackaday project's instructions, files and logs, the Markdown docs a GitHub README links) are added as sections of its page, and projects with more than three files offer them as one zip, which the bundled `7z` opens. The GitHub repositories a project is, or links to (up to three), are packed as zips with their READMEs added as sections: a repository under 25 MB whole, a larger one as its docs, design files, PCBs and firmware up to 50 MB, with the rest listed in `OMITTED.txt`. Set `GITHUB_TOKEN` for this, since the GitHub API allows 60 requests an hour without one. Up to two build guides a project links on other sites are added as sections too, with their chapters and files: project pages on Adafruit Learn, Instructables, Hackaday, Printables, Thingiverse and Hackster, and links whose text names a guide, instructions or plans. GitHub wikis are included with a repository's docs. The recipe's `max_files_mb`, `video_height`, `max_video_minutes` and `video_embeds` settings bound its size.
