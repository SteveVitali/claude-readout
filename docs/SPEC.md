# claude-readout — design and implementation specification

**Status:** built, and trimmed to what ships in v0.1.0. This is the design
document and the reasoning behind each decision; where the implementation
deviates from the original proposal the deviation is recorded inline rather
than edited away. Anything scoped to a later version is marked **v0.2** and is
not in the binary.

**Companions:** [`../README.md`](../README.md) for the user-facing overview,
[`CAPABILITIES.md`](CAPABILITIES.md) for the terminal and font matrix, and
[`../CONTRIBUTING.md`](../CONTRIBUTING.md) for the code walkthrough.

---

## 1. What this is

A status line for Claude Code that **renders correctly in the terminal it is
actually running in**, and can prove it.

```
◆ Opus 5 1M high   ~/demo-project main +2 ~5   │   ctx ███████▒▒▒▒▒▒▒  34%   $1.24   5h ██▒▒▒▒▒▒  24% →2h   7d ███▒▒▒▒▒  41% →3d
```

Claude Code hands a JSON blob on stdin to any command named in
`statusLine.command` and prints whatever comes back. That is the entire
contract. Everything interesting is in what you do with 100 columns.

## 2. Why another one — the honest version

There are at least ten of these. `ccstatusline` is at ~12.4k stars;
`CCometixLine`, `claude-powerline`, `claudia-statusline`, `cc-statusline` and
several more sit behind it. Writing an eleventh status line because the tenth
had colours you didn't like is not a project.

The wedge came out of actually debugging one on a real machine, and it is
narrow and real:

> **Every status line in this space assumes a dark terminal and a Nerd Font.
> When either assumption is wrong, they render broken — and the user cannot
> tell why.**

Two concrete, measured failures from that debugging session:

**Font.** The machine's terminal is set to Monaco. Parsing Monaco's `cmap`
table shows its entire useful symbol coverage is:

```
blocks:  █ ▒        arrows:  → ↓        geometric:  ◆ ◊        box:  ─ │ ┌┐└┘├┤┬┴┼
```

No `░`. None of the eighth-blocks `▏▎▍▌▋▊▉`. No `↑`, `●`, `✓`, `✗`, no
Powerline. Every one of those falls back to a *substituted typeface at a
different advance width*, so a progress bar built from `█` + `░` is drawn from
two different fonts and comes out visibly jagged. Tools that use those glyphs
are broken on this machine and give no indication of it.

**Background.** iTerm2 profiles carry both a `Background Color` and a
`Background Color (Dark)`. With macOS in Dark mode the second is what is on
screen. A detector that reads the obvious key returns `light` for a terminal
whose real background is `#14191E` — and then paints near-black text and a
light-grey slab onto near-black. Meanwhile `COLORFGBG=15;0`, published by the
terminal at runtime, was correct the whole time.

So: **runtime signals outrank configuration files, and glyph availability is a
property you must measure rather than assume.** No tool in this space does
either. That is the product.

Secondary, but not nothing: measured on the same machine, bash noop is **1 ms**,
Python interpreter plus imports is **21 ms**, the working Python prototype is
**24 ms** end to end. The dominant competitor is Node-based, which pays
~100–200 ms of runtime startup on a program that runs on every render. A Go
binary lands at **~2–3 ms**.

### Positioning

> *The status line that looks right in your terminal — including the one
> without a Nerd Font, and the one on a light background.*

Three claims, in priority order:

1. **`doctor` tells you what your terminal can actually do.** Glyph coverage
   from the real font file, background from the real terminal, colour depth
   from the real environment.
2. **Degrades honestly.** Four glyph tiers, three colour depths, a light and a
   dark palette. Picks automatically, and shows you the choice.
3. **Instant.** Single static binary, no runtime.

## 3. Name

**`claude-readout`.** Binary `claude-readout`; `brew install SteveVitali/tap/claude-readout`.

Checked and free on GitHub (exact-name search, any owner) and on the npm
registry. Rejected alternatives:

| Candidate | Verdict |
|---|---|
| `claude-hud` | **Blocked** — `jarrodwatts/claude-hud`, 27.5k stars |
| `claude-statusbar` | Occupied ×5 |
| `claude-vitals` | Occupied ×4; `vitals` also in Homebrew core |
| `claude-gauge` | Occupied ×2; `gauge` in Homebrew core |
| `claude-stats-bar` | Free, but generic, and hyphen-heavy to type |
| `claude-lucid` | Free, but says nothing about what it does |

"Readout" is the instrument-panel word, which is exactly the design language
(meters, gauges, thresholds). It is distinctive enough to be searchable, which
"statusline" categorically is not. Keyword discovery is carried by the repo
**description** and **topics**, not the name:

