# Catalogue entry kinds: data-driven actions

Size: L. It changes the inventory contract between drive-runtime and the web UI.
Nothing stored on a drive changes shape; every field is derived from `actions.json`
and `recipes.json` when the dashboard starts.

## Problem

A usability audit of a full drive (finland-field-256, 187 entries) found that
the web UI decides what an entry is and what you can do with it from
hard-coded tables keyed on icons and ids: `formats`, `itemTypes`,
`startLabels`, `readerKinds`, `item.id === "share-files"` and
`item.command === "./run settings"`. The drive's own data already says this
through the recipe `type`, the menu `group`, `subheader` and `order`, and the
builtin action. Because the UI guesses:

- model rows read TOOL and Open WebUI reads MODEL;
- MML map sheets (menu group `maps`) is filed under Instruments because its
  action is `apps`;
- Intelligence is sorted alphabetically, so skills interleave with models and
  the clients you can run sit in the middle;
- the 20 JS packages are one flat list, and the two datasets sit among them;
- every Local AI terminal entry runs bare `./run`, because the command only
  carries a menu alias and agent and chat items have none.

Content bugs found alongside:

- skill and library documents render their YAML front matter as a heading;
- skills have no description; p5's npm description is a Markdown badge;
- the dataset view lists FTS5 shadow tables (`*_fts_config`, `_data`, …);
- Fimea is listed twice: the viewer menu entry and the raw `data/fimea.sqlite`.

## Contract

Each inventory entry gains fields the UI renders without interpretation:

| Field | Source | Example |
|---|---|---|
| `format` | builtin action, then recipe type, then file extension | ZIM, PDF, APP, MAP, CLI, MODEL, SERVICE, LIB, SKILL, SQLITE |
| `subheader` | menu `subheader`; a library's pack; "Skills"; "Data" | "AI Clients", "js-core" |
| `actions` | builtin action and its args | see below |
| `view` | what the page body shows | `reader`, `ebook`, `dataset`, `preferences` |

`actions` is an ordered list; the first is primary.

- `{kind:"serve", label, service, model?}` starts a dashboard service. The
  labels come from the action: "Open", "Start Open WebUI", "Share drive",
  "Start service", "Chat in browser".
- `{kind:"terminal", label, command, mode?}` runs in the embedded terminal:
  `./run opencode`, `./run qwen-4b`, `./run settings`; mode `sb` for the
  activated shell.
- `{kind:"download", label}` downloads the entry's original file.

`./run <name>` resolves a menu item by alias, then by id, so every menu entry
has a command that opens it directly.

The UI keeps one presentation table: which menu groups each atlas collection
shows (Reading room = `library`, Atlas = `maps`, Instruments = `apps`,
Intelligence = `local-ai` + `skills`, Libraries = `libraries`, Tools =
`tools` + `datasets`, Settings = `settings`). It is keyed by the group id from
the data, not by icon. A group no collection names still becomes its own
collection.

Within a collection, rows group under their `subheader` in menu order, so a
recipe's `menu.order` decides placement. Open WebUI moves to order 40 in the
host menu so "AI Clients" leads Intelligence, followed by "Chat Models", then
"Skills".

## Steps

1. drive-runtime `config`: `FindItemByAlias` falls back to the item id.
   inventory: `terminalEntry` uses the alias or the id.
2. drive-runtime inventory: `format`, `actions` and `view` per entry; models
   get a "Chat in browser" serve action on the Open WebUI service; datasets
   whose recipe already has a menu entry merge into it as a download and table
   view.
3. drive-runtime sources: skill descriptions from SKILL.md front matter;
   library descriptions from the doc front matter when present; libraries
   subheaded by pack, with version and licence in `note`.
4. drive-runtime query: leave FTS5 shadow tables out of table listings.
5. host-cli: Open WebUI menu order 40.
6. Web UI: render `format`, `actions` and `view` from the data; drop the
   icon-keyed tables; group a collection's rows by subheader; strip front
   matter before rendering Markdown; accession column shows the note for
   sources.
7. Verify on the shared test vault and the live drive's inventory, at 1440 and
   390 px.

## Out of scope

Moving sharing services out of the catalogue and per-pack library bundles at
install time. Both are recorded as inbox follow-ups if still wanted.
