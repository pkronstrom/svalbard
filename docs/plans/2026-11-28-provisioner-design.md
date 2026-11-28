# The provisioner: design

The configurator page that `svalbard launch` serves becomes the provisioner, "The Assembly
Room", as the owner's guide describes it. This revises
[the web configurator design](2026-11-28-web-configurator-design.md). Its engine
boundaries stay: the page changes vaults only through `commands`, under the per-vault
change lock, with the loopback security it already has.

## Authority

Two documents from the owner set the interaction and look:

- *Svalbard provisioner guide* (SVB VOL. II, 31 pages): architecture and journeys, plates
  01–21 with "Implement" and "Pass when" lines, reference renders, edition artwork,
  acceptance and handoff.
- *Provisioner cover addendum* (3 pages): the cover is the welcome page.

Both sit on the earlier *design specification* (SVB-DES-01) and *interior specification*
(SVB-DES-02): paper `#F7F7F2`, ink `#171B1C`, deep teal `#35585E`, glacier `#B9C9C6`, ochre
`#A18A64`; the editorial serif (EB Garamond) for headings, IBM Plex Mono for metadata and
labels; square controls, 1 px and double hairline rules; no cards, shadows, paper ageing
or repeated illustrations. Where this document and the guide differ, this document records
why.

## Journeys

```text
Cover ─┬─ Create a new vault ─ Target (or later) ─ Edition ─┬─ Review ─ Build ─ Ready
       │                                                    └─ Customize: Recipes ─┘
       ├─ Open existing vault ─ Overview ─┬─ Recipes / Updates / Custom content ─┐
       │                                  └─ Configuration                       │
       │                                     Review changes ─ Synchronize ─ Ready ┘
       └─ Resume draft ─ the stage the draft was at
```

- **New standard vault:** create, a target (it may be chosen later), an edition, review,
  build, the ready check. The standard path skips customization.
- **Customized vault:** an edition, then the Recipes register, then review.
- **Existing vault:** open, overview, stage recipe changes and updates, review,
  synchronize.

## One shell

A dark teal spine (52 px) holds the emblem, Home and the running jobs count. Beside it
an index column (240 px) holds the current vault's identity (label, edition, size), its
navigation (Overview, Recipes, Custom content, Updates, Configuration) and, at its foot,
the target and the draft size. The main panel flexes. A footer bar under the main panel
says what is written ("Draft · no changes written", "3 changes staged") and holds the
screen's one primary action, always bottom right.

The cover is the same shell without the index column: the masthead, two actions, recent
vaults and detected storage, and the field-kit engraving on the right. Entering a vault
swaps the masthead for the compact identity. Navigation is labelled words, not bare
Roman numerals.

Below 1024 px the index column becomes a drawer behind a button in a top bar. The footer
bar with its action stays fixed. Below 768 px the cover stacks its actions first and
hides the engraving.

Routes live in the URL hash (`#/`, `#/new/target`, `#/d/<draft>/overview`, …), so reload
and Back return to the same screen and draft.

## Drafts: the only state the page edits

A **draft** is a staged change to one vault, kept on this computer, not on the drive:

- `id`, `rev` (bumped on every change; a stale rev is refused)
- `root` — the vault directory; empty for a new vault whose target is chosen later
- `new` — no vault exists at `root` yet
- `base` — the vault's desired items when the draft began, for conflict detection
- `explicit`, `auto`, `missing` — the selection, kept apart as the presets contract requires
- `updates` — installed items to acquire again at synchronize
- `platforms`, `region`, `preset`, `label`
- `identity` — for a vault, its directory's device and inode; for a new target, the
  filesystem id of the nearest existing directory. Checked before every write.
- `stage` — the screen a new draft was last on, for Resume

Drafts are stored as one JSON file each under the user's config directory
(`<UserConfigDir>/svalbard/drafts/`), written atomically on every change, and loaded
when the server starts. Recent vaults (root, label, last opened) are kept beside them.

**Nothing on the drive changes while staging.** The page has no Save. The vault is
written only by **Synchronize** (Create, for a new vault), after Review:

1. Check the draft's rev against the reviewed one and the target's identity.
2. Take the vault's change lock.
3. For a new vault, initialize it. For an existing one, write desired items, refusing if
   they changed since `base` (the page offers "Keep both", the existing rebase).
4. Apply, then acquire the staged updates again, then run the configured indexing, all
   under the one lock.
5. Flush writes, then run the ready check.

A change made in the terminal meanwhile meets the draft as a conflict at step 3, never
silently. A terminal `svalbard apply` does not see the page's staged changes; that is the
point of staging.

Per-item state is derived from the draft plus the vault's realized entries:

| State | Meaning |
|---|---|
| Installed | on the drive and still selected |
| Add | selected, not on the drive |
| Auto | selected because a selected item needs it (shown with what needs it) |
| Remove | on the drive, no longer selected |
| Update | installed, its recipe changed, staged for update |
| Update available | installed, its recipe changed, not staged |

## Editions

Presets gain a `label:` (the convention recipes already use for display names). Labels by
designed-for size: 2 GB Essentials, 4 GB Companion, 8 GB Explorer, 16 GB Pathfinder,
32 GB Expedition, 64 GB Pioneer, 128 GB Scholar, 256 GB Polymath, 512 GB Custodian,
1 TB Archivist, 2 TB Repository. The Finland presets
already extend the same-size default; the edition screen shows the default editions with
an **Add Finnish material** choice that picks `finland-<size>`. Designed-for capacity and
the resolved installed estimate are shown apart, and editions that do not fit the target
say so.

Each edition resolves to about 75–80% of its designed-for size, leaving room for the
search index and the owner's own files. How the Finnish layer is presented is separate work.

## Ready, and prepare for removal

There is no integrity checker yet, so "ready" means exactly: a fresh plan shows nothing to
download or remove, the staged updates are installed, and the search index is built
unless the vault's strategy is `none`. The completion screen names these checks and says
"Archive ready" only when all pass; otherwise it lists what did not. Writes are flushed
(`sync`). On macOS, **Eject** runs `diskutil eject` for a vault under `/Volumes`; if the
drive is busy it says so. Elsewhere the screen says how to eject.

## Steps

1. **Shell and core flows** on the current engine: everything above. Custom content
   lists local imports and adds one local file through an explicit dialog, as today.
   Configuration holds platforms and the search index.
2. **Custom content:** the source directory and forms for folders, ZIM archives,
   remote files and git repositories, captured to the host cache without a drive and
   staged like recipes; website capture and YouTube after their own design.
3. **Updates and maintenance:** versions, pins, size deltas; integrity check, repair plan,
   build history and manifest export; changing a vault's edition with an impact preview.
   The Maintenance navigation entry appears only then.
4. **Recipe variants,** if wanted: they change the recipe format.

Each step gets its own implementation plan when it is reached.

## Out of scope for step 1, reported as blockers

Peak temporary space beyond the plan's build figures; integrity verification; pins;
variants; every custom source except one local file; edition change on an existing
vault; cloning to another target.

## Verification

- Go: tests first for drafts, the store, targets, synchronize, the ready check, eject,
  presets' labels and the API.
- Browser: every step-1 plate at 1440×900, 1280×720 and 768 px, with a PASS / FAIL /
  BLOCKED / N/A table, screenshots and evidence, as the guide's handoff asks.
- Flows on scratch clones of the shared test vault: standard build with a deferred
  target, customized build, existing vault add/remove/update, resume a draft after a
  server restart, reconnect to a running job, interrupted build, target replaced before
  write, insufficient space.
