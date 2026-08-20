#!/bin/sh
# Sandbox for the README demo GIF. Source it, do not run it:
#
#   . scripts/demo-env.sh
#
# docs/demo.tape sources this before recording so that `vhs docs/demo.tape`
# records against a throwaway HOME with a throwaway Claude Code install —
# never the real `~/.claude`, never the real config or cache directories, and
# never a prompt with a real username in it. Everything it creates lives under
# one temporary directory.
#
# Leaves DEMO_HOME set; `rm -rf "$DEMO_HOME"` when you are done.

DEMO_HOME="$(mktemp -d)"
export DEMO_HOME

# Build the binary being demonstrated from this checkout, so the GIF always
# shows the code in the tree rather than whatever is installed on PATH. This
# happens *before* HOME moves, so it uses the real module cache instead of
# re-downloading the world into the sandbox.
mkdir -p "$DEMO_HOME/.local/bin"
go build -o "$DEMO_HOME/.local/bin/claude-readout" ./cmd/claude-readout || return 1

export HOME="$DEMO_HOME"
export XDG_CONFIG_HOME="$DEMO_HOME/.config"
export XDG_CACHE_HOME="$DEMO_HOME/.cache"
export PATH="$DEMO_HOME/.local/bin:$PATH"
# A prompt with nothing personal in it, and no colour to fight the recording.
export PS1='$ '
unset PROMPT_COMMAND

# Do not let the *recording* machine's terminal identity leak into the
# sandbox: the report should describe the terminal VHS actually provides, not
# claim to be the iTerm2 window that launched it.
unset TERM_PROGRAM TERM_PROGRAM_VERSION ITERM_SESSION_ID ITERM_PROFILE
unset COLORFGBG KITTY_WINDOW_ID GHOSTTY_RESOURCES_DIR ALACRITTY_WINDOW_ID
unset WEZTERM_EXECUTABLE TMUX

mkdir -p "$XDG_CONFIG_HOME" "$XDG_CACHE_HOME" "$DEMO_HOME/.claude" \
  "$DEMO_HOME/src/claude-readout"

# A plausible Claude Code install for `init` to work on: a settings file with
# no status line configured yet, plus another key `init` must leave untouched.
cat >"$DEMO_HOME/.claude/settings.json" <<'JSON'
{
  "theme": "dark",
  "includeCoAuthoredBy": false
}
JSON

cd "$DEMO_HOME/src/claude-readout" || return 1
