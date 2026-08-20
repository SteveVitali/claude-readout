package schema

import (
	"bytes"
	"encoding/json"
	"strconv"
)

// Decode parses the stdin payload. ok is false only when the input is not
// valid JSON at all — the reference prints nothing in that case, and so do we.
// Valid JSON that is not an object (a list, a bare string) decodes to an empty
// payload and still renders a degraded line: an unexpected shape is a reason
// to show less, never a reason to show a stack trace (§5.1).
func Decode(data []byte) (Payload, bool) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		var anyJSON any
		if json.Unmarshal(data, &anyJSON) != nil {
			return Payload{}, false
		}
		return Payload{}, true
	}

	var p Payload
	p.SessionID = text(root, "session_id")
	p.Cwd = text(root, "cwd")
	p.Version = text(root, "version")
	p.FastMode = boolean(root, "fast_mode")

	model := object(root, "model")
	p.Model.ID = text(model, "id")
	p.Model.DisplayName = text(model, "display_name")

	workspace := object(root, "workspace")
	p.Workspace.CurrentDir = text(workspace, "current_dir")
	p.Workspace.Repo.Name = text(object(workspace, "repo"), "name")

	p.Effort.Level = text(object(root, "effort"), "level")

	cost := object(root, "cost")
	p.Cost.TotalCostUSD = number(cost, "total_cost_usd")
	p.Cost.TotalLinesAdded = integer(cost, "total_lines_added")
	p.Cost.TotalLinesRemoved = integer(cost, "total_lines_removed")

	cw := object(root, "context_window")
	p.ContextWindow.TotalInputTokens = integer(cw, "total_input_tokens")
	p.ContextWindow.ContextWindowSize = integer(cw, "context_window_size")
	p.ContextWindow.UsedPercentage = numberPtr(cw, "used_percentage")

	limits := object(root, "rate_limits")
	p.RateLimits.FiveHour = window(object(limits, "five_hour"))
	p.RateLimits.SevenDay = window(object(limits, "seven_day"))

	pr := object(root, "pr")
	p.PR.Number = scalarText(pr, "number")
	p.PR.ReviewState = text(pr, "review_state")
	p.PR.URL = text(pr, "url")

	return p, true
}

func window(m map[string]json.RawMessage) Window {
	return Window{
		UsedPercentage: numberPtr(m, "used_percentage"),
		ResetsAt:       numberPtr(m, "resets_at"),
	}
}

// isNull distinguishes an explicit null from an absent key. It has to be
// checked by hand: unmarshalling null into a Go value is defined as a no-op,
// so without this a null percentage would decode as a present zero — and a
// rate-limit window that reported null would draw a meter reading 0% instead
// of not drawing at all.
func isNull(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

func object(m map[string]json.RawMessage, key string) map[string]json.RawMessage {
	raw, ok := m[key]
	if !ok {
		return nil
	}
	var out map[string]json.RawMessage
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

// text is every string this program takes from the payload, which makes it the
// boundary where text somebody else wrote becomes text this program prints —
// so it is where Printable belongs.
func text(m map[string]json.RawMessage, key string) string {
	raw, ok := m[key]
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return Printable(s)
}

// scalarText accepts a string or a number and returns what was written, so a
// pull-request number survives whichever type the host chose. A numeric zero
// is treated as absent, matching the reference's truthiness test.
func scalarText(m map[string]json.RawMessage, key string) string {
	raw, ok := m[key]
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return Printable(s)
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		if f, err := strconv.ParseFloat(n.String(), 64); err == nil && f == 0 {
			return ""
		}
		return n.String()
	}
	return ""
}

func number(m map[string]json.RawMessage, key string) float64 {
	if p := numberPtr(m, key); p != nil {
		return *p
	}
	return 0
}

func numberPtr(m map[string]json.RawMessage, key string) *float64 {
	raw, ok := m[key]
	if !ok || isNull(raw) {
		return nil
	}
	var f float64
	if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	return &f
}

func integer(m map[string]json.RawMessage, key string) int64 {
	if p := numberPtr(m, key); p != nil {
		return int64(*p)
	}
	return 0
}

func boolean(m map[string]json.RawMessage, key string) bool {
	raw, ok := m[key]
	if !ok {
		return false
	}
	var b bool
	if json.Unmarshal(raw, &b) != nil {
		return false
	}
	return b
}
