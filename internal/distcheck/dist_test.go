package distcheck

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// repoFile reads a file relative to the repository root.
func repoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

// The six targets of SPEC §7.1. Every artefact that enumerates platforms is
// checked against this list rather than against another artefact's list, so a
// disagreement names the file that drifted.
var specTargets = []struct{ os, arch string }{
	{"darwin", "amd64"}, {"darwin", "arm64"},
	{"linux", "amd64"}, {"linux", "arm64"},
	{"windows", "amd64"}, {"windows", "arm64"},
}

// yamlList pulls `key: [a, b, c]` out of the config. The config is small and
// hand-written; a YAML dependency would break the dependency budget (SPEC §4)
// for a two-line parse.
func yamlList(t *testing.T, src, key string) []string {
	t.Helper()
	re := regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(key) + `:\s*\[([^\]]*)\]`)
	m := re.FindStringSubmatch(src)
	if m == nil {
		t.Fatalf("no inline list for %q in .goreleaser.yaml", key)
	}
	var out []string
	for _, f := range strings.Split(m[1], ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

// yamlBlock returns one top-level block of the config, so that a lookup for
// `name_template` finds the archives' and not the checksum file's.
func yamlBlock(t *testing.T, src, key string) string {
	t.Helper()
	start := strings.Index(src, "\n"+key+":")
	if start < 0 {
		t.Fatalf("no top-level %q block in .goreleaser.yaml", key)
	}
	block := src[start+1:]
	if i := regexp.MustCompile(`(?m)^[a-z_]+:`).FindStringIndex(block[len(key)+1:]); i != nil {
		block = block[:len(key)+1+i[0]]
	}
	return block
}

func TestGoreleaserBuildsExactlyTheSixSpecTargets(t *testing.T) {
	cfg := repoFile(t, ".goreleaser.yaml")
	goos := yamlList(t, cfg, "goos")
	goarch := yamlList(t, cfg, "goarch")

	if len(goos)*len(goarch) != len(specTargets) {
		t.Fatalf("goos %v × goarch %v = %d targets, SPEC §7.1 wants %d",
			goos, goarch, len(goos)*len(goarch), len(specTargets))
	}
	for _, want := range specTargets {
		if !contains(goos, want.os) || !contains(goarch, want.arch) {
			t.Errorf("goreleaser does not build %s/%s", want.os, want.arch)
		}
	}
}

func TestGoreleaserBuildIsStaticAndReproducible(t *testing.T) {
	cfg := repoFile(t, ".goreleaser.yaml")
	// Invariant 13, and the reason the binary has no runtime dependency at all.
	for _, want := range []string{"CGO_ENABLED=0", "-trimpath", "mod_timestamp:"} {
		if !strings.Contains(cfg, want) {
			t.Errorf(".goreleaser.yaml is missing %q", want)
		}
	}
}

// The release build injects the version through -X. If a variable is renamed on
// either side, `version` silently reports "dev" forever; nothing else notices.
func TestLdflagsTargetTheRealVersionVariables(t *testing.T) {
	cfg := repoFile(t, ".goreleaser.yaml")
	src := repoFile(t, "cmd/claude-readout/version.go")

	re := regexp.MustCompile(`-X main\.(\w+)=`)
	found := re.FindAllStringSubmatch(cfg, -1)
	if len(found) != 3 {
		t.Fatalf("expected 3 -X main.* ldflags (version, commit, date), got %d", len(found))
	}
	for _, m := range found {
		decl := regexp.MustCompile(`(?m)^\s*` + m[1] + `\s*=`)
		if !decl.MatchString(src) {
			t.Errorf("-X main.%s has no matching variable in cmd/claude-readout/version.go", m[1])
		}
	}
}

// archiveName renders the archive name_template the way goreleaser would.
func archiveName(t *testing.T, version, goos, goarch string) string {
	t.Helper()
	archives := yamlBlock(t, repoFile(t, ".goreleaser.yaml"), "archives")
	re := regexp.MustCompile(`(?m)^\s*name_template:\s*"([^"]+)"`)
	m := re.FindStringSubmatch(archives)
	if m == nil {
		t.Fatal("no archives.name_template in .goreleaser.yaml")
	}
	r := strings.NewReplacer(
		"{{ .ProjectName }}", "claude-readout",
		"{{ .Version }}", version,
		"{{ .Os }}", goos,
		"{{ .Arch }}", goarch,
	)
	name := r.Replace(m[1])
	if strings.Contains(name, "{{") {
		t.Fatalf("name_template uses a field this test does not know: %s", m[1])
	}
	if goos == "windows" {
		return name + ".zip"
	}
	return name + ".tar.gz"
}

// The installer builds the artefact name itself. If goreleaser's template and
// install.sh's string ever disagree, every curl install 404s — and only after a
// release, which is the worst possible time to find out.
func TestInstallScriptDerivesTheGoreleaserArchiveName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is the POSIX installer; Windows uses scoop/winget")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}

	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	const version = "1.2.3"
	cmd := exec.Command(sh, filepath.Join(root, "install.sh"),
		"--dry-run", "--version", "v"+version, "--prefix", t.TempDir())
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install.sh --dry-run failed: %v\n%s", err, out)
	}

	goarch := runtime.GOARCH
	want := archiveName(t, version, runtime.GOOS, goarch)
	if !strings.Contains(string(out), "archive:  "+want) {
		t.Errorf("install.sh would fetch a different archive than goreleaser builds.\nwant %s\ngot:\n%s", want, out)
	}
	// A dry run is only useful if it is honest about writing nothing.
	if strings.Contains(string(out), "Downloading") {
		t.Errorf("--dry-run downloaded something:\n%s", out)
	}
}

func TestInstallScriptDryRunWritesNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is the POSIX installer; Windows uses scoop/winget")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	prefix := t.TempDir()
	cmd := exec.Command(sh, filepath.Join(root, "install.sh"), "--dry-run", "--prefix", prefix)
	// No version pinned: a dry run must not need the network to say what it
	// would do.
	cmd.Env = append(os.Environ(), "CLAUDE_READOUT_LATEST_URL=http://127.0.0.1:1/nope")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("install.sh --dry-run failed: %v\n%s", err, out)
	}
	entries, err := os.ReadDir(prefix)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("--dry-run wrote %d entries into the prefix", len(entries))
	}
}

func TestInstallScriptCoversTheSamePlatformsAsTheFormula(t *testing.T) {
	sh := repoFile(t, "install.sh")
	// The POSIX installer handles the four non-Windows targets…
	for _, want := range []string{"os=darwin", "os=linux", "arch=amd64", "arch=arm64"} {
		if !strings.Contains(sh, want) {
			t.Errorf("install.sh does not handle %q", want)
		}
	}
	// …and says so, rather than failing obscurely, on Windows.
	for _, want := range []string{"MINGW*", "scoop install claude-readout", "winget install SteveVitali.claude-readout"} {
		if !strings.Contains(sh, want) {
			t.Errorf("install.sh's Windows path is missing %q", want)
		}
	}
}

// The in-repo formula is a copy of what goreleaser publishes (SPEC §11). Its
// version-specific fields cannot be real before the release, but everything
// else can be — and is checked here against the config that generates it.
func TestInRepoFormulaMatchesTheGoreleaserBrewsBlock(t *testing.T) {
	brews := yamlBlock(t, repoFile(t, ".goreleaser.yaml"), "brews")
	formula := repoFile(t, "Formula/claude-readout.rb")

	for key, ruby := range map[string]string{
		"description": `desc "%s"`,
		"homepage":    `homepage "%s"`,
		"license":     `license "%s"`,
	} {
		re := regexp.MustCompile(`(?m)^\s*` + key + `:\s*(.+)$`)
		m := re.FindStringSubmatch(brews)
		if m == nil {
			t.Fatalf("brews block has no %s", key)
		}
		value := strings.Trim(strings.TrimSpace(m[1]), `"`)
		if want := strings.Replace(ruby, "%s", value, 1); !strings.Contains(formula, want) {
			t.Errorf("Formula/claude-readout.rb is missing %q (from brews.%s)", want, key)
		}
	}
	// SPEC §12.2 names this test stanza explicitly.
	for _, want := range []string{
		`system "#{bin}/claude-readout", "version"`,
		`bin.install "claude-readout"`,
		`class ClaudeReadout < Formula`,
	} {
		if !strings.Contains(formula, want) {
			t.Errorf("Formula/claude-readout.rb is missing %q", want)
		}
	}

	// One url per non-Windows target, named exactly as goreleaser names them.
	version := regexp.MustCompile(`(?m)^\s*version "([^"]+)"`).FindStringSubmatch(formula)
	if version == nil {
		t.Fatal("Formula/claude-readout.rb has no version")
	}
	for _, target := range specTargets {
		want := archiveName(t, version[1], target.os, target.arch)
		got := strings.Contains(formula, want)
		if target.os == "windows" && got {
			t.Errorf("formula references the windows artefact %s; that is scoop's and winget's job", want)
		}
		if target.os != "windows" && !got {
			t.Errorf("formula has no url for %s", want)
		}
	}
}

