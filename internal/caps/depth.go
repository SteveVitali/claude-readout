package caps

import (
	"strings"

	"github.com/SteveVitali/claude-readout/internal/paint"
)

// §6.2's ladder: how much colour this terminal can render.
//
// Unlike the background, every rung here is an environment variable, so the
// whole ladder is answerable from `render` with no tty, no cache and no
// syscall. That is the reason it is short and the reason it is trusted.

// DepthSource names the rung that answered. `doctor` prints it, because
// "colour is off" and "colour is off *because TERM is unset*" are different
// conversations.
type DepthSource string

const (
	DepthFromNoColor   DepthSource = "NO_COLOR"
	DepthFromConfig    DepthSource = "config theme.color_depth"
	DepthFromEnv       DepthSource = EnvColorDepth
	DepthFromColorTerm DepthSource = "COLORTERM"
	DepthFromTerm      DepthSource = "TERM"
	DepthFromTermDumb  DepthSource = "TERM is dumb or unset"
)

// detectDepth walks §6.2 rungs 3-5. Rungs 1 and 2 — NO_COLOR and an explicit
// pin — are applied by the caller, because NO_COLOR outranks everything and a
// pin outranks everything else.
func detectDepth(env Env) (Depth, DepthSource) {
	if v, ok := env("COLORTERM"); ok {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "truecolor", "24bit":
			return TrueColor, DepthFromColorTerm
		}
	}
	term, ok := env("TERM")
	term = strings.ToLower(strings.TrimSpace(term))
	if strings.Contains(term, "256color") {
		return Depth256, DepthFromTerm
	}
	// The spec is deliberate about `unset` here: a terminal that will not say
	// what it is gets no colour rather than a guess. It is also the rung most
	// likely to surprise someone, because a status line is spawned by another
	// program and can inherit an environment stripped of TERM — which is
	// exactly why the rung reports itself and why config outranks it.
	if !ok || term == "" || term == "dumb" {
		return NoColor, DepthFromTermDumb
	}
	return Depth16, DepthFromTerm
}

// PaintMode is how the painter renders this depth. It is the one place the
// detection vocabulary and the ANSI vocabulary meet.
func (d Depth) PaintMode() paint.Mode {
	switch d {
	case TrueColor:
		return paint.TrueColor
	case Depth256:
		return paint.Indexed256
	case Depth16:
		return paint.Indexed16
	}
	return paint.Off
}