> `Terminal-aware status line for Claude Code. Detects your font's real glyph
> coverage and your terminal's real background, then renders correctly on both
> — Nerd Font optional. Context, cost, rate limits, git. ~2ms, single binary.`
>
> Topics: `claude-code`, `claude-code-statusline`, `statusline`, `cli`,
> `terminal`, `developer-tools`, `go`

## 4. Language and runtime

**Go.** Decided with the user.

| | Go | Python single file | Bash + jq |
|---|---|---|---|
| Cold start | ~2–3 ms | 24 ms measured | ~1 ms + N forks |
| Runtime dep | none | python3 | bash + **jq** (not installed on the target machine) |
| Windows | native | shebang breaks; needs a shim | Git Bash only |
| Cross-compile | 6 targets, one command | n/a | n/a |
| TUI configurator | bubbletea | poor | no |
| Release automation | GoReleaser → tap + Scoop + winget | manual sha256 | manual sha256 |
| Hackability | config + `custom` segments | edit the file | edit the file |

This deviates from `claude-hibernate`'s shell house style, deliberately. A
status line is on the hot path of every render; hibernate is invoked by hand
twice a day. The one thing Go costs is the "just edit the script" affordance,
and that is bought back by a real config format plus `custom` shell-out
segments (§8).

Toolchain: Go 1.23+. Dependencies kept to `bubbletea`+`lipgloss` (configurator
only, behind a build tag so `render` stays dependency-light), `pelletier/go-toml/v2`,
and `spf13/cobra`. Nothing else. No network access at runtime, ever.

## 5. Architecture

### 5.1 Process model

```
Claude Code ──JSON on stdin──> claude-readout render ──ANSI on stdout──> footer row
```

Invoked on every UI event and on `refreshInterval`. Design consequences:

- **Hard budget: 10 ms p99.** Enforced by a benchmark in CI.
- **No network, no unbounded work.** Anything expensive is cached to
  `$XDG_CACHE_HOME/claude-readout/` with an explicit TTL.
- **Never fail loudly.** A panic, a malformed payload, a missing field — all
  produce a degraded line or empty output, never a stack trace in the footer.
  `render` is wrapped in a top-level recover.
- **Never wrap.** Wrapping is the one unrecoverable visual failure; the fitter
  (§13.1) treats the width budget as inviolable.

### 5.2 Pipeline

```
stdin JSON ─┐
env + caps  ├─> Model ─> Segment build ─> Fitter ─> Painter ─> stdout
config      ┘            (§8)             (§13.1)   (§13)
git (cached)
```

**Deviation, recorded.** The proposal cited sections 7.3 and 7.4 for the
fitter and the painter. §7 is the cross-platform matrix and has no such
subsections; the fitter is §13.1 and the painter is the design system of §13.
The same slip put a reference to a section 7.5 in §8, where §13 rule 5 was
meant. A test in `internal/docscheck` now resolves every section reference in
this document against its own headings, so a fourth one cannot survive.

Each stage is pure and separately testable. `Painter` is the only stage that
knows about ANSI, which is what makes golden-file testing across capability
profiles tractable (§12).

### 5.3 Package layout

```
cmd/claude-readout/        cobra entrypoint
internal/schema/           Claude Code stdin payload; tolerant decoding
internal/caps/             capability probes — font, background, colour, glyphs
internal/config/           TOML load, merge, validate, defaults
internal/segment/          segment implementations + registry
internal/layout/           zones, groups, ranks, the fitter
internal/paint/            colour models, quantisation, ANSI emission
internal/theme/            built-in palettes
internal/git/              one-shot porcelain=v2 reader
internal/cache/            the TTL'd cache every external answer goes through
internal/claudeconf/       ~/.claude.json (the renewal date)
internal/claudecode/       ~/.claude/settings.json — reading and patching
internal/fileedit/         atomic, backed-up file edits; path display
internal/doctor/           diagnosis and remediation advice
internal/setup/            what `init` does
internal/preview/          what `preview` draws
internal/sample/           the built-in sample sessions
internal/textwidth/        printed width in columns, not runes — what the fitter counts
internal/render/           the composed pipeline + the golden corpus
internal/corpus/           the frozen 112-case oracle, as data
internal/distcheck/        tests that keep the release artefacts agreeing
internal/docscheck/        tests that keep the docs agreeing with the program
internal/e2e/              the whole install lifecycle, driven as a subprocess
internal/configure/        v0.2 — bubbletea TUI (build tag `tui`); not shipped
```

