package render_test

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/corpus"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/schema"
)

var update = flag.Bool("update", false, "regenerate testdata/golden from the reference corpus")

// The golden files are the regression net for the entire visual design (§12.1).
// Each one is a complete, readable statement of a render: the capability
// profile it was taken under, the payload, the replayed external readers, and
// the exact bytes. The header names every axis — appearance, depth, tier,
// width — so that the capability work can add cases along a new axis without a
// second harness.
//
// They are generated from the reference corpus, never from this program: the
// -update flag transcribes the frozen corpus into this format, and
// TestGoldenFilesMatchCorpus proves the transcription is faithful. A golden
// file can therefore never drift into agreeing with a bug.
// goldenDir is repository-relative rather than package-relative: the golden
// corpus is a property of the whole program (§11), and later packages test
// against the same files.
var goldenDir = filepath.Join(corpus.Root(), "testdata", "golden")

type goldenCase struct {
	Name       string
	State      string
	Payload    string // file under testdata/golden/payloads
	Width      int
	Padding    int
	Appearance caps.Appearance
	Depth      caps.Depth
	Tier       caps.Tier
	Now        float64
	Home       string
	Git        string // named fixture
	Renewal    *int
	Expect     string // exact stdout, including the trailing newline
}

func TestGoldenFiles(t *testing.T) {
	if *update {
		writeGoldenFiles(t)
	}
	files, err := filepath.Glob(filepath.Join(goldenDir, "*.txt"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no golden files in %s (run: go test ./internal/render -update): %v", goldenDir, err)
	}
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".txt"), func(t *testing.T) {
			gc := readGoldenFile(t, f)
			got := render.Line(gc.input(t)) + "\n"
			if got != gc.Expect {
				t.Errorf("stdout differs\n got: %q\nwant: %q", got, gc.Expect)
			}
		})
	}
}

// TestGoldenFilesMatchCorpus binds the harness's own format back to the
// oracle: every corpus case has a golden file, and every golden file
// transcribed from the corpus carries the corpus's exact bytes.
func TestGoldenFilesMatchCorpus(t *testing.T) {
	c := loadCorpus(t)
	for _, tc := range c.Cases {
		path := filepath.Join(goldenDir, tc.ID+".txt")
		gc := readGoldenFile(t, path)
		if gc.Expect != tc.Stdout {
			t.Errorf("%s: golden file has drifted from the corpus\n file: %q\ncorpus: %q",
				tc.ID, gc.Expect, tc.Stdout)
		}
	}
	files, _ := filepath.Glob(filepath.Join(goldenDir, "*.txt"))
	if len(files) != len(c.Cases) {
		t.Errorf("golden files = %d, corpus cases = %d: every corpus case must have a file",
			len(files), len(c.Cases))
	}
}

func (gc goldenCase) input(t *testing.T) render.Input {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(goldenDir, "payloads", gc.Payload))
	if err != nil {
		t.Fatalf("%s: read payload: %v", gc.Name, err)
	}
	payload, ok := schema.Decode(raw)
	if !ok {
		t.Fatalf("%s: payload %s is not valid JSON", gc.Name, gc.Payload)
	}
	fixture, ok := gitFixtures[gc.Git]
	if !ok {
		t.Fatalf("%s: unknown git fixture %q", gc.Name, gc.Git)
	}
	return render.Input{
		Payload: payload,
		Git:     fixture,
		Renewal: gc.Renewal,
		Now:     gc.Now,
		Home:    gc.Home,
		Caps: caps.Caps{
			Appearance: gc.Appearance,
			Depth:      gc.Depth,
			Tier:       gc.Tier,
			Width:      gc.Width,
		},
		Padding: gc.Padding,
		Config:  corpusConfig(t),
	}
}

func readGoldenFile(t *testing.T, path string) goldenCase {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden %s: %v", path, err)
	}
	head, body, found := strings.Cut(string(b), "\n---\n")
	if !found {
		t.Fatalf("%s: missing the '---' separator between header and expected output", path)
	}
	// The escaped form never contains a real newline, so the one at the end of
	// the file is the file's own line ending and not part of the expectation.
	gc := goldenCase{Name: filepath.Base(path), Expect: unescape(strings.TrimSuffix(body, "\n"))}
	for _, line := range strings.Split(head, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ": ")
		if !ok {
			t.Fatalf("%s: malformed header line %q", path, line)
		}
		switch key {
		case "state":
			gc.State = value
		case "payload":
			gc.Payload = value
		case "width":
			gc.Width = atoi(t, path, value)
		case "padding":
			gc.Padding = atoi(t, path, value)
		case "appearance":
			gc.Appearance = caps.Appearance(value)
		case "depth":
			gc.Depth = caps.Depth(value)
		case "tier":
			gc.Tier = caps.Tier(value)
		case "now":
			f, err := strconv.ParseFloat(value, 64)
			if err != nil {
				t.Fatalf("%s: bad now %q", path, value)
			}
			gc.Now = f
		case "home":
			gc.Home = value
		case "git":
			gc.Git = value
		case "renewal":
			if value != "none" {
				n := atoi(t, path, value)
				gc.Renewal = &n
			}
		default:
			t.Fatalf("%s: unknown header key %q", path, key)
		}
	}
	return gc
}

