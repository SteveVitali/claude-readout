// Package render composes the pipeline: payload plus capabilities in, one line
// of ANSI out (§5.2). Every stage it calls is pure, so this function is the
// only thing a test needs to drive the entire visual design.
package render

import (
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/schema"
	"github.com/SteveVitali/claude-readout/internal/segment"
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
	// Padding is the host's statusLine.padding, which it applies on both sides.
	Padding int
	// Config is the resolved configuration (§8). Its zero value means the
	// built-in defaults, so a caller that has no config layer — a test, a
	// benchmark — still renders the reference line rather than a blank one.
	Config config.Resolved
	// Commands runs `custom` segments' commands (§8). nil renders them as
	// nothing, which is what every pure caller wants.
	Commands segment.Commands
}

// Line renders the status line. It never returns a string containing a
// newline: wrapping is the one unrecoverable visual failure.
func Line(in Input) string {
	cfg := in.Config
	if cfg.Preset == "" {
		cfg = config.Default()
	}
	segs := segment.Build(segment.Sources{
		Payload:  in.Payload,
		Git:      in.Git,
		Renewal:  in.Renewal,
		Now:      in.Now,
		Home:     in.Home,
		Commands: in.Commands,
	}, cfg.Style(in.Caps), cfg.Segments)
	opts := cfg.LayoutOptions(in.Caps)
	return layout.Join(layout.Fit(segs, layout.Budget(in.Caps.Width, in.Padding, opts), opts), opts)
}
