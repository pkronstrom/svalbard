# FreeSewing pattern editor builder

Builds the [FreeSewing](https://freesewing.eu) pattern editor as an offline
app for the `freesewing-editor` recipe. The recipe copies this folder into its
build workdir and runs two steps in Svalbard's `-node` tools container:

```sh
npm ci --prefix <this folder> --no-audit --no-fund --ignore-scripts
node <this folder>/build.mjs <outdir>
```

`<outdir>` (the vault's `apps/freesewing-editor/`) receives:

| File | What it is |
|---|---|
| `index.html` | Page shell |
| `main.js` | `@freesewing/react`'s `Editor` with every design, bundled by esbuild |
| `export-worker.js` | The PDF export worker, loaded from next to `main.js` |
| `main.css` | Tailwind 4 and daisyUI 5 built from FreeSewing's own theme CSS |

The editor runs with `enableBackend: false`, so there is no account, and
measurements are typed by hand.

## What differs from upstream

- **Undeclared imports.** `@freesewing/react` imports `@freesewing/collection`,
  config, utils, i18n, the i18n, svgattr, theme, timing and transform plugins,
  and `react-markdown` without declaring them, so `package.json` lists them.
- **Pins that work around broken releases.** The `@uiw/codemirror-themes-all`
  override holds 4.25.12, because 4.25.13 depends on an unpublished theme.
  `he` stays at 1.2.0, because 2.0 has no default export.
- **Docusaurus stand-ins.** `src/shims/` replaces `@docusaurus/theme-common`
  (`useColorMode` follows the system colour scheme) and `@theme/Admonition`.
- **Line drawings, no photos.** The design picker shows example photos from
  `cdn.freesewing.eu/design/*.webp` unless its "Show Line Drawings" toggle is
  on. `build.mjs` has an esbuild `onLoad` plugin that rewrites
  `components/Collection/index.mjs` as it is bundled: every design card renders
  its bundled line drawing, and the photo toggle is removed. There is no
  `preload` or `config` setting for this; the toggle is the `ld` key in the
  picker's URL hash. Each rewrite must match exactly, so a new
  `@freesewing/react` that changes that file fails the build until the plugin
  is updated.
- **Theme CSS.** `css/` holds `sites/org/src/css/*.css` from FreeSewing commit
  `3d290d25d0b6a65852dd31aec125c97bc8ca6e2c` (tag `v4.10.2`), MIT licensed,
  each with a header naming that commit. Only the `@source` lines in
  `custom.css` changed, to point into this folder's `node_modules`.

## Updating the pins

1. Change the versions in `package.json`. Keep every `@freesewing/*` package
   at the same version as `@freesewing/react`, whose `peerDependencies` names
   the matching `@freesewing/bonny`.
2. Regenerate the lockfile inside the node tools container, so it is resolved
   by the npm that runs the build:

   ```sh
   docker run --rm -v "$PWD":/w -w /w ghcr.io/pkronstrom/svalbard-tools:<version>-node \
     npm install --package-lock-only --no-audit --no-fund
   ```

   Check that it still lists the linux musl packages for x64 and arm64 of
   `@esbuild/*`, `@tailwindcss/oxide-*` and `lightningcss-*`: the container
   is Alpine.
3. Copy `sites/org/src/css/*.css` from the FreeSewing tag that matches the new
   version, keep the headers, and update the commit in them and here.
4. Build (`npm ci && node build.mjs dist`), open `dist/index.html` through a
   local web server, and check: the picker shows line drawings, a design
   drafts from typed measurements, PDF export downloads, and the browser makes
   no request beyond the page's own origin.
5. Delete `node_modules/` and `dist/` (the host CLI embeds this folder, and
   its tests refuse files git does not track), and update `size_gb` in
   `catalog/recipes/tools/freesewing-editor.yaml`.