// Invariant 10: the release flow ADDS one formula to a live tap that already
// serves claude-hibernate. Nothing here may ever name, or write outside of,
// that one file.
func TestReleaseFlowOnlyEverAddsToTheTap(t *testing.T) {
	brews := yamlBlock(t, repoFile(t, ".goreleaser.yaml"), "brews")
	for _, want := range []string{
		"name: homebrew-tap",
		"owner: SteveVitali",
		"directory: Formula",
		"name: claude-readout",
	} {
		if !strings.Contains(brews, want) {
			t.Errorf(".goreleaser.yaml's brews block is missing %q", want)
		}
	}
	for _, file := range []string{".goreleaser.yaml", ".github/workflows/release.yml", "install.sh"} {
		if strings.Contains(withoutComments(repoFile(t, file)), "claude-hibernate") {
			t.Errorf("%s names claude-hibernate; the release flow must never touch it", file)
		}
	}
}

func TestCIRunsTheThreeOSMatrixAndTheBudgetGate(t *testing.T) {
	ci := repoFile(t, ".github/workflows/ci.yml")
	// SPEC §12.1: the third one is the point.
	for _, runner := range []string{"ubuntu-latest", "macos-latest", "windows-latest"} {
		if !strings.Contains(ci, runner) {
			t.Errorf("ci.yml does not run on %s", runner)
		}
	}
	// Invariant 5 is gated by a named test, so removing the gate is a visible
	// edit rather than a benchmark nobody reads.
	if !strings.Contains(ci, "TestRenderP99") {
		t.Error("ci.yml does not run the p99 render gate (TestRenderP99)")
	}
	// All three block. A matrix entry that cannot fail the build proves
	// nothing, and Windows — whose own code paths no other runner executes —
	// spent one ticket advisory and does not go back. `continue-on-error` is
	// the only way to grant that quietly, so its absence is what is asserted:
	// re-introducing it is then a visible edit to this line rather than to a
	// workflow nobody re-reads.
	if strings.Contains(ci, "continue-on-error") {
		t.Error("ci.yml: no runner in the test matrix may be advisory (§12.1)")
	}
	if !strings.Contains(ci, "release-check.sh") {
		t.Error("ci.yml does not rehearse the release (scripts/release-check.sh)")
	}
}

// Invariant 14: nothing releases without a deliberate tag.
func TestReleaseWorkflowOnlyTriggersOnTags(t *testing.T) {
	wf := withoutComments(repoFile(t, ".github/workflows/release.yml"))
	head := wf[:strings.Index(wf, "jobs:")]
	for _, forbidden := range []string{"pull_request", "workflow_dispatch", "schedule"} {
		if strings.Contains(head, forbidden) {
			t.Errorf("release.yml can be triggered by %s; only a tag may release", forbidden)
		}
	}
	if !strings.Contains(head, "tags:") || !strings.Contains(head, "v*") {
		t.Error("release.yml does not trigger on v* tags")
	}
}

// withoutComments drops whole-line comments, so these tests assert about
// configuration rather than about prose that happens to mention it.
func withoutComments(src string) string {
	var b strings.Builder
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		b.WriteString(line)
		b.WriteString("\n")
	}
	return b.String()
}

func contains(hay []string, needle string) bool {
	for _, s := range hay {
		if s == needle {
			return true
		}
	}
	return false
}
