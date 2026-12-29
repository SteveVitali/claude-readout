---
name: claude-readout
description: "Diagnose and set up the Claude Code status line: what the terminal and font can actually render, why it looks wrong, and how to fix it"
inputs:
  - name: mode
    required: true
    description: "'doctor' (diagnose the terminal, font, config and install), 'init' (install the status line, backing up settings.json), 'preview' (draw it without restarting Claude Code), 'config' (inspect or edit configuration), 'theme' (palettes and the background probe)."
---

# claude-readout

> **Claude Code specific.** This skill drives the `claude-readout` binary, which
> renders Claude Code's status line. It reads `~/.claude/settings.json` and the
> terminal's own configuration; it is otherwise repo- and company-agnostic.

A status line looks broken for reasons the user cannot see: the font does not
have the glyphs it is being asked to draw, the terminal's background is the
opposite of what the tool assumed, or the line is being drawn wider than the
window. `claude-readout` measures all three and says so. The CLI is
`claude-readout`, installed on PATH.

## Recommended procedure

1. **Always start with `doctor`.** It is the diagnosis, and it prints evidence
   rather than verdicts — the font it tested and where, the rung of the
   background ladder that answered, the width it will draw to and why. Most
   questions are answered by reading it out loud.
2. **`init` is the only command that changes anything.** Run `init --dry-run`
   first and show the user what it would do. `init` backs up
   `~/.claude/settings.json` before touching it and changes only the
   `statusLine` entry.
3. **After any config change, use `preview`, not a Claude Code restart.**
   `preview` draws the real line from built-in sample sessions, immediately.
4. **`init --uninstall` removes the entry; it does not restore a predecessor.**
   It deletes `statusLine` from `~/.claude/settings.json` — after backing the
   file up, and only if the configured status line is this program's (`--force`
   overrides). `settings.json.bak` is written **once**, the first time this
   program touches the file, so it always holds the configuration from before
   the first `init` — an uninstall does not overwrite it. Uninstall does not
   put the previous status line back; it removes this one and leaves the
   backup for the user to restore from. It deliberately leaves the config file
   and the cache directory in place.

## Command reference

```bash
claude-readout doctor [--json] [--fix] [--dry-run] [--payload FILE|-]
claude-readout init [--dry-run] [--force] [--json] [--uninstall]
claude-readout preview [--all-themes] [--width N]... [--glyphs TIER] [--state NAME]
claude-readout theme list | show [palette] [--appearance light|dark] | probe [--no-cache]
claude-readout config path | edit | validate | dump
claude-readout render          # the hot path; reads the payload on stdin
claude-readout version [--json]
claude-readout completion bash | zsh | fish | powershell
```

Global flags: `--config <file>`, `--no-color`.

Key semantics:

- **`doctor` exits non-zero when the report contains an error**, so it works as
  a CI gate; `--json` emits every finding with its id, evidence, consequence,
  severity and the config key that silences it.
- **`doctor --fix`** applies the safe remediations only. It deliberately will
  *not* patch Claude Code's `settings.json` — installing the status line is
  `init`'s job, and it should be something the user asked for.
- **`doctor` and `init` write the caches they report.** That is the point: the
  OSC 11 background query and the font measurement need a terminal, and
  `render` is spawned without one, so it reads the cache these leave.
- **`preview` does not run `custom` segments**, on purpose.
- **`--glyphs`, `--width` and `--all-themes` vary one axis each**, so a user can
  see what someone else's terminal would get.

## Diagnosing the common complaints

| Complaint | What to check in `doctor` | Fix |
|---|---|---|
| "The bar looks jagged / has boxes in it" | the **Font** block — which codepoints are MISSING, and the selected tier | nothing, usually: the tier already degraded correctly. If they pinned `theme.glyphs` to something their font cannot draw, unpin it |
| "The colours are unreadable / it's painting dark on dark" | **background** and its `via` row | if `via` is a config file or the default, run `claude-readout theme probe` from their terminal; if they are in tmux, pin `theme.appearance` in config |
| "The line wraps" | **width** — which rung answered, and the widest-output row | set `layout.width` to their real terminal width |
| "Something disappears / is cut when my window is narrow" | the widest-output row — how many pieces were shortened and dropped | that is the fitter working. Change what gives first: a segment's `rank`, `[layout] overflow` and `shrink_rank`, `[meter] context_min_cells`, `min_width` on `path` and `git`. The README's *When the window is narrow* has the table. Check the result with `preview --width N` |
| "It looked different before I upgraded to 0.2" | — | `preset = "classic"` restores the 0.1 line, including for a config that lists its own segments |
| "Nothing shows up at all" | **statusLine.command** under Claude Code | `claude-readout init`; on Windows check the path uses forward slashes |
| "It's slow" | the **Render** rows | `cold` exceeding 10 ms is expected — that is the first render of a session paying for the answers it then caches. `warm` is the number that matters |

## Configuration

TOML at `${XDG_CONFIG_HOME:-~/.config}/claude-readout/config.toml`, plus an
optional project-level `.claude-readout.toml`. `claude-readout config edit`
writes a fully-commented starter file with every line at its default;
`claude-readout config validate` reports problems located by file and key; and
`claude-readout config dump` prints the fully-resolved result.

Precedence, lowest to highest: built-in defaults → the named preset → the user
file → the project file → the environment → flags. The four capability axes
(appearance, colour depth, glyph tier, width) are the exception — a value pinned
in config outranks the environment, because detection is a default, not a cage.

Segment kinds: `model`, `path`, `git`, `pr`, `context`, `cost`, `rate_limit`,
`renew`, `custom`. `custom` shells out to any command with a hard timeout and a
cache TTL, and is the supported extension point.

## Caveats

- **`render` has no terminal.** Everything that needs one — the OSC 11
  background query, the font `cmap` read — happens in `doctor`, `init` and
  `theme probe`, and is cached (24 hours for the background, a week for the
  tier). If a user changes terminal theme or font, re-run `init`.
- **tmux and screen may swallow OSC 11.** The probe times out after 250 ms and
  falls through; `doctor` says when it is inside a multiplexer.
- **Windows Terminal's colour scheme, WezTerm's `.wezterm.lua` and VS Code's
  font setting are not read.** All three answer OSC 11.
- **Never edit `~/.claude/settings.json` by hand for this.** Use `init`, which
  backs it up and touches only the `statusLine` entry.
- The binary makes **no network requests, ever**. A `custom` segment runs
  whatever command the user configured, which is the user's business.

## More

`README.md` for the user-facing overview, `docs/CAPABILITIES.md` for the
terminal and font matrix, `docs/ARCHITECTURE.md` for the design and the reasoning.

Community project. Not affiliated with or endorsed by Anthropic.
