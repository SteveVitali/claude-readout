# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) — with two extra
sections for a first release, because "what was actually verified" and "what is
known not to work" are the two things a first release most owes its readers —
and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.2.1] — 2026-12-30

### Fixed

- **The status line no longer leaves `.git/index.lock` behind.** It stops
  `git status` after three seconds. In a repository slow enough to reach that,
  the stopped git left its lock file, and every later commit, merge or checkout
  there failed with "Another git process seems to be running" until the file was
  deleted. The status line now asks git not to take that lock at all. If you
  have such a file, make sure no git is running in that repository, then delete
  it.

## [0.2.0] — 2026-12-29

The status line now shortens before it hides anything, and the effort level is
always on it.

### Changed

- **The effort level is never hidden.** v0.1 treated it as a detail of the
  model's name, so an ordinary 100-column window could turn `Opus 5.5 1M high`
  into `Opus 5.5 1M`. It now stays at every width.
- **A line that does not fit is shortened first.** Bars get shorter, the path
  loses its parents and long names are cut in the middle; segments are dropped
  only in turn with that, in one fixed order. Where everything already fitted,
  the line is unchanged, byte for byte.
- **Widening the window never hides a segment.** v0.1 dropped segments and then
  refilled the gaps, so a segment could appear, vanish and reappear as a window
  grew.
- `doctor` reports how many pieces of the line were shortened as well as how
  many were dropped.

`preset = "classic"` restores the 0.1 line. A config file that lists its own
segments keeps them, their order and their ranks, and gets the new shortening
unless it sets that preset or `overflow = "drop"`.

### Added

- `[layout] overflow` (`shrink` or `drop`) and `shrink_rank`, for whether and
  when names are shortened.
- `[meter] context_min_cells` and `limit_min_cells`, the shortest each bar gets
  before it gives way to its number.
- `effort_rank` on the `model` segment, 0 by default and 60 under
  `overflow = "drop"`, and `min_width` on `path` and `git`.
- The `classic` preset.

### Fixed

- **`statusLine.padding` is subtracted from both sides.** Claude Code pads the
  left and the right, and v0.1.0 allowed for one of them, so with any padding
  set a line that filled its budget had its end replaced by `…`.

## [0.1.0] — 2026-08-20

First release. Ported from a working Python prototype, byte-for-byte: the Go
`render` reproduces the reference implementation's output exactly across a
112-case frozen corpus, which is what made everything after it safe to build.

### Added

- **`render`** — the status line itself. Reads Claude Code's JSON payload on
  stdin, writes one line of ANSI to stdout. Never wraps, never fails loudly: a
  panic, a malformed payload or a missing field yields a degraded line or no
  line at all, and the exit status is always zero.
- **Capability detection**, four independent axes, each with a probe ladder, a
  cached answer and an explicit override:
  - *Background* — OSC 11 query (cached 24 h), `COLORFGBG`, the terminal's own
    config file including iTerm2's `(Dark)`/`(Light)` variant keys, else dark.
  - *Colour depth* — `NO_COLOR` absolutely, then `COLORTERM`, then `TERM`;
    truecolor palettes quantised to 256 and to 16 through a pinned map.
  - *Glyph tier* — the configured font's `cmap` table parsed directly (formats
    4 and 12) against the codepoints each of the four tiers needs, cached for a
    week. `unicode` is the default and the fallback.
  - *Width* — config, `CLAUDE_READOUT_WIDTH`, `COLUMNS`,
    `ioctl(TIOCGWINSZ)`, else 100, less padding and a safety margin.
- **`doctor`** — the diagnosis: Claude Code's install, the terminal, the font
  per-codepoint, the resolved config and the render cost, each line naming its
  evidence and its consequence rather than a verdict. `--json` for CI (non-zero
  exit on an error), `--fix` for the safe remediations, `--payload` to check a
  real payload against the schema this build reads.
- **`init`** — probes the terminal, caches the answers, writes a config file if
  there is none, and points `statusLine.command` at this binary. Backs up
  `settings.json` first and changes only the `statusLine` entry; idempotent;
  `--dry-run`, `--force`, `--json`, `--uninstall`.
- **`preview`** — draws built-in sample sessions here, in this terminal, so a
  configuration change can be looked at without restarting Claude Code.
  `--all-themes`, `--width` (repeatable), `--glyphs`, `--state`.
- **`theme list | show | probe`** and **`config path | edit | validate | dump`**.
- **TOML configuration** at `${XDG_CONFIG_HOME:-~/.config}/claude-readout/`,
  with a project-level `.claude-readout.toml`, five presets, and per-key
  precedence that a `config validate` run explains layer by layer. Unknown keys
  warn and are ignored rather than refusing to render.
