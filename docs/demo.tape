# VHS tape (https://github.com/charmbracelet/vhs) for the README demo GIF.
#
# Render from the repo root:
#
#   vhs docs/demo.tape
#
# It records against the sandbox built by scripts/demo-env.sh — a throwaway
# HOME with a throwaway ~/.claude in it — so nothing here touches the real
# Claude Code install, the real config directory or the real cache. The binary
# it demonstrates is built from this checkout, not from PATH.
#
# The measurements in the recording are of the terminal VHS itself provides,
# which is the point: `doctor` reports the machine it is actually run on.

Output docs/demo.gif

Set Shell bash
Set FontSize 13
Set Width 1440
Set Height 1080
Set Padding 14
Set Theme "Catppuccin Mocha"
Set TypingSpeed 30ms

Hide
Type "source scripts/demo-env.sh"
Enter
Sleep 5s
Type "clear"
Enter
Sleep 1s
Show

# 1. What can this terminal actually do? The diagnosis is the product: every
#    line names its evidence and its consequence. Note the font block, and the
#    status line Claude Code is not running yet.
Type "claude-readout doctor"
Enter
Sleep 11s

Hide
Type "clear"
Enter
Sleep 1s
Show

# 2. Install it. The report scrolls past; the last lines are the point — and
#    settings.json was backed up before one key in it moved.
Type "claude-readout init"
Enter
Sleep 8s
Type "ls -1 ~/.claude"
Enter
Sleep 4s

Hide
Type "clear"
Enter
Sleep 1s
Show

# 3. The payoff: both palettes at once, and a font without block characters,
#    all without restarting Claude Code.
Type "claude-readout preview --all-themes --width 100"
Enter
Sleep 10s
Type "claude-readout preview --glyphs ascii --width 100 --state pressure"
Enter
Sleep 7s

Hide
Type "clear"
Enter
Sleep 1s
Show

# 4. The same session in narrower and narrower windows. Bars and names shorten
#    before anything goes, and the model and its effort never do.
Type "claude-readout preview --state pressure --width 160 --width 120 --width 80 --width 50"
Enter
Sleep 9s

Hide
Type 'rm -rf "$DEMO_HOME"'
Enter
Sleep 1s