## 6. Capability detection — the core of the product

Four independent axes. Each has a probe ladder, a cached result, and an explicit
override. **Every axis can be pinned in config; detection is a default, never a
cage.**

### 6.1 Background luminance → light / dark palette

Ladder, first hit wins:

1. `config.theme.appearance = "light" | "dark"` — explicit.
2. **OSC 11 query.** Write `ESC ] 11 ; ? BEL` to the tty, read
   `ESC ] 11 ; rgb:RRRR/GGGG/BBBB`, compute relative luminance.
   Only possible when a tty is available — which `render` does *not* have.
   So this runs in `doctor`, `init` and `theme probe` and **caches the answer**
   (for 24 hours); `render` consumes the cache. This is the highest-fidelity
   signal, and the reason the commands a user runs by hand are not optional
   garnish: they are how the hot path gets a real answer.
3. `COLORFGBG`. Trailing field is the background index; `7` and `9–15` are
   light, everything else dark. Coarse, set by a minority of terminals, and
   **empirically correct when iTerm's own config file was wrong**.
4. OS/terminal configuration, per §7.2 — and with the `(Dark)`/`(Light)` variant
   keys handled, gated on `AppleInterfaceStyle` on macOS.
5. Default **dark**.

The failure that motivated this ladder is captured verbatim as a regression test.

### 6.2 Colour depth → truecolor / 256 / 16 / none

1. `NO_COLOR` set (any value) → **none**. Non-negotiable, per the standard.
2. `config.theme.color_depth`.
3. `COLORTERM` in {`truecolor`, `24bit`} → **truecolor**.
4. `TERM` contains `256color` → **256**.
5. `TERM` = `dumb` or unset → **none**; otherwise **16**.

Palettes are authored once in truecolor and quantised down: 24-bit → xterm-256
via nearest-neighbour in the 6×6×6 cube plus greyscale ramp, 256 → 16 via a
hand-pinned map so the heat ramp stays green/yellow/red rather than drifting.
Quantisation is unit-tested against a fixed table.

### 6.3 Glyph tier → the thing nobody else does

Four tiers, from most to least conservative:

| Tier | Consumed / boundary / track | Divider | Requires |
|---|---|---|---|
| `ascii` | `#` `=` `-` | `\|` | nothing |
| `unicode` **(default)** | `█` `▒` `▒` | `│` | U+2588, U+2592, U+2502 |
| `extended` | `█` `▏▎▍▌▋▊▉` `░` | `│` | eighth-blocks + U+2591 |
| `nerdfont` | as `extended` + branch/model/PR icons | powerline caps | a patched font |

Detection:

- **macOS** — resolve the terminal's configured font, then parse the TTF/TTC
  `cmap` directly (formats 4 and 12) and test the exact codepoints each tier
  needs. This is what caught the Monaco problem; it is ~80 lines of Go and needs
  no dependency.
- **Linux** — `fc-match` to resolve, `fc-query`/`FT_Get_Char_Index` equivalent
  via the same `cmap` parse on the resolved file.
- **Windows** — read the font from Windows Terminal `settings.json` /
  registry, then the same `cmap` parse.
- **Fallback when the font cannot be resolved** — assume `unicode`. `█ ▒ │`
  are present in effectively every monospace font shipped in the last thirty
  years, including Monaco, Menlo, SF Mono, Consolas, DejaVu Sans Mono and
  Cascadia. This is why `unicode` is the default tier and why the default
  meter design uses only those three characters.

`doctor` prints the per-codepoint result and names the font it tested.

### 6.4 Width

`render` has no tty, so `os.Stdout` cannot be measured. Ladder:

1. `config.layout.width` (integer, or `auto`).
2. `CLAUDE_READOUT_WIDTH`.
3. `COLUMNS`.
4. `ioctl(TIOCGWINSZ)` on `/dev/tty` — works in some hosts, not all.
5. Default **100**, minus `statusLine.padding`, minus a 4-column safety margin.

`doctor` reports which rung answered, because a wrong width is the difference
between an elegant line and a wrapped one.

## 7. Cross-platform matrix

### 7.1 Operating systems

| | Invocation | Path form | Notes |
|---|---|---|---|
| **macOS** | direct exec | POSIX | arm64 + amd64; font via CoreText config, `cmap` parse |
| **Linux** | direct exec | POSIX | arm64 + amd64; fontconfig; `XDG_*` honoured |
| **Windows** | Git Bash if present, else PowerShell | **forward slashes** | see trap below |

