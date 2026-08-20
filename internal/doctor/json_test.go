package doctor_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/doctor"
)

// `--json` is an API. §10 asks for it "for CI", which means something nobody
// here can see will key on these names, so the shape is pinned rather than
// left to whatever the structs happen to serialise to.

// The key set at every level, exactly. A renamed field breaks a pipeline
// silently; this makes it break here first.
func TestJSONSchemaIsPinned(t *testing.T) {
	document := decodeJSON(t, jsonFor(t, "config-problems"))

	assertKeys(t, "document", document,
		required("schema", "version", "summary", "sections"))
	assertKeys(t, "summary", document["summary"],
		required("notes", "warnings", "errors"))

	sections, _ := document["sections"].([]any)
	if len(sections) == 0 {
		t.Fatal("no sections")
	}
	for _, s := range sections {
		assertKeys(t, "section", s, required("title", "findings"), optional("detail", "glyphs"))
		section, _ := s.(map[string]any)
		findings, _ := section["findings"].([]any)
		for _, f := range findings {
			assertKeys(t, "finding", f, required("id", "label", "value", "status"),
				optional("evidence", "details", "silence", "fix"))
			finding, _ := f.(map[string]any)
			for _, d := range list(finding["details"]) {
				assertKeys(t, "detail", d, required("kind", "text"))
			}
			if fix, ok := finding["fix"]; ok {
				assertKeys(t, "fix", fix, required("id", "instruction", "automatic", "applied"),
					optional("target", "outcome"))
			}
		}
		for _, g := range list(section["glyphs"]) {
			assertKeys(t, "glyph", g, required("label", "present"), optional("consequence"))
		}
	}
}

// The document decodes into the type this package publishes, with the summary
// and the statuses intact — the two things a CI job actually reads.
func TestJSONDecodesIntoDocument(t *testing.T) {
	for _, m := range machines() {
		m := m
		t.Run(m.name, func(t *testing.T) {
			report := diagnose(t, &m)
			var buf bytes.Buffer
			if err := doctor.WriteJSON(&buf, report, "1.2.3"); err != nil {
				t.Fatalf("WriteJSON: %v", err)
			}
			var doc doctor.Document
			if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if doc.Schema != doctor.JSONSchema {
				t.Errorf("schema = %d, want %d", doc.Schema, doctor.JSONSchema)
			}
			if doc.Version != "1.2.3" {
				t.Errorf("version = %q", doc.Version)
			}
			if doc.Summary != report.Summary {
				t.Errorf("summary = %+v, want %+v", doc.Summary, report.Summary)
			}
			if len(doc.Sections) != len(report.Sections) {
				t.Fatalf("%d sections, want %d", len(doc.Sections), len(report.Sections))
			}
			for _, f := range (doctor.Report{Sections: doc.Sections}).Findings() {
				switch f.Status {
				case doctor.OK, doctor.Warn, doctor.Error:
				default:
					t.Errorf("%s decoded with status %q", f.ID, f.Status)
				}
			}
		})
	}
}

// An error in the report is what a CI job gates on, so the count has to
// survive the round trip that the exit status is derived from.
func TestJSONCarriesTheErrorCount(t *testing.T) {
	document := decodeJSON(t, jsonFor(t, "windows-backslash-path"))
	summary, _ := document["summary"].(map[string]any)
	if got, _ := summary["errors"].(float64); got != 1 {
		t.Errorf("errors = %v, want 1 (the backslash path)", summary["errors"])
	}
}

func jsonFor(t *testing.T, name string) []byte {
	t.Helper()
	for _, m := range machines() {
		if m.name != name {
			continue
		}
		m := m
		var buf bytes.Buffer
		if err := doctor.WriteJSON(&buf, diagnose(t, &m), "1.2.3"); err != nil {
			t.Fatalf("WriteJSON: %v", err)
		}
		return buf.Bytes()
	}
	t.Fatalf("no machine named %q", name)
	return nil
}

func decodeJSON(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, data)
	}
	return document
}

type keySet struct {
	must, may []string
}

func required(keys ...string) func(*keySet) { return func(k *keySet) { k.must = keys } }
func optional(keys ...string) func(*keySet) { return func(k *keySet) { k.may = keys } }

func assertKeys(t *testing.T, what string, value any, opts ...func(*keySet)) {
	t.Helper()
	var want keySet
	for _, opt := range opts {
		opt(&want)
	}
	object, ok := value.(map[string]any)
	if !ok {
		t.Errorf("%s is not an object: %T", what, value)
		return
	}
	allowed := map[string]bool{}
	for _, k := range append(append([]string{}, want.must...), want.may...) {
		allowed[k] = true
	}
	for k := range object {
		if !allowed[k] {
			t.Errorf("%s has an unpinned key %q; add it to the schema test deliberately", what, k)
		}
	}
	for _, k := range want.must {
		if _, ok := object[k]; !ok {
			t.Errorf("%s is missing %q", what, k)
		}
	}
}

func list(value any) []any {
	out, _ := value.([]any)
	return out
}
