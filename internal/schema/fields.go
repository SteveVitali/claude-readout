package schema

import (
	"encoding/json"
	"sort"
)

// The other half of §16's tolerant decoding.
//
// Tolerance is what stops a schema change breaking the status line; it is also
// what stops anyone noticing one. A field Claude Code renames simply goes
// quiet — the meter that used to have a number in it renders empty and nothing
// anywhere says why. So the schema is *reported* as well as tolerated: §16's
// mitigation is "tolerant decoding, every field optional; schema version
// logged by doctor", and this is what doctor logs.

// FieldReport is what one payload carried, measured against what this build
// reads.
type FieldReport struct {
	// Version is Claude Code's own version, as the payload reports it. It is
	// the schema version: this blob has no other.
	Version string
	// Read is how many of the fields this build understands were present.
	Read int
	// Unknown are the payload's keys that this build does not read, in dotted
	// path form. A rename shows up here, which is the whole point.
	Unknown []string
}

// knownFields mirrors Decode: every key it reads, in the shape it reads them.
//
// It is a second list of the same names, which is a thing worth being uneasy
// about — so a test asserts the two agree in both directions rather than
// trusting that they were kept in step by hand.
var knownFields = map[string]any{
	"session_id": nil,
	"cwd":        nil,
	"version":    nil,
	"fast_mode":  nil,
	"model":      map[string]any{"id": nil, "display_name": nil},
	"workspace": map[string]any{
		"current_dir": nil,
		"repo":        map[string]any{"name": nil},
	},
	"effort": map[string]any{"level": nil},
	"cost": map[string]any{
		"total_cost_usd":      nil,
		"total_lines_added":   nil,
		"total_lines_removed": nil,
	},
	"context_window": map[string]any{
		"total_input_tokens":  nil,
		"context_window_size": nil,
		"used_percentage":     nil,
	},
	"rate_limits": map[string]any{
		"five_hour": map[string]any{"used_percentage": nil, "resets_at": nil},
		"seven_day": map[string]any{"used_percentage": nil, "resets_at": nil},
	},
	"pr": map[string]any{"number": nil, "review_state": nil, "url": nil},
}

// Fields reports what a payload carried. ok is false when the input is not a
// JSON object, which is the same input Decode degrades on.
func Fields(data []byte) (FieldReport, bool) {
	var root map[string]json.RawMessage
	if json.Unmarshal(data, &root) != nil {
		return FieldReport{}, false
	}
	rep := FieldReport{Version: text(root, "version")}
	walkFields(root, knownFields, "", &rep)
	sort.Strings(rep.Unknown)
	return rep, true
}

func walkFields(obj map[string]json.RawMessage, known map[string]any, prefix string, rep *FieldReport) {
	for key, raw := range obj {
		path := prefix + key
		child, ok := known[key]
		if !ok {
			rep.Unknown = append(rep.Unknown, path)
			continue
		}
		sub, isObject := child.(map[string]any)
		if !isObject {
			rep.Read++
			continue
		}
		var nested map[string]json.RawMessage
		if json.Unmarshal(raw, &nested) != nil {
			// A known object arriving as something else is not an unknown
			// field, it is a changed type — reported as the object being
			// unreadable rather than as its contents being missing.
			rep.Unknown = append(rep.Unknown, path)
			continue
		}
		walkFields(nested, sub, path+".", rep)
	}
}

// KnownFieldCount is how many fields this build reads. It is what "12 of 22
// fields read" is counted against.
func KnownFieldCount() int { return countLeaves(knownFields) }

func countLeaves(m map[string]any) int {
	n := 0
	for _, v := range m {
		if sub, ok := v.(map[string]any); ok {
			n += countLeaves(sub)
			continue
		}
		n++
	}
	return n
}
