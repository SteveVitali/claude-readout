# Terminal and font capabilities

What a terminal can actually do, how you find out, and what `claude-readout`
does with the answer.

This document is meant to be useful to people who never install this tool. If
you are writing anything that draws to a terminal — a status line, a progress
bar, a TUI — the two questions below are the ones that decide whether it looks
right on someone else's machine, and neither has a good default answer.

1. **Which glyphs can the configured font actually draw?** Not "is this a Nerd
   Font", not "is the terminal modern" — which codepoints does the font file
   map. A missing glyph is not a blank: the terminal silently substitutes
   another font at a different advance width, and a bar built from two block
   characters comes out jagged.
2. **What colour is the background?** Not what the config file said at install
   time — what is on the screen right now. Terminals lie about this in
   interesting ways, and light-background users are the ones who pay.

Everything here is reproducible on your own machine with `claude-readout
doctor`, which prints the evidence for every line rather than a verdict.

---

## 1. Background detection

Five rungs, first hit wins. `claude-readout` walks them in this order (SPEC
§6.1); the reasoning generalises to anything else that needs the answer.

| Rung | Signal | Fidelity | Available to a non-tty process? |
|---|---|---|---|
| 1 | explicit configuration (`theme.appearance`) | exact, by definition | yes |
| 2 | **OSC 11 query** — write `ESC ] 11 ; ? BEL`, read `ESC ] 11 ; rgb:RRRR/GGGG/BBBB` | **highest** — it is the colour on screen | **no** — needs a tty |
| 3 | `COLORFGBG` | coarse (a palette index), but published at runtime | yes |
| 4 | the terminal's own configuration file | exact when correct, and it is not always correct | yes |
| 5 | assume dark | — | yes |

**The trap in rung 4, in full.** iTerm2 profiles carry both a `Background
Color` and a `Background Color (Dark)`. With macOS in Dark mode the second key
is what is on screen, and the first is a stale value from whenever the profile
was made. Read the obvious key and you conclude `light` for a terminal whose
actual background is `#14191E` (relative luminance 0.097), then paint dark text
onto it. The correct read requires the variant key *and* `AppleInterfaceStyle`
to know which variant is live. Meanwhile `COLORFGBG=15;0` — rung 3, the coarse
one — was correct the whole time.

That is the general lesson, and it is why the ladder is ordered the way it is:
**a runtime signal from the terminal outranks a configuration file about the
terminal.**

**The trap in rung 2.** A status line spawned by Claude Code has no tty, so it
cannot run the OSC 11 query at all. `claude-readout` handles this by probing in
`doctor`, `init` and `theme probe` — commands you run yourself, from a terminal
— and caching the answer for 24 hours, which `render` then reads. Any tool with
a non-interactive hot path needs some version of this split.

**Multiplexers.** Inside tmux or screen, OSC 11 may be swallowed, or answered by
the multiplexer rather than the host terminal. The query is issued with a 250 ms
timeout and falls through on silence. `doctor` reports when it is inside a
multiplexer and recommends pinning the appearance explicitly.

### Per-terminal

`✓ read` means `claude-readout` parses that file today; `not parsed` records a
deliberate decision, with the reason.

