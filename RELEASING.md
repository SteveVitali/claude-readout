# Releasing claude-readout

Releases are built by [GoReleaser](https://goreleaser.com/) from a tag. A tag is
the *only* thing that can trigger one: `.github/workflows/release.yml` has no
`workflow_dispatch`, no schedule and no branch trigger, deliberately.

## Versioning

Semver. The version is **not** stored in a file — GoReleaser injects it from the
tag via `-X main.version=…`, alongside the commit and the commit date, and
`claude-readout version` prints all three. There is nothing to bump by hand.

## Before the first release

These are one-time and none of them is done by the build:

- [ ] **Make the repository public.** `brew install` and
      `curl … | sh` both need public release assets, and the raw-URL install
      one-liner in the README needs a public `install.sh`.
- [ ] **Create the `HOMEBREW_TAP_TOKEN` secret.** A PAT with `contents: write`
      on `SteveVitali/homebrew-tap` and nothing else. The default `GITHUB_TOKEN`
      cannot write to another repository, so without this the `brews:` step
      fails at the end of an otherwise successful release.
- [ ] **Set the repository description and topics** — the exact text is below.
- [ ] **Drop the "not tagged yet" note** from the README's Install section.

### Description and topics

The name is deliberately distinctive rather than keyword-rich, so discovery is
carried by these two fields (SPEC §3). Set them verbatim:

> Terminal-aware status line for Claude Code. Detects your font's real glyph
> coverage and your terminal's real background, then renders correctly on both
> — Nerd Font optional. Context, cost, rate limits, git. ~2ms, single binary.

Topics: `claude-code`, `claude-code-statusline`, `statusline`, `cli`,
`terminal`, `developer-tools`, `go`

## Release checklist

1. **Green everywhere.** `go test ./...`, `go vet ./...`, `gofmt -l .` clean
   locally, and CI green on all three runners for the commit you are about to
   tag.

2. **Rehearse the whole release, locally:**

   ```bash
   scripts/release-check.sh          # or --skip-build to reuse an existing dist/
   ```

   That runs `goreleaser release --snapshot --clean` — all six targets, every
   package manifest rendered into `dist/`, nothing published — and then asserts
   what the real release depends on: the six archives exist, the checksums cover
   them, the built binaries run and report their version, the Homebrew formula
   and the Scoop/winget manifests render, and `install.sh` can install the
   artefacts this very build produced, served from a local directory. CI runs
   the same script on every pull request, so this should not be the first time
   it has passed.

3. **Finish the changelog.** Give the top section its version and date. The
   GitHub release notes are generated separately from commit subjects
   (`docs:`, `test:`, `chore:`, `ci:` and merges are filtered out), so
   `CHANGELOG.md` is the human account, not a duplicate of them.

4. **Tag and push:**

   ```bash
   git tag -a vX.Y.Z -m "vX.Y.Z"
   git push origin main
   git push origin vX.Y.Z
   ```

5. **Watch the release workflow.** It re-runs `go test -race ./...` against the
   tagged tree before it builds anything — the release is only worth making if
   the thing being released passes — then runs `goreleaser release --clean`,
   which:

   - uploads six archives (`tar.gz` for macOS/Linux, `zip` for Windows) plus
     `checksums.txt` to the GitHub release;
   - commits `Formula/claude-readout.rb` to `SteveVitali/homebrew-tap`, with the
     real per-platform URLs and digests filled in;
   - renders the Scoop and winget manifests into the build, and uploads
     neither (see *Windows package managers* below).

   If only the Homebrew step fails, the release itself is already public: do not
   re-tag. A `401 Bad credentials` there means `HOMEBREW_TAP_TOKEN` has expired.
   Replace the secret for next time, and finish this release by hand: in
   `Formula/claude-readout.rb` in the tap, change the version, the four URLs and
   the four digests (from the release's `checksums.txt`), and push.

6. **Refresh the in-repo formula.** `Formula/claude-readout.rb` in *this* repo
   is a readable copy, and until the first release its digests are the literal
   string `PENDING_RELEASE`. After the release, copy the `version`, `url` and
   `sha256` values GoReleaser wrote to the tap into it and commit. The
   authoritative formula is the one in the tap;
   `scripts/release-check.sh` asserts that everything *else* in the in-repo copy
   still matches what GoReleaser generates.

7. **Verify the install paths for real:**

   ```bash
   brew install SteveVitali/tap/claude-readout && claude-readout version
   curl -fsSL https://raw.githubusercontent.com/SteveVitali/claude-readout/main/install.sh | sh -s -- --dry-run
   go install github.com/SteveVitali/claude-readout/cmd/claude-readout@latest
   ```

## The tap

`SteveVitali/homebrew-tap` already contains `claude-hibernate.rb`, which
installs from a *source tarball*. This formula installs *prebuilt binaries*, so
it carries per-platform `url`/`sha256` blocks instead. The two styles coexist in
one tap without any trouble, and the release flow only ever **adds**
`claude-readout.rb` — it never touches the existing formula.

### Why `brews:` and not `homebrew_casks:`

`brews:` is deprecated in favour of `homebrew_casks:`. Staying on it is a
deliberate, temporary exception, and it is safe for now because GoReleaser
only removes deprecated options on a major version:

- **Casks are macOS-only in practice**, and this ships `linux/amd64` and
  `linux/arm64`. A binary formula installs on Linuxbrew; a cask does not.
- **Casks quarantine unsigned binaries**, so a cask would need an `xattr -dr`
  post-install hook. These binaries are unsigned by design — a paid developer
  account is not on the critical path for a status line.
- **The tap's layout is `Formula/`**, alongside `claude-hibernate.rb`. Casks
  live in `Casks/`.

Revisit before GoReleaser v3.

## Windows package managers

Both the Scoop and the winget manifests are **rendered on every release run and
published on none of them** (`skip_upload: true`). Rendering them means a
template error fails the release rehearsal rather than a real release;
not publishing them means the release does not depend on destinations that do
not exist yet.

To turn one on: create the destination (`SteveVitali/scoop-bucket`, or a fork of
`microsoft/winget-pkgs`), add its `token:` under `repository:`, and change
`skip_upload` to `auto`. Then update the README, which currently says both are
unpublished.

## Install channels

| Channel | Tracks | Updated by |
|---|---|---|
| Homebrew (`SteveVitali/tap`) | the latest non-prerelease tag | GoReleaser, automatically |
| `install.sh` (curl) | the latest release by default, `--version` for a specific tag | nothing — it reads the GitHub releases API at install time |
| `go install …@latest` | the latest tag | nothing |
| Scoop / winget | — | not published |

`install.sh` verifies the downloaded archive against `checksums.txt` before it
writes anything, and refuses to install if the digest does not match or the
archive is not listed. It installs to `~/.local/bin` by default and does not
patch `settings.json` itself — it ends by telling the user to run
`claude-readout init`, which is the command that asks.

## Prereleases

A tag like `v0.2.0-rc.1` is detected as a prerelease (`prerelease: auto`) and
the formula upload is skipped (`skip_upload: auto`), so the tap keeps pointing
at the last stable release. Everything else — archives, checksums, the GitHub
release — happens normally.
