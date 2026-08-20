package doctor

import (
	"fmt"
	"strings"

	"github.com/SteveVitali/claude-readout/internal/caps"
)

// terminal is §6's four axes, each reported with the rung that answered.
//
// Every one of these is a guess that can be wrong — that is what a ladder is —
// so the rung is not a footnote, it is the finding. "dark" is unarguable;
// "dark, from COLORFGBG" is something a user can look at and say *no, that is
// stale*, which is the only way a wrong answer ever gets corrected.
func (d Deps) terminal(detected caps.Detection, probe probeResult, w writer) Section {
	findings := []Finding{d.program()}
	if detected.Multiplexer != "" {
		findings = append(findings, d.multiplexer(detected, probe, w))
	}
	findings = append(findings,
		d.colourDepth(detected),
		d.background(detected, probe, w),
		d.width(detected, w),
	)
	return Section{Title: "Terminal", Findings: findings}
}

func (d Deps) program() Finding {
	f := Finding{ID: "terminal.program", Label: "program", Status: OK}
	program, _ := d.Env("TERM_PROGRAM")
	term, _ := d.Env("TERM")
	if program == "" {
		program = "unknown"
	}
	if version, ok := d.Env("TERM_PROGRAM_VERSION"); ok && version != "" {
		program += " " + version
	}
	f = f.withValue("%s", program).withEvidence("TERM=%s", termOrUnset(term))
	if term == "" {
		f = f.note("TERM is not set. A status line inherits its environment from whatever " +
			"spawned it, so this is the likeliest thing to be different when `render` runs.")
	}
	return f
}

func termOrUnset(term string) string {
	if term == "" {
		return "(unset)"
	}
	return term
}

// multiplexer is §7.2's known-hard case, said out loud.
//
// Inside tmux or screen an OSC 11 query may be swallowed, or answered by the
// multiplexer rather than by the terminal it is running in — so even a
// successful probe is a weaker fact here than it is anywhere else, and the
// recommendation is the same either way: pin it.
func (d Deps) multiplexer(detected caps.Detection, probe probeResult, w writer) Finding {
	name := detected.Multiplexer
	f := Finding{ID: "terminal.multiplexer", Label: "multiplexer"}.
		withValue("%s", name).withEvidence("%s", multiplexerEvidence(d.Env, name))

	f = f.warn("theme.appearance",
		"OSC 11 may be swallowed here, or answered by %s rather than by the terminal it "+
			"runs in. Pin [theme] appearance so the palette does not depend on which.", name)
	if probe.OK {
		f = f.note("The probe did answer, in %s. If the palette still looks wrong, that "+
			"answer came from %s.", name, name)
		f.Fix = w.pinFix("terminal.multiplexer.pin", "theme", "appearance",
			quoted(string(caps.AppearanceFor(probe.Colour))),
			"measured by an OSC 11 query in this session")
	}
	return f
}

func multiplexerEvidence(env caps.Env, name string) string {
	if _, ok := env("TMUX"); ok && name == "tmux" {
		return "$TMUX set"
	}
	if v, ok := env("STY"); ok && v != "" && name == "screen" {
		return "$STY set"
	}
	term, _ := env("TERM")
	return "TERM=" + termOrUnset(term)
}

func (d Deps) colourDepth(detected caps.Detection) Finding {
	f := Finding{ID: "terminal.color-depth", Label: "colour depth", Status: OK}.
		withValue("%s", detected.Depth).
		withEvidence("%s", depthEvidence(d.Env, detected))

	switch detected.DepthSource {
	case caps.DepthFromNoColor:
		// §6.2 rung 1, in a sentence rather than a citation: the report is for
		// someone with a terminal in front of them, not for someone with the
		// spec open.
		return f.note("NO_COLOR is set, so colour is off. That is absolute — not even an " +
			"explicit theme.color_depth overrides it.")
	case caps.DepthFromTermDumb:
		return f.warn("theme.color_depth",
			"TERM is dumb or unset, so this build assumes the terminal cannot colour "+
				"anything. If it can, pin [theme] color_depth — a status line is spawned by "+
				"another program and routinely inherits an environment stripped of TERM.")
	}
	return f
}

// depthEvidence quotes the variable that answered, with its value, rather than
// naming the rung — "COLORTERM=truecolor" is the proof; "COLORTERM" is a claim.
func depthEvidence(env caps.Env, detected caps.Detection) string {
	switch detected.DepthSource {
	case caps.DepthFromNoColor:
		return "NO_COLOR set"
	case caps.DepthFromColorTerm:
		v, _ := env("COLORTERM")
		return "COLORTERM=" + v
	case caps.DepthFromTerm:
		v, _ := env("TERM")
		return "TERM=" + termOrUnset(v)
	case caps.DepthFromTermDumb:
		v, _ := env("TERM")
		return "TERM=" + termOrUnset(v)
	}
	return string(detected.DepthSource)
}