**The Git Bash trap.** Claude Code routes the status line command through Git
Bash when it is installed. Git Bash consumes unquoted backslashes as escapes, so
`C:\Users\me\claude-readout.exe` arrives with its separators eaten and fails
silently. `init` therefore always writes Windows paths with forward slashes, and
`doctor` flags a backslash path in `settings.json` as an error with the exact
fix.

### 7.2 Terminals

| Terminal | Background probe | Colour | Notes |
|---|---|---|---|
| iTerm2 | OSC 11 ✓ · plist **incl. `(Dark)`/`(Light)` variants** | truecolor | the motivating bug |
| Terminal.app | OSC 11 ✗ · plist | 256 | no OSC 11 reply; plist path required |
| Alacritty | OSC 11 ✓ · `alacritty.toml` | truecolor | |
| kitty | OSC 11 ✓ · `kitty.conf` | truecolor | sets `COLORTERM` |
| WezTerm | OSC 11 ✓ · `.wezterm.lua` **not parsed** | truecolor | it is a program, not a config file; running a user's Lua to learn a colour is not a trade this makes |
| Ghostty | OSC 11 ✓ · `config` | truecolor | |
| VS Code integrated | OSC 11 ✓ | truecolor | `TERM_PROGRAM=vscode`; theme via OSC only. `terminal.integrated.fontFamily` **not read** — the font falls back to the platform default |
| Windows Terminal | OSC 11 ✓ · `settings.json` **font only** | truecolor | the font face is read; resolving a *colour scheme* name through its theme tables is the one row of this table left open |
| GNOME Terminal / Konsole | OSC 11 ✓ · `COLORFGBG` (Konsole) | truecolor | |
| tmux / screen | OSC 11 **passthrough-dependent** | inherits | see below |
| Linux console, `TERM=dumb` | none | 16 / none | `ascii` tier |

**tmux and screen** are the known-hard case: OSC 11 may be swallowed or answered
by the multiplexer rather than the host terminal. Detection is attempted with a
250 ms timeout, and on timeout the ladder falls through to `COLORFGBG` and then
config. `doctor` says explicitly when it is inside a multiplexer and recommends
pinning `appearance` in config. **Honest degradation, loudly reported**, is the
contract — not a guess presented as a fact.

## 8. Configuration

TOML at `${XDG_CONFIG_HOME:-~/.config}/claude-readout/config.toml`.
Precedence, lowest to highest: built-in defaults → user config → project
`.claude-readout.toml` → environment → flags.

```toml
preset = "default"            # default | compact | minimal | powerline | ascii

[theme]
appearance  = "auto"          # auto | light | dark
palette     = "primer"        # v0.1 ships "primer" only; solarized | nord |
                              # gruvbox | mono | cvd are v0.2 (§13.2)
color_depth = "auto"          # auto | truecolor | 256 | 16 | none
glyphs      = "auto"          # auto | ascii | unicode | extended | nerdfont

[layout]
width       = "auto"
zone_divider = true
jitter_guard = true           # pad numeric fields to max width; see §13 rule 5

[meter]
context_cells = 14
limit_cells   = 8
warn_at       = 60
danger_at     = 85
style         = "shade"       # shade (translucent track) | solid | rule | none

# Segments are an ordered list. `rank` is sacrifice order under width
# pressure — higher goes first; rank 0 is never dropped.
[[segment]]
kind = "model"
zone = "L"
rank = 0
show_context_size = true

[[segment]]
kind = "path"
zone = "L"
rank = 20
style = "leaf-emphasis"
max_width = 26

[[segment]]
kind = "git"
zone = "L"
rank = 25
show = ["staged", "unstaged", "untracked", "conflict", "ahead", "behind"]

[[segment]]
kind = "pr"
zone = "L"
rank = 55

[[segment]]
kind = "context"
zone = "R"
rank = 0
label = "ctx"

[[segment]]
kind = "cost"
zone = "R"
rank = 30

[[segment]]
kind = "rate_limit"
zone = "R"
rank = 35
window = "5h"
show_reset = true

[[segment]]
kind = "rate_limit"
zone = "R"
rank = 45
window = "7d"
show_reset = true

[[segment]]
kind = "renew"
zone = "R"
rank = 90

# Escape hatch: anything the built-ins do not cover.
[[segment]]
kind = "custom"
zone = "R"
rank = 95
command = "tmux display-message -p '#S'"
timeout_ms = 50               # hard-killed; a slow custom segment cannot
cache_ttl_s = 10              # stall the footer
```

The nine `kind` values above are the whole set: `model`, `path`, `git`, `pr`,
`context`, `cost`, `rate_limit`, `renew`, `custom`. `pr` and `renew` were not
in the original proposal's sample and are in the shipped default line, because
the reference implementation renders both.