| Terminal | OSC 11 | Config file read for background | Font read from | Notes |
|---|---|---|---|---|
| iTerm2 | ✓ | ✓ `~/Library/Preferences/com.googlecode.iterm2.plist`, **including the `(Dark)`/`(Light)` variant keys**, gated on `AppleInterfaceStyle` | ✓ same plist | the motivating bug |
| Terminal.app | ✗ (no reply) | ✓ macOS appearance via `.GlobalPreferences.plist` | platform default | its background lives in an archived `NSColor` blob; the OS-level appearance is coarser but honest |
| kitty | ✓ | ✓ `kitty.conf` (`background`) | ✓ `kitty.conf` (`font_family`) | sets `COLORTERM` |
| Ghostty | ✓ | ✓ `ghostty/config` (`background`) | ✓ same (`font-family`) | |
| Alacritty | ✓ | ✓ `alacritty.toml` (`[colors.primary] background`) | ✓ same (`[font.normal] family`) | |
| WezTerm | ✓ | **not parsed** | **not parsed** | `.wezterm.lua` is a program, not a config file. Executing a user's Lua to learn a colour is not a trade this makes |
| VS Code integrated | ✓ | n/a (the theme is the editor's) | **not read** | `terminal.integrated.fontFamily` is not read; the glyph measurement falls back to the platform default font |
| Windows Terminal | ✓ | **not parsed** | ✓ `settings.json` (`profiles.defaults.font.face`) | resolving a scheme *name* through its theme tables is real work that has not been done; it answers OSC 11, which is better anyway |
| GNOME Terminal / Konsole | ✓ | Konsole publishes `COLORFGBG` (rung 3) | fontconfig | |
| Linux console, `TERM=dumb` | ✗ | — | — | `ascii` tier, 16 colours or none |

Config files are searched at `$XDG_CONFIG_HOME/<dir>/<file>`, then
`~/.config/<dir>/<file>`, then `~/.<dir>/<file>`.

---

## 2. Colour depth

| Rung | Signal | Result |
|---|---|---|
| 1 | `NO_COLOR` set to **any** value | `none` — non-negotiable, per [no-color.org](https://no-color.org) |
| 2 | `theme.color_depth` in config | as pinned |
| 3 | `COLORTERM` is `truecolor` or `24bit` | `truecolor` |
| 4 | `TERM` contains `256color` | `256` |
| 5 | `TERM` is `dumb` or unset | `none` |
| 6 | otherwise | `16` |

Palettes are authored once in 24-bit and quantised down — truecolor → xterm-256
by nearest neighbour in the 6×6×6 cube plus the greyscale ramp, and 256 → 16
through a hand-pinned map so that the heat ramp stays green/amber/red instead of
drifting into whatever is numerically closest.

**Two honest results of that design**, both measured and both held in place by
unit tests:

- The light palette's amber fill measures **2.46:1** against its own rendered
  track in truecolor and **2.19:1** at 256 colours, against a design rule of
  2.5:1. The cube's nearest amber is brighter than the authored colour and its
  nearest track is brighter still, so the pair converges. It is not dangerous —
  bar *length* encodes the value redundantly — but it is a real shortfall,
  recorded rather than waived, and pinned by a test so it cannot get worse.
- At 256 colours and below, the dark palette's accent colour and its danger
  text quantise to the **same index**. Authoring once and quantising down makes
  that inevitable at low depth; weight (bold) is what keeps them apart.

Contrast targets, for anyone designing a similar thing: text ≥ 4.5:1 against the
background, a large fill ≥ 3:1 against the background and ≥ 2.5:1 against the
track it sits in. A meter track drawn as U+2592 at ~50% coverage is a *blend* of
the track colour and the terminal background, so it must be measured composited
— against `#14191E` that is 1.46:1, i.e. a groove rather than a slab.

---

## 3. Glyph coverage — measuring, not guessing

The tier is chosen by parsing the `cmap` table of the resolved font file
directly (formats 4 and 12) and testing the exact codepoints each tier needs.
That parser is a few hundred lines of Go and needs no dependency at all.

### What each tier requires

| Tier | Meter | Divider | Required codepoints |
|---|---|---|---|
| `ascii` | `########=-----` | `\|` | *(none — which is what makes it the floor)* |
| `unicode` **(default)** | `████████▒▒▒▒▒▒` | `│` | U+2588, U+2592, U+2502 |
| `extended` | `████████▋░░░░░` | `│` | U+2588, U+2592, U+2502, U+258F…U+2589 (the eighth-blocks), U+2591 |
| `nerdfont` | as `extended`, plus icons | powerline | U+2588, U+2592, U+2502, U+258F…U+2589, U+2591, U+E0A0, U+E0B0, U+E0B1, U+F219, U+F407 |

The gate is deliberately exactly those codepoints and no more. The punctuation
the line also uses (`◆ · … − → › ‹ ─`) predates Unicode's block-drawing range
and is present in every font that has any of it; a stricter gate would demote a
perfectly good terminal to `ascii` over a missing guillemet. Those extra
codepoints are reported per-glyph by `doctor` instead, which is where a font
with a real hole in it should surface.

### Measured fonts

Parsed from the checked-in character-map fixtures
(`internal/caps/testdata/fonts/`, see its `PROVENANCE.md`), and re-derived by
the test suite on any machine that has the source fonts installed:

| Font | Codepoints mapped | `cmap` format | Highest tier it supports |
|---|---|---|---|
| Monaco (macOS system) | 1,624 | 4 | **`unicode`** |
| Cascadia Code | 1,863 | 4 | `extended` |
| DejaVu Sans Mono | 3,259 | 4 | `extended` |
| Cascadia Code NF (nerd-font build) | 11,652 | 12 | `nerdfont` |

**Monaco is the whole argument.** It maps U+2588 and U+2592 and U+2502 — and
none of the eighth-blocks, and not U+2591. A tool that draws its bar as `█` plus
`░` on a Monaco terminal is asking the terminal to composite two fonts at two
advance widths, and the result is visibly ragged with nothing to explain why.
Hence two design rules that follow directly from the measurement:

- **One glyph per meter.** Consumed and unconsumed cells are the *same*
  character in different colours, so they cannot be drawn from different fonts.
- **`unicode` is the default tier, and it needs only `█ ▒ │`** — three
  characters present in effectively every monospace font shipped in the last
  thirty years, Monaco included.

### Font resolution, per platform

| OS | How the family is found | How the file is found |
|---|---|---|
| macOS | the terminal's own config (iTerm2 plist, `kitty.conf`, …), else the platform default | scan `~/Library/Fonts`, `/Library/Fonts`, `/System/Library/Fonts`, `/System/Library/Fonts/Supplemental` |
| Linux | `fc-match` (which knows the aliases and the user's fontconfig rules), with the terminal's config as the family hint | `fc-match` returns the path; else scan `~/.local/share/fonts`, `~/.fonts`, `/usr/local/share/fonts`, `/usr/share/fonts` |
| Windows | Windows Terminal `settings.json` | scan `%LOCALAPPDATA%\Microsoft\Windows\Fonts`, then `%WINDIR%\Fonts` |

`fc-match` is the only subprocess this axis runs, only on Linux, with a 2-second
timeout so that a font cache being rebuilt degrades the measurement instead of
stalling the command.

**When resolution fails, the answer is `unicode`, not `ascii`.** An unresolvable
font is an unknown, and the tier that needs only three near-universal characters
is the right thing to assume about an unknown.

---

## 4. Width

`render` has no tty, so stdout cannot be measured. `layout.width` in config,
then `CLAUDE_READOUT_WIDTH`, then `COLUMNS`, then `ioctl(TIOCGWINSZ)` on
`/dev/tty` (which works in some hosts and not others), then 100 — always less
Claude Code's configured `padding`, which it applies on both sides, and a
four-column safety margin.

A wrong width is the difference between an elegant line and a wrapped one, so
`doctor` reports which rung answered and what the resulting budget is.

---

## 5. Reproducing all of this

```bash
claude-readout doctor
```

Every line names its evidence and its consequence. Real output, on macOS 14 in
iTerm2 with the terminal font set to Monaco — the machine the two founding bugs
came from:

```
Terminal
  program              iTerm.app 3.6.5      (TERM=xterm-256color) ok
  colour depth         truecolor            (COLORTERM=truecolor) ok
  background           dark                                       ok
    via                COLORFGBG
    note               The OSC 11 query got no answer (no terminal available
                       to probe), so the rungs below it were used. Detection
                       is attempted with a 250ms timeout and falls through
                       rather than waiting.
  width                100 (default)                              warn
    note               No tty available to measure. Set layout.width if your
                       window is not ~100 columns.

Font  Monaco  (/System/Library/Fonts/Monaco.ttf)
  U+2588 FULL BLOCK        present    ok
  U+2592 MEDIUM SHADE      present    ok
  U+2502 BOX VERTICAL      present    ok
  U+258F..U+2589 eighths   MISSING    -> tier "extended" unavailable
  U+2591 LIGHT SHADE       MISSING    -> tier "extended" unavailable
  U+E0A0 powerline branch  MISSING    -> tier "nerdfont" unavailable
  U+E0B0 powerline cap     MISSING    -> tier "nerdfont" unavailable
  U+E0B1 powerline thin    MISSING    -> tier "nerdfont" unavailable
  U+F219 nerd model icon   MISSING    -> tier "nerdfont" unavailable
  U+F407 nerd PR icon      MISSING    -> tier "nerdfont" unavailable
  U+25C6 BLACK DIAMOND     present    ok
  ...
  selected tier        unicode                                    ok
    via                font measurement (cached)

Render
  cold                 22.0ms                                     ok
    note               Longer than the 10.0ms budget, but this is the first
                       render of a session: every external answer is being
                       paid for and then cached. The row below is what the
                       rest of them cost.
  warm                 0.1ms                                      ok
  widest output        217 cols at width=auto(100)  -> 3 shortened, 9 dropped ok
```

`claude-readout doctor --json` emits the same findings as structured data —
each one an `id`, a `label`, the `value` it found, a `status`, the `evidence`
that produced it, the `details` that say what it means, an optional `fix`, and
the `silence` key that turns it off — which makes it usable as a CI gate. The
exit status is non-zero when the report contains an error.

Two notes on reading the output:

- `doctor` **writes** the caches it reports. That is the point of running it —
  it is how a `render` process with no terminal gets a real answer — but it is a
  side effect worth knowing about.
- On Windows, paths in the report are printed with **forward slashes**,
  including in `--json` values. Claude Code routes the status line command
  through Git Bash when it is installed, Git Bash eats unquoted backslashes, and
  so the command `init` writes must use forward slashes. A report that tidied
  them back into backslashes would be describing a command that does not work.

To see the consequences rather than the measurements:

```bash
claude-readout preview --all-themes            # light and dark
claude-readout preview --glyphs ascii          # what a font without blocks gets
claude-readout preview --width 60 --width 160  # the fitter under pressure
```

---

*Part of [claude-readout](https://github.com/SteveVitali/claude-readout).
Community project, not affiliated with or endorsed by Anthropic.*