- **`custom` segments** — the extension point. Shell-out with a hard timeout
  and a cache TTL, so a slow command cannot stall the footer.
- **Distribution** — six release targets (macOS, Linux and Windows × amd64 and
  arm64), `CGO_ENABLED=0` and `-trimpath`; GoReleaser, a Homebrew formula, a
  checksum-verifying `install.sh`, and generated Scoop and winget manifests.
- **CI on Linux, macOS and Windows**, all three blocking, plus a cross-compile
  of every release target, `shellcheck`, a `p99 < 10 ms` render-budget gate,
  and a full release rehearsal on every pull request that publishes nothing.

### Fixed

Found by the whole-build gap analysis, after every ticket was green. Each is a
seam between two pieces that were individually correct.

- **Wide characters no longer wrap the line.** Printed width was counted in
  runes; a terminal counts columns, and an East Asian character or an emoji is
  one rune and two columns. A directory named in Japanese, a branch with an
  emoji in it or a `custom` segment printing either would overrun the budget —
  by eleven columns in the worst case measured — and wrap, which is the one
  failure the fitter exists to prevent. Width is now measured in columns
  everywhere it is measured, including `doctor`'s own alignment. The frozen
  corpus is unaffected: every character the program chooses for itself is one
  column wide.
- **`statusLine.padding` is subtracted from the width.** §6.4 always said the
  budget was the width less the host's padding less a safety margin. The field
  existed, `doctor` reported it and warned about it, and `render` passed zero —
  so a `padding` of 6 could wrap a full-width line. `render` now reads it, and
  `doctor` reports the budget the line is actually fitted to.
- **The zone divider is drawn once, whatever order the config is written in.**
  §13 rule 6 was a property of a hardcoded segment list; once the list became
  the user's, an interleaved one drew a divider at every crossing. Zones are
  grouped now, stably, so the order within a side is still the order written.
- **Text from the payload is cleaned where it enters.** A newline in a field —
  which a Unix directory name may legally contain — split the status line in
  two, and an escape sequence in one painted the line behind the fitter's back
  and survived `NO_COLOR`. Both are folded at the decoder now, the same
  treatment `custom` segment output already got.
- **`doctor` names the key each cached capability answer is filed under.** The
  key is built from `TERM_PROGRAM` and `TERM` in the environment doing the
  lookup, and `render`'s environment is Claude Code's, not the shell's. A miss
  falls through to the rungs below silently; the report now says what would
  have to match.

### Verified

- **112 golden cases reproduced byte-for-byte** against the Python reference,
  on all three operating systems — and, at the capstone, through the built
  binary rather than the library it wraps.
- **Width invariant** — for every generated payload at every width from 40 to
  250: printed width within budget, and never a newline. Including payloads
  whose text is two columns per character, at every glyph tier.
- **The whole install lifecycle**, as a subprocess in a temporary HOME:
  diagnose a machine running somebody else's status line, rehearse, install,
  run the command string that was written into `settings.json`, and uninstall.
- **F1**, the iTerm2 `Background Color (Dark)` misread, and **F2**, Monaco's
  missing eighth-blocks, are both fixtures now. Neither founding bug can return.
- **`cmap` parser** against transcribed character maps for Monaco, DejaVu Sans
  Mono, Cascadia Code and Cascadia Code NF.
- **No network access in the shipped binary**, enforced by a test over the
  whole dependency graph rather than asserted in prose.
- **Render budget** — p99 84 µs warm on the author's machine, 1.3 ms on the
  Windows CI runner, against a 10 ms budget.

### Known limitations

- Windows Terminal's colour scheme and WezTerm's `.wezterm.lua` are not parsed,
  and VS Code's `terminal.integrated.fontFamily` is not read. All three
  terminals answer OSC 11, which is the better signal anyway. See
  [docs/CAPABILITIES.md](docs/CAPABILITIES.md).
- The light palette's amber fill measures 2.46:1 against its rendered track in
  truecolor and 2.19:1 at 256 colours, under the 2.5:1 design rule. Inherited
  from the reference implementation and pinned by the byte-identity corpus;
  recorded and held at that value by a test rather than waived.
- Scoop and winget manifests are generated but not published.

[0.2.1]: https://github.com/SteveVitali/claude-readout/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/SteveVitali/claude-readout/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/SteveVitali/claude-readout/releases/tag/v0.1.0