**Deviation, recorded.** The proposal wrote this sample with semicolons
separating keys (`kind = "model"; zone = "L"`), which is not valid TOML. The
form above is what the program actually reads.

Environment overrides, all under one namespace so nothing collides:
`CLAUDE_READOUT_CONFIG`, `CLAUDE_READOUT_PRESET`, `CLAUDE_READOUT_THEME`,
`CLAUDE_READOUT_PALETTE`, `CLAUDE_READOUT_COLOR_DEPTH`, `CLAUDE_READOUT_GLYPHS`,
`CLAUDE_READOUT_WIDTH`, `CLAUDE_READOUT_ZONE_DIVIDER`,
`CLAUDE_READOUT_JITTER_GUARD`, `CLAUDE_READOUT_METER_STYLE` — plus `NO_COLOR`,
which outranks all of them (§6.2 rung 1).

**One refinement to the precedence rule.** The four capability axes —
appearance, colour depth, glyph tier and width — invert the environment-over-
config order: a value pinned in config beats the environment, because §6's rule
is that detection is a default and never a cage, and an inherited environment
variable is a detection signal rather than a decision. Every other key follows
the table above.

`custom` segments are the hackability contract that replaces "edit the script".
They are sandboxed by timeout and cache, and `doctor` reports any that exceed
their budget.

## 9. CLI surface

| Command | Purpose |
|---|---|
| `render` | the status line; reads stdin, writes one line. The hot path |
| `init` | detect capabilities, write config, **patch `~/.claude/settings.json`**, print the result. Idempotent; backs up settings first |
| `configure` | **v0.2, not shipped.** Interactive TUI: live preview, segment reorder, theme picker, glyph tier |
| `doctor` | full diagnosis + remediation. The differentiator (§10) |
| `preview` | render sample sessions to stdout — `--all-themes`, `--width N` (repeatable), `--glyphs TIER`, `--state NAME`. Iterate without restarting Claude |
| `theme list \| show \| probe` | palettes; `probe` runs the OSC 11 query and caches |
| `config path \| edit \| validate \| dump` | config management; `dump` emits the fully-resolved config |
| `prompt zsh \| bash \| fish` | **v0.2, not shipped.** Emit a matching shell prompt (§13.3) |
| `completion <shell>` | cobra-generated |
| `version` | version, commit, build date; `--json` |

Global: `--config`, `--no-color`.

**Deviation from the proposal.** `--json` is per-command rather than
persistent — `doctor`, `init` and `version` have it, and no other command has
output worth serialising. `--verbose` is implemented by no command: every
command that had a case for it prints its evidence unconditionally instead,
which is §10's design rule applied to the whole CLI. Adding either later is
additive.

## 10. `doctor` — the feature that earns the repo

The single highest-leverage thing here, because it addresses the failure every
competitor shares and none diagnoses.

```
$ claude-readout doctor

Claude Code
  version              2.1.228                                    ok
  settings.json        ~/.claude/settings.json                    ok
  statusLine.command   ~/.local/bin/claude-readout render         ok
  padding / refresh    1 / 30s                                    ok

Terminal
  program              iTerm.app                                  ok
  colour depth         truecolor            (COLORTERM=truecolor) ok
  background           #14191E  luminance 0.10  -> dark           ok
    via                OSC 11 query
    note               iTerm profile also defines "Background Color (Light)";
                       macOS is in Dark mode, so the (Dark) variant is in use.
  width                100 (default)                              warn
    note               No tty available to measure. Set layout.width if your
                       window is not ~100 columns.

Font  Monaco 12  (/System/Library/Fonts/Monaco.ttf)
  U+2588 FULL BLOCK        present    ok
  U+2592 MEDIUM SHADE      present    ok
  U+2502 BOX VERTICAL      present    ok
  U+2591 LIGHT SHADE       MISSING    -> tier "extended" unavailable
  U+258F..U+2589 eighths   MISSING    -> tier "extended" unavailable
  U+2191 UPWARDS ARROW     MISSING    -> using guillemets for ahead/behind
  U+E0B0 powerline         MISSING    -> tier "nerdfont" unavailable
  selected tier            unicode                                ok

Config
  file                 ~/.config/claude-readout/config.toml       ok
  segments             9 enabled, 2 custom                        ok
  custom "tmux"        p99 12ms (budget 50ms)                     ok

Render
  cold                 2.1ms                                      ok
  warm                 0.9ms                                      ok
  widest output        118 cols at width=auto(100)  -> 3 dropped  ok

2 notes, 1 warning, 0 errors.
```

