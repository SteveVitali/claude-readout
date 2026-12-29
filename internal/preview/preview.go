// Package preview draws the status line without Claude Code (§9, §14).
//
// The barrier it answers is "I have to restart Claude to see a change": a
// status line is a program somebody else invokes, so every experiment with it
// normally costs a restart and a wait for a UI event. Here the same pipeline
// is driven from built-in sessions, at whatever width, palette and glyph tier
// the user wants to compare — with nothing read from the machine but the
// configuration itself.
package preview

import (
	"fmt"
	"io"
	"strings"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/sample"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

// Options is one `preview` invocation.
type Options struct {
	// Config is the resolved configuration, so a preview shows this user's
	// segments and meters rather than the defaults.
	Config config.Resolved
	// Caps is what detection settled on: the baseline every variant starts
	// from, with the flags applied over it.
	Caps caps.Caps
	// Sessions are the states to draw, in order.
	Sessions []sample.Session
	// Variants are the capability combinations to draw them in — one group
	// each. Never empty: a preview with no flags has exactly one.
	Variants []Variant
}

// A Variant is one set of capabilities to draw every session in: the group
// heading of the output, and the whole of what `--all-themes`, `--width` and
// `--glyphs` vary.
type Variant struct {
	Palette    string
	Appearance caps.Appearance
	Tier       caps.Tier
	Width      int
}

// capsOver applies this variant to the detected baseline: the three axes a
// flag can vary, and everything else — the colour depth above all — left as
// this terminal actually is.
func (v Variant) capsOver(c caps.Caps) caps.Caps {
	c.Appearance, c.Tier, c.Width = v.Appearance, v.Tier, v.Width
	return c
}

// Label is the group heading: everything that distinguishes this variant from
// the next one, plus the budget the fitter is working to — which is the number
// that explains why a segment went missing.
func (v Variant) Label(o layout.Options) string {
	return fmt.Sprintf("%s · %s · %s · width %d (budget %d)",
		v.Palette, v.Appearance, v.Tier, v.Width, layout.Budget(v.Width, 0, o))
}

// Write draws the preview.
//
// The rendered line is printed alone on its own line, unindented and
// unprefixed. That is deliberate and it is the whole point of the command: a
// label in front of the line would move it, and "does this fit in my terminal"
// is a question a shifted line answers wrongly.
func Write(w io.Writer, o Options) {
	for i, v := range o.Variants {
		if i > 0 {
			fmt.Fprintln(w)
		}
		c := v.capsOver(o.Caps)
		painter := paint.Painter{Mode: c.Depth.PaintMode()}
		muted := theme.For(c.Appearance).Muted

		fmt.Fprintln(w, painter.Paint(v.Label(o.Config.LayoutOptions(c)), muted))
		for _, s := range o.Sessions {
			fmt.Fprintln(w)
			fmt.Fprintln(w, painter.Paint(fmt.Sprintf("  %s — %s", s.Name, s.Description), muted))
			fmt.Fprintln(w, Line(o.Config, c, s))
		}
	}
}

// Line renders one session at one set of capabilities.
//
// Custom segments are deliberately not run (§8): a preview is something a user
// types repeatedly while they tune a config, and running their own commands on
// every keystroke would make an inspection command into an actuator. They
// render as nothing, which is also what `doctor`'s timing pipeline does.
func Line(cfg config.Resolved, c caps.Caps, s sample.Session) string {
	return render.Line(render.Input{
		Payload: s.Payload,
		Git:     s.Git,
		Renewal: s.Renewal,
		Now:     sample.Now,
		Home:    sample.Home,
		Caps:    c,
		Config:  cfg,
	})
}

// Variants builds the group list from the flags.
//
// The three axes are independent, so the result is their cross product in a
// fixed order — palette and appearance outermost, then width, then the tier —
// which keeps `--all-themes --width 80 --width 120` readable as two themes of
// two widths rather than as four unrelated lines.
func Variants(palettes []string, appearances []caps.Appearance, widths []int, tier caps.Tier) []Variant {
	var out []Variant
	for _, p := range palettes {
		for _, a := range appearances {
			for _, width := range widths {
				out = append(out, Variant{Palette: p, Appearance: a, Tier: tier, Width: width})
			}
		}
	}
	return out
}

// AllThemes is `--all-themes`: every palette this build has, in both
// appearances. v0.1.0 ships one palette, so today that is the light and the
// dark of it — which is the comparison the flag exists for.
func AllThemes() ([]string, []caps.Appearance) {
	return theme.Palettes(), []caps.Appearance{caps.Dark, caps.Light}
}

// ParseState resolves `--state`. The error names every state rather than only
// rejecting the one given, because the set is short and a user who typed the
// wrong one wants the list.
func ParseState(name string) (sample.Session, error) {
	if s, ok := sample.Find(name); ok {
		return s, nil
	}
	return sample.Session{}, fmt.Errorf("unknown state %q; this build has %s",
		name, strings.Join(sample.Names(), ", "))
}

// ParseTier resolves `--glyphs`.
func ParseTier(name string) (caps.Tier, error) {
	if t, ok := caps.ParseTier(name); ok {
		return t, nil
	}
	names := make([]string, 0, len(caps.Tiers()))
	for _, t := range caps.Tiers() {
		names = append(names, string(t))
	}
	return "", fmt.Errorf("unknown glyph tier %q; want one of %s",
		name, strings.Join(names, ", "))
}
