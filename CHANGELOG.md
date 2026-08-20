# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) — with two extra
sections for a first release, because "what was actually verified" and "what is
known not to work" are the two things a first release most owes its readers —
and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.0] — unreleased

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

### Verified

- **112 golden cases reproduced byte-for-byte** against the Python reference,
  on all three operating systems.
- **Width invariant** — for every generated payload at every width from 40 to
  250: printed width within budget, and never a newline.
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

[0.1.0]: https://github.com/SteveVitali/claude-readout/releases/tag/v0.1.0