Design rules: name the *evidence* and the *consequence*, never just a verdict.
`--json` for CI. `--fix` applies the safe remediations. Every warning names the
config key that silences it.

## 11. Repository layout

Mirrors `claude-hibernate` so the two read as one body of work, with the
Go-specific parts substituted.

```
README.md              hero + demo.gif above the fold; install; why; comparison table
LICENSE                MIT (matching claude-hibernate)
CHANGELOG.md           keep-a-changelog
CONTRIBUTING.md        build, test, add-a-segment walkthrough
RELEASING.md           GoReleaser flow (§12.2)
SKILL.md               Claude Code Agent Skill — as claude-hibernate ships
docs/SPEC.md           this document, trimmed to shipped behaviour
docs/CAPABILITIES.md   the terminal/font matrix — the citable artefact (§14)
docs/demo.tape         VHS script
docs/demo.gif
scripts/demo-env.sh    the throwaway HOME the tape records against
scripts/release-check.sh   the release rehearsal (§12.2)
.github/workflows/ci.yml
.github/workflows/release.yml
.goreleaser.yaml
.gitattributes         no line-ending translation — the corpus is a byte oracle
Formula/claude-readout.rb    in-repo copy, as claude-hibernate does
install.sh             curl installer, no Go required
cmd/ internal/         §5.3
testdata/golden/       §12.1
reference/             the Python prototype and the frozen corpus it produced
```

## 12. Testing and release

### 12.1 Testing

- **Golden files across the capability cross-product.** As built: a frozen
  **112-case corpus** — 11 session states × {60, 85, 100, 120, 160} columns ×
  {light, dark}, plus two `NO_COLOR` cases — transcribed from the verified
  Python reference and reproduced **byte-for-byte**, plus 15 tier goldens and
  12 colour-depth goldens that extend it along the two capability axes the
  corpus itself pins. Committed as text with ANSI escaped. This is the
  regression net for the entire visual design, and the corpus half of it is an
  oracle rather than an output: it is never regenerated.
- **What byte-identity actually requires.** M0's exit criterion below says
  "byte-identical to the Python reference on golden fixtures" without naming
  the two things that have to be held still for that to be a statement about
  the renderer rather than about the machine: the corpus pins a frozen clock,
  and the git and renewal readers are **stubbed** to the values captured when
  it was generated (32 of the 112 cases render `renew 15d`, which is derived
  from `~/.claude.json` and is not otherwise reproducible). The corpus harness
  supplies both. Anything that reads the outside world has to arrive with a
  seam like these, or it cannot be in a golden case at all.
- **Width invariant, property-based.** For every generated payload and every
  width in 40..250: printed width ≤ budget, and output contains no newline.
  The Python prototype already passes the equivalent check across 604 renders.
- **Regression tests for F1 and F2** — the iTerm `(Dark)` key and the Monaco
  `cmap` — as fixtures, so the two founding bugs can never return.
- **`cmap` parser** against checked-in fixture fonts (Monaco, DejaVu, Cascadia).
- **Benchmark gate** in CI: fail if p99 `render` exceeds 10 ms.
- **CI matrix:** `ubuntu-latest`, `macos-latest`, `windows-latest` — the third
  is a genuine addition over `claude-hibernate`, justified by §7.1. All three
  are blocking; a matrix entry that cannot fail the build proves nothing. CI
  also cross-compiles all six release targets, runs `shellcheck`, and rehearses
  the entire release on every pull request.

### 12.2 Release

GoReleaser on tag. This is the part that answers "connect it to my tap":

```yaml
builds:  [ darwin/amd64, darwin/arm64, linux/amd64, linux/arm64,
           windows/amd64, windows/arm64 ]   # CGO_ENABLED=0, -trimpath
brews:
  - repository: { owner: SteveVitali, name: homebrew-tap }
    directory: Formula
    test: system "#{bin}/claude-readout", "version"
scoops:  [ ... ]
winget:  [ ... ]
```

`brews:` opens/commits the formula to `SteveVitali/homebrew-tap` automatically
with correct checksums — replacing `claude-hibernate`'s manual "compute the
sha256 and copy the formula" step in `RELEASING.md`. The existing tap keeps
working unchanged; a second formula is simply added alongside
`claude-hibernate.rb`.

**Tap consequence to note:** the existing formula installs from a *source
tarball*. This one installs *prebuilt binaries*, so the generated formula has
per-platform `url`/`sha256` blocks. Both styles coexist in one tap without
issue.

