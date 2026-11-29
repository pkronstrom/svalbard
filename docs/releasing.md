# Releasing

A release is a git tag `vX.Y.Z` on `main` with a GitHub release. Publishing the release runs two
workflows:

- **Release binaries** (`.github/workflows/release-binaries.yaml`) builds the host CLI for macOS
  and Linux, arm64 and x86_64, with the drive runtime for all four platforms embedded
  (`scripts/build-release.sh`). It attaches `svalbard_<version>_<platform>.tar.gz` and
  `SHA256SUMS` to the release.
- **Publish svalbard-tools image** (`.github/workflows/publish-tools-image.yaml`) pushes
  `ghcr.io/pkronstrom/svalbard-tools:<version>` and its `-browser` and `-node` variants. Every
  push to `main` that touches `Dockerfile` or `build-tools/` also refreshes `:latest`.

## Versions

- **Minor** (`0.11.0`): new user-visible behavior, new recipes, or changed defaults. This is the
  usual release.
- **Patch** (`0.11.1`): fixes only, with no change a user has to learn.
- **Tools image:** the host uses the image pinned in `ToolsImageVersion`
  (`host/cli/internal/builder/builder.go`), not `:latest`. Bump it to the release's version only
  when a build needs something the pinned image lacks: a new tool, or a fixed one. Otherwise the
  pin stays, and the release's own image tag goes unused. Make the bump in the release commit,
  because the release publishes the image it names.

## Checklist

1. **Verify** on the branch: `make verify`, then the end-to-end suites (`e2e/README.md`):
   `cd e2e && npm ci && npx playwright test`. Both suites must pass, with no new `fixme`.
2. **Merge** the branch into `main` and push.
3. **Release notes:** write them for the person using a vault, not for developers. Group them under
   a few headings by what changed for them, then end with **Install on an existing vault**: the
   host CLI version to use and any one-time step. Leave out internal refactors unless a user can
   see their effect. Keep Aven references out.
4. **Publish:** `gh release create vX.Y.Z --target main --title "vX.Y.Z — <theme>" --notes-file
   <notes>`. Watch both workflows: `gh run list --limit 4`.
5. **Check** that the release lists four archives and `SHA256SUMS`, that one archive's
   `svalbard --version` prints `svalbard X.Y.Z`, and that the image tag exists if the pin moved.

To rebuild an older release's archives, run the Release binaries workflow by hand with its tag.
`build-release.sh` builds both the current layout and the older `host-cli/` one.
