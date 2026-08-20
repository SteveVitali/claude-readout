package schema_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/schema"
)

// §16's row: "Claude Code changes the stdin schema → tolerant decoding, every
// field optional; schema version logged by doctor". Tolerance is what stops a
// change breaking the line; this is what stops one going unnoticed.

func TestFieldsCountsWhatItRead(t *testing.T) {
	rep, ok := schema.Fields([]byte(`{
		"session_id":"abc","version":"2.1.228",
		"model":{"id":"claude-opus-5","display_name":"Opus 5"},
		"context_window":{"used_percentage":42.0}
	}`))
	if !ok {
		t.Fatal("a JSON object should decode")
	}
	if rep.Version != "2.1.228" {
		t.Errorf("version = %q", rep.Version)
	}
	if rep.Read != 5 {
		t.Errorf("read %d fields, want 5", rep.Read)
	}
	if len(rep.Unknown) != 0 {
		t.Errorf("unknown = %v, want none", rep.Unknown)
	}
}

// A field Claude Code adds — or renames — appears here, by its dotted path.
// That is the whole diagnostic value: the old name goes quiet, the new one
// shows up as unknown, and the two together say what happened.
func TestFieldsNamesWhatItDoesNotKnow(t *testing.T) {
	rep, _ := schema.Fields([]byte(`{
		"session_id":"abc","agent_mode":"plan",
		"model":{"id":"x","family":"opus"},
		"rate_limits":{"five_hour":{"used_percentage":1},"one_hour":{"used_percentage":2}}
	}`))
	want := []string{"agent_mode", "model.family", "rate_limits.one_hour"}
	if !reflect.DeepEqual(rep.Unknown, want) {
		t.Errorf("unknown = %v, want %v", rep.Unknown, want)
	}
}

// A known object arriving as something else is a changed type, not a missing
// field, and is reported as the object being unreadable rather than as its
// contents silently vanishing.
func TestFieldsReportsAChangedType(t *testing.T) {
	rep, _ := schema.Fields([]byte(`{"model":"claude-opus-5"}`))
	if len(rep.Unknown) != 1 || rep.Unknown[0] != "model" {
		t.Errorf("unknown = %v, want [model]", rep.Unknown)
	}
	if rep.Read != 0 {
		t.Errorf("read = %d, want 0", rep.Read)
	}
}

// Input that is not an object degrades exactly where Decode does.
func TestFieldsOnNonObjects(t *testing.T) {
	for _, in := range []string{`[1,2]`, `"a string"`, `not json`} {
		if _, ok := schema.Fields([]byte(in)); ok {
			t.Errorf("Fields(%q) reported a payload", in)
		}
	}
}

// The two lists of field names — the one Decode reads and the one Fields
// measures against — must agree in both directions, or `doctor` reports a
// field this build reads as unknown, or misses one it does not.
//
// The check is structural rather than by eye: a payload built from the known
// list must populate every leaf of Payload, and the number of leaves must
// match the number of known fields.
func TestKnownFieldsAgreeWithDecode(t *testing.T) {
	payload, ok := schema.Decode([]byte(fullPayload))
	if !ok {
		t.Fatal("the sample payload does not decode")
	}
	var empty []string
	walkLeaves(t, reflect.ValueOf(payload), "", &empty)
	if len(empty) > 0 {
		t.Errorf("Decode read nothing into %s; knownFields does not name %s",
			strings.Join(empty, ", "), "them")
	}
	if got, want := schema.KnownFieldCount(), countLeaves(reflect.TypeOf(payload)); got != want {
		t.Errorf("knownFields has %d leaves, Payload has %d — one list has a field the "+
			"other does not", got, want)
	}
}

// fullPayload names every field this build reads, with a distinguishable value
// in each, so a field Decode ignores shows up as a zero above.
const fullPayload = `{
	"session_id":"s","cwd":"/c","version":"2.1.228","fast_mode":true,
	"model":{"id":"claude-opus-5[1m]","display_name":"Opus 5"},
	"workspace":{"current_dir":"/w","repo":{"name":"r"}},
	"effort":{"level":"high"},
	"cost":{"total_cost_usd":1.5,"total_lines_added":2,"total_lines_removed":3},
	"context_window":{"total_input_tokens":4,"context_window_size":5,"used_percentage":6.0},
	"rate_limits":{
		"five_hour":{"used_percentage":7.0,"resets_at":8.0},
		"seven_day":{"used_percentage":9.0,"resets_at":10.0}},
	"pr":{"number":"11","review_state":"approved","url":"https://example.test/11"}
}`

func walkLeaves(t *testing.T, v reflect.Value, prefix string, empty *[]string) {
	t.Helper()
	typ := v.Type()
	for i := 0; i < typ.NumField(); i++ {
		field, value := typ.Field(i), v.Field(i)
		name := prefix + field.Name
		if value.Kind() == reflect.Struct {
			walkLeaves(t, value, name+".", empty)
			continue
		}
		if value.IsZero() {
			*empty = append(*empty, name)
		}
	}
}

func countLeaves(typ reflect.Type) int {
	n := 0
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if field.Type.Kind() == reflect.Struct {
			n += countLeaves(field.Type)
			continue
		}
		n++
	}
	return n
}