Install paths as built: `brew install SteveVitali/tap/claude-readout` ·
`curl … | sh` (checksum-verified) · `go install`. The Scoop and winget
manifests are **rendered on every release run and published on none of them**:
the destinations do not exist yet, and a release should not depend on a channel
nobody is using. [`../RELEASING.md`](../RELEASING.md) has the switch-on steps.

**Two deviations, recorded.** GoReleaser now deprecates `brews:` in favour of
`homebrew_casks:`; staying on `brews:` is deliberate and safe until GoReleaser
v3, because casks are macOS-only in practice (this ships Linux binaries), casks
quarantine unsigned binaries, and the tap's layout is `Formula/`. And the
release workflow needs a `HOMEBREW_TAP_TOKEN` secret with `contents: write` on
the tap — the default `GITHUB_TOKEN` cannot write to another repository.

## 13. UI/UX design system

The rules the prototype arrived at, stated as law.

1. **Saturated colour means a meter reading. Nothing else.** The branch does not
   go green when clean. That vocabulary belongs to the meters, so that anything
   coloured is a number you may need to act on. Exactly three families:
   accent (identity), location (where you are), heat (measurement).
2. **One glyph per meter.** Consumed and unconsumed cells are the *same*
   character in different colours, so they cannot be drawn from different fonts.
   This is the direct fix for F2.
3. **The track is translucent.** U+2592 at ~50 % coverage — a groove the
   terminal background shows through, effective 1.45:1 against `#14191E`. A
   solid track is a slab of paint bolted onto someone's colour scheme.
4. **Two tones per heat level.** A bar is a large colour field; a percentage is
   a few pixels of stroke. Fills ≥3:1 on background and ≥2.5:1 on track;
   text ≥4.5:1. Enforced by a unit test over the palette table.
5. **Numeric fields are padded to their maximum width.** A line that twitches
   sideways when a value crosses 10 % is a line you stop trusting at a glance.
6. **Whitespace groups; one divider separates zones.** 1 column within a group,
   3 between groups, `  │  ` once between identity and numbers.
7. **Dim the path's parents, emphasise its leaf.**
8. **Every number is self-identifying.** The defect that killed the first
   version's third line: two bare durations either side of the meters with
   nothing to distinguish "how long you have been working" from "when your quota
   refills". Fixed by deleting the former and marking the latter `→2h`.
9. **Never wrap. Never fail loudly.**

### 13.1 The fitter

Segments carry `(zone, group, rank, plain_text)`. Width is measured from
**uncolored** text, so adding a colour can never desync the arithmetic.

```
budget = width - padding - margin
drop  while printed(kept) > budget: remove max rank (rank>0), cascade dependents
refill for each dropped, ascending rank: re-insert if it still fits and its
       dependency survives
```

The refill pass is not an optimisation flourish — a plain drop loop leaves whole
columns unused, because the last item removed is usually far larger than the
overflow that forced it. Measured on the prototype: refill recovered 13 of 96
columns in the common case.

### 13.2 Accessibility

- `NO_COLOR` fully honoured; the layout is designed to read without colour,
  because bar *length* already encodes the value redundantly.
- **Green/amber/red is the worst possible ramp for the ~8 % of men with
  red-green deficiency.** **v0.2, not shipped:** `palette = "cvd"` (blue →
  yellow → magenta, luminance-ordered so it also survives greyscale), surfaced
  in `configure`. Redundant length encoding means the shipped default is not
  dangerous — the bar's length carries the value with or without colour — but
  "colourblind users get the broken version" is not acceptable for a tool whose
  pitch is that it renders correctly for everyone, and it is the first thing
  after v0.1. v0.1 ships one palette, `primer`, in a light and a dark variant.
- `ascii` tier is a complete, supported experience, not a punishment.

### 13.3 Companion shell prompt — v0.2, not shipped

**v0.2, not shipped.** `claude-readout prompt zsh` emits a prompt matched to
the status line — same palette, same glyph tier, same `repo/branch` grammar —
so the terminal reads as one surface whether or not Claude is running. Already prototyped. It reuses the
cached capability detection rather than duplicating it, which is the payoff of
making detection a shared, cached service.

## 14. Adoption plan

Each item tied to a barrier rather than a wish.

