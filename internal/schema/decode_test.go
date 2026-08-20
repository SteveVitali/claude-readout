package schema_test

import (
	"testing"

	"github.com/SteveVitali/claude-readout/internal/schema"
)

func decode(t *testing.T, s string) schema.Payload {
	t.Helper()
	p, ok := schema.Decode([]byte(s))
	if !ok {
		t.Fatalf("Decode(%s) reported invalid JSON", s)
	}
	return p
}

func TestDecodeFullPayload(t *testing.T) {
	p := decode(t, `{
		"session_id": "s1",
		"model": {"id": "claude-opus-5[1m]", "display_name": "Opus"},
		"workspace": {"current_dir": "/w", "repo": {"name": "r"}},
		"cwd": "/c", "version": "2.1.228",
		"effort": {"level": "high"}, "fast_mode": true,
		"cost": {"total_cost_usd": 1.2437, "total_lines_added": 156, "total_lines_removed": 23},
		"context_window": {"total_input_tokens": 341200, "context_window_size": 1000000, "used_percentage": 34.1},
		"rate_limits": {"five_hour": {"used_percentage": 23.5, "resets_at": 1787208040.0}},
		"pr": {"number": 1234, "review_state": "approved", "url": "u"}
	}`)
	if p.SessionID != "s1" || p.Model.ID != "claude-opus-5[1m]" || p.Model.DisplayName != "Opus" {
		t.Errorf("identity fields: %+v", p)
	}
	if p.Workspace.CurrentDir != "/w" || p.Workspace.Repo.Name != "r" || p.Cwd != "/c" {
		t.Errorf("location fields: %+v", p)
	}
	if p.Effort.Level != "high" || !p.FastMode {
		t.Errorf("badge fields: %+v", p)
	}
	if p.Cost.TotalCostUSD != 1.2437 || p.Cost.TotalLinesAdded != 156 || p.Cost.TotalLinesRemoved != 23 {
		t.Errorf("cost fields: %+v", p.Cost)
	}
	if p.ContextWindow.TotalInputTokens != 341200 || p.ContextWindow.ContextWindowSize != 1000000 {
		t.Errorf("context fields: %+v", p.ContextWindow)
	}
	if p.ContextWindow.UsedPercentage == nil || *p.ContextWindow.UsedPercentage != 34.1 {
		t.Errorf("used_percentage: %+v", p.ContextWindow.UsedPercentage)
	}
	if p.RateLimits.SevenDay.UsedPercentage != nil {
		t.Error("an absent window must stay nil, not become a meter reading zero")
	}
	if p.PR.Number != "1234" || p.PR.ReviewState != "approved" {
		t.Errorf("pr fields: %+v", p.PR)
	}
}

// Every field is optional (§16). None of these may panic, and none may take
// the render down.
func TestDecodeTolerance(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
	}{
		{"empty object", `{}`},
		{"nulls everywhere", `{"model":null,"cost":null,"context_window":null,"rate_limits":null,"pr":null}`},
		{"wrong types", `{"model":"opus","cost":[1,2],"fast_mode":"yes","effort":42,"cwd":true}`},
		{"unknown fields", `{"future_field":{"deeply":{"nested":[1,2,3]}},"cwd":"/c"}`},
		{"nested wrong types", `{"context_window":{"used_percentage":"lots","context_window_size":"big"}}`},
		{"array top level", `[1,2,3]`},
		{"string top level", `"hello"`},
		{"number top level", `42`},
		{"null top level", `null`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, ok := schema.Decode([]byte(tc.in))
			if !ok {
				t.Fatalf("valid JSON reported as invalid: %s", tc.in)
			}
			_ = p
		})
	}
}

func TestDecodeToleranceKeepsGoodFields(t *testing.T) {
	// A wrong-typed neighbour must not cost us the fields that were fine.
	p := decode(t, `{"model":{"id":42,"display_name":"Opus"},"cwd":"/c","fast_mode":"yes"}`)
	if p.Model.ID != "" {
		t.Errorf("wrong-typed id should decode as absent, got %q", p.Model.ID)
	}
	if p.Model.DisplayName != "Opus" || p.Cwd != "/c" {
		t.Errorf("good fields lost: %+v", p)
	}
	if p.FastMode {
		t.Error(`fast_mode "yes" is not a bool and must not read as true`)
	}
}

// Only input that is not JSON at all is a failure — and even then the caller
// prints nothing rather than an error.
func TestDecodeInvalidJSON(t *testing.T) {
	for _, in := range []string{``, `{`, `not json`, `{"a":}`} {
		if _, ok := schema.Decode([]byte(in)); ok {
			t.Errorf("Decode(%q) reported valid", in)
		}
	}
}

// null and 0.0 are different states: a fresh session reports null and still
// draws an empty meter.
func TestDecodeNullVersusZero(t *testing.T) {
	null := decode(t, `{"context_window":{"used_percentage":null}}`)
	if null.ContextWindow.UsedPercentage != nil {
		t.Error("null used_percentage should decode as nil")
	}
	zero := decode(t, `{"context_window":{"used_percentage":0}}`)
	if zero.ContextWindow.UsedPercentage == nil || *zero.ContextWindow.UsedPercentage != 0 {
		t.Error("0 used_percentage should decode as a present zero")
	}
}

func TestDecodePRNumberForms(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`{"pr":{"number":1234}}`, "1234"},
		{`{"pr":{"number":"1234"}}`, "1234"},
		{`{"pr":{"number":0}}`, ""},
		{`{"pr":{"number":null}}`, ""},
		{`{"pr":{}}`, ""},
	} {
		if got := decode(t, tc.in).PR.Number; got != tc.want {
			t.Errorf("%s -> %q, want %q", tc.in, got, tc.want)
		}
	}
}