// background is §6.1, and the axis this project exists for (F1).
func (d Deps) background(detected caps.Detection, probe probeResult, w writer) Finding {
	f := Finding{ID: "terminal.background", Label: "background", Status: OK}
	if detected.Background != nil {
		c := *detected.Background
		f = f.withValue("#%02X%02X%02X  luminance %.2f  -> %s",
			c.R, c.G, c.B, caps.Luma(c), detected.Appearance)
	} else {
		f = f.withValue("%s", detected.Appearance)
	}
	f = f.via("%s", detected.AppearanceSource)

	for _, note := range d.probeNotes(probe) {
		f = f.note("%s", note)
	}
	if detected.AppearanceSource == caps.AppearanceFromTermConf && d.isITerm() {
		// F1, stated as the mechanism rather than as a verdict. An iTerm2
		// profile can carry two background colours, and the one on the screen
		// is chosen by macOS's appearance — reading the plain key is exactly
		// the bug this project was written after.
		f = f.note(`iTerm2 profiles can define separate "Background Color (Dark)" and ` +
			`"(Light)" keys; when the profile keeps both, the variant matching macOS's ` +
			`current appearance is the one on screen, and that is the one read here.`)
	}
	if detected.AppearanceSource == caps.AppearanceFromDefault {
		f = f.warn("theme.appearance",
			"Nothing answered: no cached probe, no COLORFGBG and no terminal configuration "+
				"this build reads. Dark is a default, not a measurement — pin [theme] "+
				"appearance if it is wrong.")
		if probe.OK {
			f.Fix = w.pinFix("terminal.background.pin", "theme", "appearance",
				quoted(string(caps.AppearanceFor(probe.Colour))),
				"measured by an OSC 11 query in this session")
		}
	}
	return f
}

// probeNotes says what became of the OSC 11 query, in the order a reader cares
// about: did it answer, and did the answer get written where render can read
// it (§6.1 rung 2).
func (d Deps) probeNotes(probe probeResult) []string {
	if !probe.Attempted {
		return []string{"No OSC 11 query was attempted in this run."}
	}
	if probe.Err != nil {
		notes := []string{fmt.Sprintf(
			"The OSC 11 query got no answer (%v), so the rungs below it were used. "+
				"Detection is attempted with a %v timeout and falls through rather than waiting.",
			probe.Err, caps.ProbeTimeout)}
		if d.GOOS == "windows" {
			notes = append(notes, "Windows has no OSC 11 path in this build: the query needs "+
				"raw terminal I/O that is a console-API call there, not a termios one.")
		}
		return notes
	}
	c := probe.Colour
	answered := fmt.Sprintf("The terminal answered #%02X%02X%02X to an OSC 11 query.", c.R, c.G, c.B)
	switch {
	case probe.Cached:
		return []string{
			answered + fmt.Sprintf(
				" Cached for %s, which is how `render` — which has no terminal to ask — gets it.",
				roundAge(caps.BackgroundTTL)),
			cacheNote(caps.BackgroundKey(d.Env), "[theme] appearance"),
		}
	case probe.CacheErr != nil:
		return []string{answered + fmt.Sprintf(
			" It could not be cached (%v), so `render` will fall back to the rungs below.",
			probe.CacheErr)}
	}
	return []string{answered}
}

func (d Deps) isITerm() bool {
	program, _ := d.Env("TERM_PROGRAM")
	if strings.EqualFold(program, "iTerm.app") {
		return true
	}
	_, ok := d.Env("ITERM_SESSION_ID")
	return ok
}

// width is §6.4, and the axis where doctor's answer and render's answer can
// legitimately differ: this command is typed into a window and can measure it,
// while `render` is spawned by Claude Code and often has no terminal at all.
// That asymmetry is the whole content of this finding.
func (d Deps) width(detected caps.Detection, w writer) Finding {
	f := Finding{ID: "terminal.width", Label: "width", Status: OK}.
		withValue("%d (%s)", detected.Width, widthRung(detected.WidthSource))
	if detected.WidthSource == caps.WidthFromConfig {
		return f
	}

	measured, haveTTY := d.TTYWidth()
	if detected.WidthSource == caps.WidthFromDefault {
		f = f.warn("layout.width",
			"No tty available to measure. Set layout.width if your window is not ~%d columns.",
			caps.DefaultWidth)
	} else {
		f = f.warn("layout.width",
			"Resolved for this command, which has an environment and a terminal. `render` "+
				"is spawned by Claude Code and may not get the same answer — often it has "+
				"neither, and falls back to %d columns. Pin layout.width to be sure the line "+
				"is fitted to the window you are looking at.", caps.DefaultWidth)
	}

	// What to pin, and why: the terminal's own measurement when there is one,
	// and otherwise whatever this session resolved. Never the default — a pin
	// written from a guess turns a visible warning into an invisible wrong
	// answer, which is the one outcome worse than the warning.
	pin, why := 0, ""
	switch {
	case haveTTY && measured > 0:
		pin, why = measured, fmt.Sprintf("measured from this terminal, %d columns", measured)
		// The two can disagree, and when they do the terminal is right:
		// COLUMNS is exported by a shell and goes stale the moment a window is
		// resized, while the ioctl asks the window. §6.4 still ranks COLUMNS
		// above the ioctl for *detection*, because that is the rung `render`
		// can reach — so the disagreement is reported rather than resolved
		// silently, and the pin records the measurement.
		if measured != detected.Width {
			f = f.note("This terminal measures %d columns, not %d. The pin below uses the "+
				"measurement; %s is what `render` would infer.",
				measured, detected.Width, widthRung(detected.WidthSource))
		} else {
			f = f.note("This terminal is %d columns wide.", measured)
		}
	case detected.WidthSource != caps.WidthFromDefault:
		pin, why = detected.Width, fmt.Sprintf("resolved here from %s, %d columns",
			widthRung(detected.WidthSource), detected.Width)
	}
	if pin > 0 {
		f.Fix = w.pinFix("terminal.width.pin", "layout", "width", itoa(pin), why)
	}
	return f
}

// widthRung is the parenthesised rung §10 prints beside the number.
func widthRung(source caps.WidthSource) string {
	if source == caps.WidthFromDefault {
		return "default"
	}
	return string(source)
}

func quoted(s string) string { return `"` + s + `"` }

func itoa(n int) string { return fmt.Sprintf("%d", n) }