| Barrier | Answer |
|---|---|
| "It looks broken and I don't know why" | `doctor` (§10) — the wedge |
| "Configuring it is a chore" | **v0.2:** `configure` TUI with live preview. p10k's `configure` and ccstatusline's editor are the single most-praised feature in each; this is table stakes, not innovation. v0.1 answers it with `config edit` writing a fully-commented file in which every line is already the default, plus `config validate` and `config dump` |
| "I have to restart Claude to see a change" | `preview --all-themes --width N` |
| "I don't have a Nerd Font" | `unicode` tier is the *default* and is genuinely good |
| "My terminal is light" | first-class light palette, contrast-verified |
| "Another slow wrapper" | ~2–3 ms, and a p99 < 10 ms budget gated in CI. `doctor` prints the cold and warm cost on the user's own machine, which is more persuasive than a benchmark against someone else's |
| "Will it break my setup?" | `init` backs up `settings.json`; `--dry-run`; clean uninstall |
| Discoverability against 10 rivals | distinctive name + keyword-rich description/topics; `docs/CAPABILITIES.md` as a genuinely citable artefact — the terminal/font compatibility matrix is useful to people who never install the tool, and that is what earns links |
| Trust | MIT; no telemetry, no network at runtime, stated plainly in the README; explicit list of every file read |

**Launch sequence:** ship `render` + `doctor` + `init` + `preview` at v0.1 and
get it correct. `configure` at v0.2. Only then post — to r/ClaudeAI, HN Show HN,
and the `claude-code-status-line` GitHub topic — leading with the *font and
background diagnosis*, not with "I made a status line". The diagnosis is the
story; the status line is the artefact.

**Trademark hygiene:** "Claude" is Anthropic's. The README carries an explicit
"community project, not affiliated with or endorsed by Anthropic" line, as
`claude-hibernate` should too.

## 15. Milestones

| | Scope | Exit criterion | Status |
|---|---|---|---|
| **M0** | Port the prototype to Go: schema, segments, fitter, painter, two palettes, `render` | Byte-identical to the Python reference on golden fixtures; p99 < 10 ms | **done** — 112/112 byte-identical on three OSes |
| **M1** | `caps` — `cmap` parser, OSC 11, `COLORFGBG`, colour depth, glyph tiers | F1 + F2 regression tests green on all three OSes | **done** |
| **M2** | `doctor`, `init`, `preview`, TOML config | `doctor` reproduces §10 on the author's machine | **done** |
| **M3** | GoReleaser, tap, Scoop, winget, `install.sh`, CI matrix | `brew install SteveVitali/tap/claude-readout` works clean | **built and rehearsed**; the live install needs a real tag and a public repo, both of which are deliberate human decisions rather than build steps |
| **M4** | README, `docs/CAPABILITIES.md`, VHS demo, `SKILL.md` | v0.1.0 tagged | **docs done**; the tag is the same human decision as M3 |
| **M5** | `configure` TUI, extra palettes, `cvd`, `prompt` | v0.2.0 | not started |

## 16. Risks

| Risk | Severity | Mitigation |
|---|---|---|
| OSC 11 unavailable to `render` (no tty) | **high** — it is the best signal | Probe in `init`/`doctor` and cache; ladder degrades to `COLORFGBG` → config → dark |
| Font resolution fails on Linux/Windows | medium | Default `unicode` tier needs only `█ ▒ │`, present essentially everywhere; `doctor` says it could not resolve |
| tmux swallows OSC 11 | medium | 250 ms timeout, fall through, and tell the user to pin `appearance` |
| Claude Code changes the stdin schema | medium | Tolerant decoding, every field optional; schema version logged by `doctor` |
| A 12.4k-star incumbent | **high** | Do not compete on features. Compete on the one thing it does not do, and lead with the diagnosis |
| Go deviates from house style | low | Justified in §4; `install.sh` and the tap keep the user-facing install identical |
| Scope creep into a plugin system | medium | `custom` segments are the extension point. No plugin ABI before v1.0 |

---

## Appendix A — measurements from this session

| Measurement | Value | Method |
|---|---|---|
| Monaco symbol coverage | `█ ▒` · `→ ↓` · `◆ ◊` · `─ │ ┌┐└┘├┤┬┴┼` | direct `cmap` parse of `/System/Library/Fonts/Monaco.ttf` |
| Real terminal background | `#14191E` (lum 0.097) | iTerm `Background Color (Dark)` + `AppleInterfaceStyle=Dark`, confirmed by user |
| Misleading config value | `Background Color` = `#F9F9F9` | the key a naive detector reads |
| Correct runtime signal | `COLORFGBG=15;0` → dark | environment |
| bash noop | 1 ms | 20 runs |
| python3 + imports | 21 ms | 20 runs |
| Python prototype, warm | 24 ms | 20 runs |
| Prototype logic alone | ~3 ms | difference |
| Width-invariant sweep | 604 renders, 0 overflow, 0 wraps | widths 50–200 × 4 states |
| Track contrast, rendered | 1.45:1 vs `#14191E` | U+2592 at 50 % coverage |
| Fill vs track separation | 3.64–4.84:1 | all three heat levels |
