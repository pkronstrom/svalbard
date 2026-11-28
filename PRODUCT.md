# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Stack

Plain HTML, CSS and JavaScript with no framework or build step, embedded in the Go binaries and served from loopback. This holds for both web surfaces: the drive's atlas (`host-cli/internal/weblauncher/ui/`, served by `drive-runtime`) and the host configurator (`host-cli/internal/configurator/ui/`, served by `svalbard launch`).

## Users

- **Drive owners.** People who build drives for themselves, family or friends while online. They install the host CLI, know roughly what they want, and do not know all 300 recipes.
- **People who never use a terminal.** Someone sets the configurator up for them, or will hand them a way to open it. They pick a preset, adjust a little and press Create. Copy and defaults must carry them without help.
- **Drive readers.** Anyone who plugs in a finished drive, offline, and uses the atlas to read, search, navigate maps and ask the local model.

## Product Purpose

Svalbard puts an offline library, atlas and local AI assistant on one USB drive: encyclopaedias, medical and repair references, survival manuals, maps, textbooks, programming docs, tools and a local model that searches all of it. The drive is built while online; afterwards everything works without a connection on a Mac or Linux computer.

The configurator's job is choosing what goes on a drive: browsing the catalog, reading what each item is, and seeing how much space it takes, then creating the drive and keeping it current. Discovery is where it must be better than the terminal UI.

## Positioning

Every item comes from a recipe that says where to get something, how to build it and how to check it, and a drive's saved selection is the authority for what it holds. The drive runs entirely from the stick, with readers, maps and models started on demand, and the assistant cites the pages it found on the drive.

## Operating Context

- Building and updating happen on the owner's computer, online, through `svalbard` (CLI, TUI or the configurator). Downloads can take hours.
- Reading happens anywhere, offline, from the drive: `Svalbard.app` or `./run` opens the atlas in the browser.
- Drives are sized by presets (2 GB to 2 TB, default and Finland variants) and extended with specialization packs and the owner's own PDFs and EPUBs.

## Capabilities and Constraints

- Catalog: over 300 recipes across reference archives, maps, local models, apps, tools, datasets, libraries and skills, plus the owner's own documents.
- The saved `desired.items` is authoritative; preset names are provenance. Explicit and automatic (dependency) selections stay distinct while editing.
- One change at a time per drive; a second window reports the drive busy.
- Mac and Linux only. Windows is out of scope.
- English only for now; copy should be translatable later.
- Undecided: a double-clickable host app for people who never use a terminal. Today the configurator starts with `svalbard launch`.

## Brand Commitments

- Name: Svalbard. Alpha software (v0.8.0); presets and curation still change.
- The drive's atlas has an established identity: an editorial field-atlas world with engraved plates, a survey mark and topographic maps (`host-cli/internal/weblauncher/ui/`, `docs/images/atlas-cover.webp`).

## Evidence on Hand

- Screenshots of the atlas: `docs/images/atlas-cover.webp`, `docs/images/atlas-search.webp`, `docs/images/atlas-reader.webp`, `docs/images/atlas-map.webp`.
- Recipe descriptions, preview summaries, licenses, tags and optional preview images in `catalog/recipes/`.
- No user testimonials, usage numbers or benchmarks exist; do not invent them.

## Product Principles

1. Opinionated defaults first: a good drive should take a preset and one click; customization is there when wanted.
2. Say what things are and what they cost: every item explains itself and its size before it is chosen.
3. Offline is the point: nothing on the drive may depend on a network once it is built.
4. The saved selection is the truth; nothing is overwritten silently.
5. Clear, easy operation over cleverness.
