// Package render composes the pipeline: payload plus capabilities in, one line
// of ANSI out (§5.2). Every stage it calls is pure, so this function is the
// only thing a test needs to drive the entire visual design.
package render

import (
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/schema"
	"github.com/SteveVitali/claude-readout/internal/segment"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

// Input is everything the line is a function of. Nothing in here is read from
// the ambient process: the clock, the home directory and the terminal's
// capabilities are all arguments, which is what makes the golden corpus
// reproducible on any machine.
type Input struct {
	Payload schema.Payload
	Git     git.State
	// Renewal is nil when the subscription renewal date is unknown.
	Renewal *int
	// Now is epoch seconds. Reset countdowns are the only wall-clock-dependent
	// output; this is the seam that pins them.
	Now  float64
	Home string
	Caps caps.Caps
	// Padding is the host's statusLine.padding, subtracted from the budget.
	Padding int
}

// Line renders the status line. It never returns a string containing a
// newline: wrapping is the one unrecoverable visual failure.
func Line(in Input) string {
	style := segment.Style{
		Caps:    in.Caps,
		Palette: theme.For(in.Caps.Appearance),
		Painter: paint.Painter{Enabled: in.Caps.Depth != caps.NoColor},
	}
	segs := segment.Build(segment.Sources{
		Payload: in.Payload,
		Git:     in.Git,
		Renewal: in.Renewal,
		Now:     in.Now,
		Home:    in.Home,
	}, style)
	return layout.Join(layout.Fit(segs, layout.Budget(in.Caps.Width, in.Padding)))
}
