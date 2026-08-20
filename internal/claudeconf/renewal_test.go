package claudeconf_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/claudeconf"
)

// writeConfig builds a throwaway home directory. Tests never read the real
// ~/.claude.json.
func writeConfig(t *testing.T, body string) string {
	t.Helper()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return home
}

func at(t *testing.T, s string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

func TestRenewalDays(t *testing.T) {
	for _, tc := range []struct {
		name    string
		created string
		now     string
		want    int
	}{
		{"mid-month", "2025-03-10T12:00:00Z", "2026-08-19T12:00:00Z", 22},
		{"tomorrow", "2025-03-20T12:00:00Z", "2026-08-19T12:00:00Z", 1},
		{"later today counts as a day", "2025-03-19T18:00:00Z", "2026-08-19T12:00:00Z", 1},
		{"just past this month's date rolls forward", "2025-03-18T12:00:00Z", "2026-08-19T12:00:00Z", 30},
		// A signup on the 31st has no anniversary in February, so it falls
		// back to the 28th rather than spilling into March.
		{"31st in a short month", "2025-01-31T00:00:00Z", "2026-02-01T00:00:00Z", 27},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := writeConfig(t, `{"oauthAccount":{"subscriptionCreatedAt":"`+tc.created+`"}}`)
			got := claudeconf.RenewalDays(home, at(t, tc.now))
			if got == nil {
				t.Fatal("got nil, want a day count")
			}
			if *got != tc.want {
				t.Errorf("RenewalDays = %d, want %d", *got, tc.want)
			}
		})
	}
}

// Not knowing is a normal state: the segment is simply not drawn.
func TestRenewalDaysUnknown(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"no oauth account", `{}`},
		{"no subscription date", `{"oauthAccount":{}}`},
		{"unparseable date", `{"oauthAccount":{"subscriptionCreatedAt":"soon"}}`},
		{"naive timestamp", `{"oauthAccount":{"subscriptionCreatedAt":"2025-03-10T12:00:00"}}`},
		{"malformed json", `{`},
		{"wrong type", `{"oauthAccount":"none"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := writeConfig(t, tc.body)
			if got := claudeconf.RenewalDays(home, at(t, "2026-08-19T12:00:00Z")); got != nil {
				t.Errorf("RenewalDays = %d, want nil", *got)
			}
		})
	}

	if got := claudeconf.RenewalDays(t.TempDir(), time.Now()); got != nil {
		t.Errorf("missing file: RenewalDays = %d, want nil", *got)
	}
	if got := claudeconf.RenewalDays("", time.Now()); got != nil {
		t.Errorf("empty home: RenewalDays = %d, want nil", *got)
	}
}
