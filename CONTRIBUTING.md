# Contributing

## Development setup

Go 1.23 or later, and nothing else. There is no code generation step, no
`make`, and no vendored toolchain.

```bash
git clone https://github.com/SteveVitali/claude-readout.git
cd claude-readout
go build ./cmd/claude-readout
```

Optional, for the parts of CI that are not Go:
[`shellcheck`](https://www.shellcheck.net/) (lints `install.sh` and
`scripts/`),
[`goreleaser`](https://goreleaser.com/) (the release rehearsal) and
[`vhs`](https://github.com/charmbracelet/vhs) (re-records `docs/demo.gif`).

## Running checks

```bash
go test ./...        # everything, including the 112-case byte-identity corpus
go vet ./...
gofmt -l .           # must print nothing
```

Narrower runs while you work:

```bash
go test ./internal/render                       # the golden corpus + width sweep
go test -run TestRenderP99 -v ./internal/render # the p99 < 10 ms budget gate
go test ./internal/caps                         # capability detection, F1 and F2
go test ./internal/distcheck                    # the release artefacts agree
go test ./internal/docscheck                    # the docs match the program
go test -race ./...                             # what CI runs
```

CI runs the suite on `ubuntu-latest`, `macos-latest` and `windows-latest`. All
three are blocking. A matrix entry that cannot fail the build proves nothing,
and Windows — where the Git Bash path trap, the per-OS font resolution and the
`custom` segment's process group all live — is the last platform that should be
granted advisory status.

## Architecture

Read [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) first. It is the authoritative design
document: the capability ladders, the fitter, the design system, and the
reasoning behind each. [docs/CAPABILITIES.md](docs/CAPABILITIES.md) is the
user-facing half of the same material.

The pipeline is a chain of pure stages, which is what makes golden testing
tractable — only the painter knows about ANSI:

```
stdin JSON ─┐
env + caps  ├─> Model ─> Segment build ─> Fitter ─> Painter ─> stdout
config      ┘
git (cached)
```

The packages, in the order the line flows through them:

| Package | Job |
|---|---|
| `internal/schema` | Claude Code's stdin payload; tolerant decoding — every field optional |
| `internal/config` | TOML load, merge, validate, defaults; the whole precedence chain |
| `internal/caps` | the four capability axes: background, colour depth, font/`cmap`/tier, width |
| `internal/segment` | segment builders + the `kind` registry; the glyph sets per tier |
| `internal/layout` | zones, groups, ranks, and the fitter: what shortens, what goes, in what order |
| `internal/textwidth` | printed width in terminal columns — one rune is not always one column |
| `internal/paint` | colour models, quantisation, ANSI emission — the only stage that knows about escapes |
| `internal/theme` | the palettes |
| `internal/git`, `internal/claudeconf` | external readers, behind `internal/cache` |
| `internal/doctor`, `internal/setup`, `internal/preview` | the commands that are not `render` |

### Ground rules

- **Byte-identity is permanent.** `testdata/golden/` holds 112 cases frozen
  from the verified Python reference. Every one must still reproduce its
  `stdout` byte-for-byte under `preset = "classic"`, which is the promise that
  anyone can have that line back. The default line must equal it too wherever
  everything fits; the two differ only in what gives when it does not. A change
  that alters rendering has to show the change is unreachable under both — or it
  is a regression, not a feature.
- **The effort level is never hidden, and nothing blinks.** Under the default
  fitter, effort is on the line at every width from 40 to 250, and no segment
  visible at one width is hidden at a greater one.
- **Never wrap, never fail loudly.** Printed width stays inside the budget at
  every width from 40 to 250, output never contains a newline, `render` is
  wrapped in a top-level recover, and the exit status is zero even on garbage
  input.
- **The hot path has a budget: p99 under 10 ms**, gated by name in CI.
- **No network access in the shipped binary. Ever.** No telemetry, no analytics,
  no update check. A test walks the whole dependency graph and fails if any
  package in it is a network client.
- **The dependency budget is closed**: `spf13/cobra` and `pelletier/go-toml/v2`,
  plus `bubbletea` and `lipgloss` behind the `tui` build tag if that ever
  lands. Adding anything else needs a conversation first. The `ioctl` rung uses
  stdlib `syscall` behind per-OS build tags rather than `golang.org/x/sys`.
- **Config is additive and back-compatible.** Keys, environment variable names,
  cache paths and TOML wire names are stable once introduced; a new key is
  optional, and an existing file means what it meant. Changing what the default
  line looks like needs a minor version, a changelog entry and a preset that
  restores the old one. An unknown key warns and is
  ignored — refusing to render would make every upgrade a two-step.
- **Detection is a default, never a cage.** Every axis can be pinned.
- **Tests never touch real user state.** Point `HOME`, `XDG_CONFIG_HOME` and
  `XDG_CACHE_HOME` at `t.TempDir()`. Nothing in the suite may read or write the
  real `~/.claude`, and `TestInitNeverTouchesTheRealClaudeDirectory` asserts
  exactly that for the one command that would.

## Adding a segment

A segment is one row on the line. The built-ins are `model`, `path`, `git`,
`pr`, `context`, `cost`, `rate_limit`, `renew` and `custom`; adding a tenth is
four small edits and a test.

**Before you write Go**, check whether `custom` already covers it — it shells
out to any command, with a hard timeout and a cache TTL, and it is the
supported extension point:

```toml
[[segment]]
kind = "custom"
zone = "R"
rank = 95
command = "tmux display-message -p '#S'"
timeout_ms = 50
cache_ttl_s = 10
```

If it needs to be built in:

1. **Name the kind.** Add a `Kind` constant in `internal/segment/segment.go`.
   The string is the `[[segment]] kind = "…"` wire name and is stable forever
   once released.
2. **Write the builder.** Add a `func buildThing(s Sources, st Style, spec Spec)
   []Seg` in `internal/segment/build.go`, and register it in the `registry` map.
   Returning a slice is deliberate: a single configured row can emit its
   secondary details as separately-droppable pieces, so the fitter can keep the
   branch and drop the drift counts. Each `Seg` carries its zone, group, rank
   and *uncoloured* text — width is measured from the plain text, so adding
   colour can never desync the arithmetic (SPEC §13.1). If the segment can say
   the same thing in fewer columns, give it `Alts`: each strictly narrower than
   the last, each with a rank no lower than the segment's own.
3. **Give it its options.** Add fields to `Spec` in `internal/segment/spec.go`
   with defaults equal to doing nothing, and bind them from TOML in
   `internal/config`. Validation rejects an unknown `kind`; it must not
   silently render blank.
4. **Read data safely.** Anything that touches the filesystem or forks a
   process goes through `internal/cache` with an explicit TTL and a bounded
   timeout. The budget is 10 ms for the whole line.

Then test it:

- a unit test for the builder over its real edge cases — missing data, zero,
  the maximum-width value (numeric fields are padded to their widest form so
  the line does not twitch, SPEC §13 rule 5);
- confirm `go test ./internal/render` is still green. **A new segment must be
  off by default**, or it changes the default line and all 112 golden cases
  with it;
- if it draws a character not already in `internal/segment/glyphs.go`, add it
  there per tier and add its codepoint to the tier requirements in
  `internal/caps/tier.go`. `TestEveryDrawnGlyphIsMeasured` binds those two
  lists in both directions and will tell you if you did one and not the other.

## Adding a terminal

Two switches, both keyed on `TERM_PROGRAM` / a terminal-specific environment
variable / `TERM`: `terminalConfigBackground` in
`internal/caps/termconfig.go` and `configuredFontFamily` in
`internal/caps/font.go`. Add a row to each, a parser for the file's format, and
a fixture test. Then add a row to the table in
[docs/CAPABILITIES.md](docs/CAPABILITIES.md) — including, if you decide *not*
to read a terminal's config, the reason. "We do not read your `wezterm.lua`" is
something a user should be able to discover from the docs rather than from
surprise.

## Docs

`internal/docscheck` tests the docs against the program: every command and flag
named in `README.md` exists in the CLI, no doc advertises an unshipped feature,
every relative link resolves, and the capability tables agree with the code they
describe. If you add a command or a flag, the docs are part of the change.

## Pull requests

- Keep the diff to one concern.
- `go test ./...`, `go vet ./...` and `gofmt -l .` all clean before you push.
- Add a `CHANGELOG.md` entry under the topmost unreleased version.
- If you changed behaviour, say in the PR body which golden cases moved and
  why — or that none did.
