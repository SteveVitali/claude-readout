package segment

import (
	"testing"

	"github.com/SteveVitali/claude-readout/internal/schema"
)

func TestModelName(t *testing.T) {
	for _, tc := range []struct {
		name string
		id   string
		disp string
		want string
	}{
		{"opus with window suffix", "claude-opus-5[1m]", "Opus", "Opus 5"},
		{"dated sonnet", "claude-sonnet-4-5-20250929", "Sonnet", "Sonnet 4.5"},
		{"fable", "claude-fable-5[1m]", "Fable", "Fable 5"},
		{"haiku", "claude-haiku-4-5-20251001", "Haiku", "Haiku 4.5"},
		{"no version", "claude-opus", "Opus", "Opus"},
		{"unknown vendor falls back to display name", "gpt-5", "GPT", "GPT"},
		{"nothing at all", "", "", "Claude"},
		{"display name only", "", "Opus", "Opus"},
		// A date stamp is only stripped when it is exactly eight digits.
		{"seven digits is a version", "claude-opus-1234567", "", "Opus 1234567"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := schema.Payload{}
			p.Model.ID, p.Model.DisplayName = tc.id, tc.disp
			if got := modelName(p); got != tc.want {
				t.Errorf("modelName = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestShortPath(t *testing.T) {
	const home = "/Users/stevenvitali"
	for _, tc := range []struct {
		cwd  string
		want string
	}{
		{home, "~"},
		{home + "/agent-skills", "~/agent-skills"},
		{home + "/Desktop/episteme/CascadeProjects/windsurf-project", "~/…/windsurf-project"},
		{"/usr", "/usr"},
		{"/usr/local", "/usr/local"},
		{"/very/long/absolute/path/that/exceeds/the/budget/leaf", "/very/…/leaf"},
		// Build never calls this with an empty cwd — it omits the segment
		// instead — but the reference degrades to the root rather than
		// returning nothing, and so does this.
		{"", "/"},
	} {
		if got := shortPath(tc.cwd, home, PathBudget, Ellipsis); got != tc.want {
			t.Errorf("shortPath(%q) = %q, want %q", tc.cwd, got, tc.want)
		}
	}
}

// An empty home must not turn every path into a home-relative one.
func TestShortPathWithoutHome(t *testing.T) {
	if got, want := shortPath("/opt/thing", "", PathBudget, Ellipsis), "/opt/thing"; got != want {
		t.Errorf("shortPath = %q, want %q", got, want)
	}
}

func TestCompactTokens(t *testing.T) {
	for _, tc := range []struct {
		in   int64
		want string
	}{
		{0, "0"}, {1, "1"}, {999, "999"},
		{1000, "1k"}, {1500, "2k"}, {2500, "2k"}, // ties to even, as the reference rounds
		{90000, "90k"}, {341200, "341k"}, {999499, "999k"},
		{1_000_000, "1.0M"}, {1_250_000, "1.2M"}, {12_345_678, "12.3M"},
	} {
		if got := compactTokens(tc.in); got != tc.want {
			t.Errorf("compactTokens(%d) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCompactTime(t *testing.T) {
	for _, tc := range []struct {
		in   float64
		want string
	}{
		{-100, "0m"}, {0, "0m"}, {59, "0m"},
		{60, "1m"}, {300, "5m"}, {1400, "23m"}, {3599, "59m"},
		{3600, "1h"}, {8040, "2h"}, {86399, "24h"},
		{86400, "1d"}, {280000, "3d"}, {400000, "5d"},
	} {
		if got := compactTime(tc.in); got != tc.want {
			t.Errorf("compactTime(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// Numeric fields are padded to their maximum width so the line never twitches
// sideways as a value crosses 10% or 100% (§13 rule 5).
func TestPctDigitsIsFixedWidth(t *testing.T) {
	for _, tc := range []struct {
		in   float64
		want string
	}{
		{0, "  0%"}, {5, "  5%"}, {9.6, " 10%"}, {34.1, " 34%"},
		{23.5, " 24%"}, {24.5, " 24%"}, {100, "100%"},
	} {
		got := plainStyle().pctDigits(tc.in)
		if got != tc.want {
			t.Errorf("pctDigits(%v) = %q, want %q", tc.in, got, tc.want)
		}
		if len([]rune(got)) != 4 {
			t.Errorf("pctDigits(%v) = %q, want 4 columns", tc.in, got)
		}
	}
}

func TestCapitalize(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"opus", "Opus"}, {"OPUS", "Opus"}, {"oPuS", "Opus"}, {"", ""}, {"5", "5"},
	} {
		if got := capitalize(tc.in); got != tc.want {
			t.Errorf("capitalize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
