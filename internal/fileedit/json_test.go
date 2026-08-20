package fileedit_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/fileedit"
)

// The document these splices are written for: somebody else's settings file,
// with keys this program has never heard of on either side of the one it
// edits.
const settings = `{
  "model": "opus",
  "statusLine": {
    "type": "command",
    "command": "/old/path render"
  },
  "permissions": {
    "allow": ["Bash(git status:*)"]
  }
}
`

func TestSetJSONKeyReplacesInPlace(t *testing.T) {
	got, err := fileedit.SetJSONKey(settings, "statusLine",
		`{"type": "command", "command": "/new/path render"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "model": "opus",
  "statusLine": {"type": "command", "command": "/new/path render"},
  "permissions": {
    "allow": ["Bash(git status:*)"]
  }
}
`
	if got != want {
		t.Errorf("splice:\n%s\nwant:\n%s", got, want)
	}
}

func TestSetJSONKeyInsertsFirst(t *testing.T) {
	src := `{
  "model": "opus"
}
`
	got, err := fileedit.SetJSONKey(src, "statusLine", `{"type": "command"}`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "statusLine": {"type": "command"},
  "model": "opus"
}
`
	if got != want {
		t.Errorf("insert:\n%s\nwant:\n%s", got, want)
	}
}

// An empty object is what Claude Code leaves behind when nothing has been
// configured, so it is the case a first `init` most often meets.
func TestSetJSONKeyIntoEmptyObject(t *testing.T) {
	for _, src := range []string{"{}", "{}\n", "{ }", "{\n}\n"} {
		got, err := fileedit.SetJSONKey(src, "statusLine", `{"type": "command"}`)
		if err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		var back map[string]any
		if err := json.Unmarshal([]byte(got), &back); err != nil {
			t.Fatalf("%q spliced to invalid JSON %q: %v", src, got, err)
		}
		if _, ok := back["statusLine"]; !ok {
			t.Errorf("%q -> %q, no statusLine", src, got)
		}
	}
}

// The offsets come from the decoder rather than from a search, so a brace or a
// quote inside a string cannot move them.
func TestSetJSONKeySurvivesBracesInStrings(t *testing.T) {
	src := `{"hooks": {"cmd": "echo \"{\" }"}, "statusLine": 1, "after": "}"}`
	got, err := fileedit.SetJSONKey(src, "statusLine", `2`)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"hooks": {"cmd": "echo \"{\" }"}, "statusLine": 2, "after": "}"}`
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSetJSONKeyRejectsNonObjects(t *testing.T) {
	for _, src := range []string{`[1,2]`, `"a string"`, `not json`, ``} {
		if _, err := fileedit.SetJSONKey(src, "statusLine", `1`); err == nil {
			t.Errorf("%q was accepted", src)
		}
	}
}

func TestDeleteJSONKey(t *testing.T) {
	for _, tc := range []struct {
		name, src, key, want string
		found                bool
	}{{
		name: "middle member takes the comma before it",
		src:  settings, key: "statusLine", found: true,
		want: `{
  "model": "opus",
  "permissions": {
    "allow": ["Bash(git status:*)"]
  }
}
`,
	}, {
		name: "first member takes the comma after it",
		src:  "{\n  \"statusLine\": 1,\n  \"model\": \"opus\"\n}\n", key: "statusLine", found: true,
		want: "{\n  \"model\": \"opus\"\n}\n",
	}, {
		name: "the only member leaves an empty object",
		src:  "{\n  \"statusLine\": 1\n}\n", key: "statusLine", found: true,
		want: "{}\n",
	}, {
		name: "a key that is not there changes nothing",
		src:  settings, key: "statusLine2", found: false, want: settings,
	}} {
		t.Run(tc.name, func(t *testing.T) {
			got, found, err := fileedit.DeleteJSONKey(tc.src, tc.key)
			if err != nil {
				t.Fatal(err)
			}
			if found != tc.found {
				t.Errorf("found = %v, want %v", found, tc.found)
			}
			if got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestJSONKeyReadsRawValue(t *testing.T) {
	got, ok, err := fileedit.JSONKey(settings, "model")
	if err != nil || !ok {
		t.Fatalf("model: %v %v", ok, err)
	}
	if got != `"opus"` {
		t.Errorf("got %q", got)
	}
	if _, ok, _ := fileedit.JSONKey(settings, "nope"); ok {
		t.Error("found a key that is not there")
	}
}

// Whatever is spliced, the result has to be a document Claude Code can read —
// and every key that was not the target has to survive it unchanged.
func TestSplicesStayValidJSON(t *testing.T) {
	for _, src := range []string{
		settings,
		`{"a":1,"statusLine":{"x":[1,2,{"y":"z"}]},"b":null}`,
		"{\n\t\"statusLine\": {},\n\t\"tabbed\": true\n}\n",
	} {
		set, err := fileedit.SetJSONKey(src, "statusLine", `{"type":"command"}`)
		if err != nil {
			t.Fatalf("set %q: %v", src, err)
		}
		del, _, err := fileedit.DeleteJSONKey(src, "statusLine")
		if err != nil {
			t.Fatalf("delete %q: %v", src, err)
		}
		for _, out := range []string{set, del} {
			var before, after map[string]json.RawMessage
			if err := json.Unmarshal([]byte(src), &before); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(out), &after); err != nil {
				t.Fatalf("%q is not JSON: %v", out, err)
			}
			for k, v := range before {
				if k == "statusLine" {
					continue
				}
				if string(after[k]) != string(v) {
					t.Errorf("%s changed from %s to %s", k, v, after[k])
				}
			}
		}
	}
}

// A tabbed document keeps its tabs.
func TestInsertCopiesTheDocumentsIndent(t *testing.T) {
	src := "{\n\t\"model\": \"opus\"\n}\n"
	got, err := fileedit.SetJSONKey(src, "statusLine", `1`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "\n\t\"statusLine\": 1,") {
		t.Errorf("got %q", got)
	}
}
