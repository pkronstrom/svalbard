# Recipe relationships checkpoint

Status: stage 3 built and verified 2026-11-28 on branch `recipe-relationships-stage3`. Not yet merged.

Recipes can name companions (tools that go with data) and apps that open datasets. The host shows them as suggestions and menu notes; the drive opens data in its tool and the front page shows relations on the item page.

## Contracts to keep

- **`{item_url}`** is the item's absolute URL, escaped as a query value. It is valid only in query position of a launch path.
- **`{origin}`** is filled by the drive, never by the host: `apps.LaunchURL` in the runtime and `appAddress` in `frontpage.js`.
- **One app server, one origin, per app.** Every dataset of an app opens on that server.
- **App and maps servers are confined.** GET and HEAD only; Host must be `localhost` or `127.0.0.1` with the server's port; paths with dot segments are refused; files are read through `os.Root`.
- **Launch paths are checked as app-relative paths.** A `..` segment is refused; URLs carried inside the query are not inspected, because the handler confines every request.
- **npm, npx, node, zimit, warc2zim and browsertrix-crawler always run in containers**, never from the host `PATH`. They are routed to the `-node` and `-browser` tools images.
- **Relations reach the drive only through `recipes.json` and `actions.json`.** The drive reads no recipe files.
- **The editor's `npm ci` runs with `--ignore-scripts`**, since the vault is mounted read-write in the build container. Native binaries come from optional dependencies in the lockfile.

## Release notes

- `zimit` and `warc2zim` no longer run from the host `PATH`; they run in the tools container.
- The tools images are pinned to the release version (0.9.0, with `-browser` and `-node`); the release workflow publishes them under that tag.
