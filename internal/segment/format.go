package segment

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/schema"
	"github.com/SteveVitali/claude-readout/internal/textwidth"
)

// modelName turns "claude-opus-5[1m]" into "Opus 5", and
// "claude-sonnet-4-5-20250929" into "Sonnet 4.5" — the date stamp is an
// implementation detail of the model id, not part of the model's identity.
func modelName(p schema.Payload) string {
	base, _, _ := strings.Cut(p.Model.ID, "[")
	if strings.HasPrefix(base, "claude-") {
		parts := strings.Split(strings.TrimPrefix(base, "claude-"), "-")
		for len(parts) > 0 && isDateStamp(parts[len(parts)-1]) {
			parts = parts[:len(parts)-1]
		}
		if len(parts) > 0 {
			return strings.TrimSpace(capitalize(parts[0]) + " " + strings.Join(parts[1:], "."))
		}
	}
	if p.Model.DisplayName != "" {
		return p.Model.DisplayName
	}
	return "Claude"
}

func isDateStamp(s string) bool {
	if len(s) != 8 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func capitalize(s string) string {
	if s == "" {
		return ""
	}
	r := []rune(s)
	return string(unicode.ToUpper(r[0])) + strings.ToLower(string(r[1:]))
}

// shortPath contracts the home directory to ~ and, once the result is longer
// than budget, keeps only the first and last components. home is an argument
// rather than an environment read so the layout is reproducible off this
// machine, and the ellipsis is one so that a tier whose font has no U+2026
// still gets an elided path rather than a box.
func shortPath(cwd, home string, budget int, ellipsis string) string {
	disp := cwd
	if home != "" && strings.HasPrefix(cwd, home) {
		disp = "~" + cwd[len(home):]
	}
	var segs []string
	for _, s := range strings.Split(disp, "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	lead := "/"
	if strings.HasPrefix(disp, "~") {
		lead = ""
	}
	if len(segs) > 2 && textwidth.Of(lead+strings.Join(segs, "/")) > budget {
		segs = []string{segs[0], ellipsis, segs[len(segs)-1]}
	}
	return lead + strings.Join(segs, "/")
}

// compactTokens renders a token count in the space a token count deserves.
func compactTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return strconv.FormatFloat(float64(n)/1_000_000, 'f', 1, 64) + "M"
	case n >= 1000:
		return strconv.Itoa(paint.RoundToEven(float64(n)/1000)) + "k"
	}
	return strconv.FormatInt(n, 10)
}

// compactTime renders a countdown at one significant unit. Anything under a
// minute is "0m": a status line that counts seconds is a status line that
// redraws for no reason.
func compactTime(seconds float64) string {
	s := int64(seconds)
	switch {
	case s < 60:
		return "0m"
	case s < 3600:
		return strconv.FormatInt(s/60, 10) + "m"
	case s < 86400:
		return strconv.Itoa(paint.RoundToEven(float64(s)/3600)) + "h"
	}
	return strconv.Itoa(paint.RoundToEven(float64(s)/86400)) + "d"
}

// pctDigits is right-aligned to four columns so the line never twitches
// sideways as a number crosses 10% or 100% (§13 rule 5). A line that dances is
// a line you stop trusting at a glance. Turning [layout] jitter_guard off buys
// back up to three columns and pays for them in exactly that twitch.
func (st Style) pctDigits(pct float64) string {
	s := strconv.Itoa(paint.RoundToEven(pct)) + "%"
	if !st.JitterGuard {
		return s
	}
	for textwidth.Of(s) < 4 {
		s = " " + s
	}
	return s
}