func atoi(t *testing.T, path, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatalf("%s: expected an integer, got %q", path, s)
	}
	return n
}

// escape keeps the files readable: the text stays UTF-8 so a reviewer can see
// the line, and only the two characters that would make it ambiguous are
// escaped.
func escape(s string) string {
	r := strings.NewReplacer("\\", "\\\\", "\x1b", "\\e", "\n", "\\n")
	return r.Replace(s)
}

func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'e':
			b.WriteByte('\x1b')
		case 'n':
			b.WriteByte('\n')
		case '\\':
			b.WriteByte('\\')
		default:
			b.WriteByte('\\')
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// writeGoldenFiles transcribes the frozen corpus into the harness format. It
// reads the corpus's recorded stdout and never calls render: regenerating
// goldens from the implementation would turn the regression net into a mirror.
func writeGoldenFiles(t *testing.T) {
	t.Helper()
	c := loadCorpus(t)

	// Clean only what this writer owns. goldenDir also holds the depth/, tier/
	// and doctor/ sets, written by other files in this package and by another
	// package entirely; RemoveAll here deleted whichever of them happened to
	// run earlier in the alphabet, so -update silently produced an incomplete
	// tree.
	stale, err := filepath.Glob(filepath.Join(goldenDir, "*.txt"))
	if err != nil {
		t.Fatalf("scan %s: %v", goldenDir, err)
	}
	for _, f := range stale {
		if err := os.Remove(f); err != nil {
			t.Fatalf("clean %s: %v", f, err)
		}
	}
	if err := os.RemoveAll(filepath.Join(goldenDir, "payloads")); err != nil {
		t.Fatalf("clean payloads: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(goldenDir, "payloads"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	payloads := map[string]string{}
	for _, tc := range c.Cases {
		var pretty any
		if err := json.Unmarshal(tc.Stdin, &pretty); err != nil {
			t.Fatalf("%s: %v", tc.ID, err)
		}
		b, err := json.MarshalIndent(pretty, "", "  ")
		if err != nil {
			t.Fatalf("%s: %v", tc.ID, err)
		}
		body := string(b) + "\n"
		name := tc.State + ".json"
		if prev, seen := payloads[name]; seen && prev != body {
			t.Fatalf("state %q has two different payloads", tc.State)
		}
		payloads[name] = body
	}
	names := make([]string, 0, len(payloads))
	for n := range payloads {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(goldenDir, "payloads", n), []byte(payloads[n]), 0o644); err != nil {
			t.Fatalf("write payload %s: %v", n, err)
		}
	}

	for _, tc := range c.Cases {
		in := inputFor(t, tc)
		cwd := in.Payload.Workspace.CurrentDir
		if cwd == "" {
			cwd = in.Payload.Cwd
		}
		renewal := "none"
		if in.Renewal != nil {
			renewal = strconv.Itoa(*in.Renewal)
		}
		var h strings.Builder
		fmt.Fprintf(&h, "# transcribed from %s -- the frozen reference corpus, not from this program\n", corpus.Path)
		fmt.Fprintf(&h, "state: %s\n", tc.State)
		fmt.Fprintf(&h, "payload: %s.json\n", tc.State)
		fmt.Fprintf(&h, "width: %d\n", in.Caps.Width)
		fmt.Fprintf(&h, "padding: %d\n", in.Padding)
		fmt.Fprintf(&h, "appearance: %s\n", in.Caps.Appearance)
		fmt.Fprintf(&h, "depth: %s\n", in.Caps.Depth)
		fmt.Fprintf(&h, "tier: %s\n", in.Caps.Tier)
		fmt.Fprintf(&h, "now: %s\n", strconv.FormatFloat(in.Now, 'f', -1, 64))
		fmt.Fprintf(&h, "home: %s\n", in.Home)
		fmt.Fprintf(&h, "git: %s\n", gitFixtureFor(cwd))
		fmt.Fprintf(&h, "renewal: %s\n", renewal)
		h.WriteString("---\n")
		h.WriteString(escape(tc.Stdout))
		h.WriteString("\n")

		if err := os.WriteFile(filepath.Join(goldenDir, tc.ID+".txt"), []byte(h.String()), 0o644); err != nil {
			t.Fatalf("write golden %s: %v", tc.ID, err)
		}
	}
	t.Logf("wrote %d golden files and %d payloads", len(c.Cases), len(names))
}
