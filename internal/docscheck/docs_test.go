package docscheck

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// The documents these tests hold to the program. Adding one to the repo means
// adding it here; a doc nobody checks is a doc that drifts.
var docs = []string{
	"README.md",
	"SKILL.md",
	"CONTRIBUTING.md",
	"RELEASING.md",
	"CHANGELOG.md",
	"docs/ARCHITECTURE.md",
	"docs/CAPABILITIES.md",
}

// userFacing are the documents a reader arrives at without having decided to
// read a design document, and so the ones whose claims about configuration
// have to be exactly the shipped set rather than the intended one.
var userFacing = []string{"README.md", "SKILL.md", "docs/CAPABILITIES.md"}

func repoPath(rel string) string { return filepath.Join("..", "..", filepath.FromSlash(rel)) }

func repoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(repoPath(rel))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

// --- the CLI, as the program actually defines it ----------------------------

// cli is the command tree read back out of the built binary's own help, which
// is the only description of it that cannot disagree with the program.
type cli struct {
	// commands are full command paths, space-joined: "theme", "theme probe".
	commands map[string]bool
	// flags are every flag name the tree defines anywhere.
	flags map[string]bool
}

var (
	availableCommands = regexp.MustCompile(`(?s)Available Commands:\n(.*?)\n\n`)
	commandLine       = regexp.MustCompile(`(?m)^\s{2}([a-z][a-z-]*)\s{2,}\S`)
	flagToken         = regexp.MustCompile(`--[a-z][a-z0-9-]*`)
	inlineCode        = regexp.MustCompile("`([^`\n]+)`")
	fencedCode        = regexp.MustCompile("(?s)```[a-z]*\n(.*?)```")
	statusLine        = regexp.MustCompile(`(?m)^.*◆ .*$`)
)

// codeOf returns the parts of a document that present themselves as things to
// type: inline code spans and fenced blocks. Prose is deliberately excluded —
// "claude-readout does not phone home" is a sentence, not a claim that `does`
// is a subcommand, and a checker that cannot tell the difference makes writing
// the docs worse rather than better. A drawn status line is excluded for the
// same reason: in "claude-readout main" it is naming a folder and a branch.
func codeOf(src string) []string {
	var out []string
	for _, m := range inlineCode.FindAllStringSubmatch(src, -1) {
		out = append(out, m[1])
	}
	for _, m := range fencedCode.FindAllStringSubmatch(src, -1) {
		out = append(out, statusLine.ReplaceAllString(m[1], ""))
	}
	return out
}

// buildCLI builds the binary and walks `--help` from the root down.
func buildCLI(t *testing.T) cli {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not available")
	}

	bin := filepath.Join(t.TempDir(), "claude-readout")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "./cmd/claude-readout")
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	c := cli{commands: map[string]bool{}, flags: map[string]bool{}}
	var walk func(path []string)
	walk = func(path []string) {
		out, err := exec.Command(bin, append(append([]string{}, path...), "--help")...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s --help: %v\n%s", strings.Join(path, " "), err, out)
		}
		help := string(out)
		for _, f := range flagToken.FindAllString(help, -1) {
			c.flags[f] = true
		}
		m := availableCommands.FindStringSubmatch(help)
		if m == nil {
			return
		}
		for _, line := range commandLine.FindAllStringSubmatch(m[1], -1) {
			sub := line[1]
			if sub == "help" {
				continue
			}
			child := append(append([]string{}, path...), sub)
			c.commands[strings.Join(child, " ")] = true
			walk(child)
		}
	}
	walk(nil)
	if len(c.commands) == 0 {
		t.Fatal("read no commands out of --help; the parser, not the CLI, is probably wrong")
	}
	return c
}

// --- 1. --help ↔ docs parity ------------------------------------------------

// Every `claude-readout <something>` in the docs must be a command that
// exists. This is the claim that rots first: a command gets renamed, and the
// README goes on recommending the old name to the one reader who has not used
// the tool before.
func TestEveryCommandTheDocsNameExists(t *testing.T) {
	c := buildCLI(t)

	// Two words, so that `theme probe` is checked as a path and not as a
	// command named `theme` followed by prose.
	invocation := regexp.MustCompile(`claude-readout ((?:--)?[a-z][a-z0-9-]*)(?: ((?:--)?[a-z][a-z0-9-]*))?`)

	// The planned surfaces are named on purpose and do not exist on purpose.
	// TestNoDocumentAdvertisesAnUnshippedFeature is what holds those mentions
	// to saying so; this test would only object that they are missing.
	deferred := map[string]bool{"configure": true, "prompt": true}

	for _, doc := range docs {
		for _, code := range codeOf(repoFile(t, doc)) {
			for _, m := range invocation.FindAllStringSubmatch(code, -1) {
				first, second := m[1], m[2]
				if strings.HasPrefix(first, "--") {
					continue // `claude-readout --help`; flags are checked below.
				}
				if deferred[first] {
					if c.commands[first] {
						t.Errorf("%s: `%s` ships now; drop it from this test's deferred list "+
							"and from the planned markers in the docs", doc, first)
					}
					continue
				}
				if !c.commands[first] {
					t.Errorf("%s: names `claude-readout %s`, which is not a command", doc, first)
					continue
				}
				if second == "" || strings.HasPrefix(second, "--") {
					continue
				}
				// A second bare word is a subcommand only if the parent has
				// any; otherwise it is an argument or the start of a comment.
				if hasSubcommands(c, first) && !c.commands[first+" "+second] {
					t.Errorf("%s: names `claude-readout %s %s`, which is not a command",
						doc, first, second)
				}
			}
		}
	}
}

// An exemption nobody exercises is a hole in the check that reads like a
// rule. Every entry has to earn its place by appearing in a document.
func TestEveryFlagExemptionIsStillNeeded(t *testing.T) {
	var everything strings.Builder
	for _, doc := range docs {
		everything.WriteString(repoFile(t, doc))
	}
	for flag, owner := range notCLIFlags {
		if !strings.Contains(everything.String(), flag) {
			t.Errorf("notCLIFlags exempts %s (%s), but no document mentions it; drop the entry",
				flag, owner)
		}
	}
}

func hasSubcommands(c cli, parent string) bool {
	for cmd := range c.commands {
		if strings.HasPrefix(cmd, parent+" ") {
			return true
		}
	}
	return false
}

// notCLIFlags are flags the docs mention that belong to something other than
// this binary. Each one is listed with its owner so that the exemption is a
// statement rather than a hole.
var notCLIFlags = map[string]string{
	"--prefix":     "install.sh",
	"--version":    "install.sh (the CLI spells it `version`)",
	"--snapshot":   "goreleaser",
	"--clean":      "goreleaser",
	"--skip-build": "scripts/release-check.sh",
	"--porcelain":  "git",
	"--verbose":    "SPEC §9's recorded deviation: named there, implemented by no command",
}

// Every flag the docs spell must exist somewhere in the CLI. A flag that was
// renamed leaves the old name in a code block, where it reads as authoritative.
func TestEveryFlagTheDocsNameExists(t *testing.T) {
	c := buildCLI(t)

	for _, doc := range docs {
		for _, code := range codeOf(repoFile(t, doc)) {
			for _, flag := range flagToken.FindAllString(code, -1) {
				if _, elsewhere := notCLIFlags[flag]; elsewhere {
					continue
				}
				if !c.flags[flag] {
					t.Errorf("%s: names the flag %s, which no command defines "+
						"(if it belongs to another tool, add it to notCLIFlags with its owner)", doc, flag)
				}
			}
		}
	}
}

// The inverse, for the two documents that promise to be complete: every
// top-level command must be listed in the README's command table and in the
// skill's command reference. A command nobody can find might as well not ship.
func TestEveryTopLevelCommandIsDocumented(t *testing.T) {
	c := buildCLI(t)
	readme := repoFile(t, "README.md")
	skill := repoFile(t, "SKILL.md")

	for cmd := range c.commands {
		if strings.Contains(cmd, " ") {
			continue
		}
		// A parent command is documented as `theme list | show | probe`, so
		// the opening backtick plus the name is the honest thing to look for.
		documented := func(src string) bool {
			return strings.Contains(src, "`"+cmd+"`") ||
				strings.Contains(src, "`"+cmd+" ") ||
				strings.Contains(src, "claude-readout "+cmd)
		}
		if !documented(readme) {
			t.Errorf("README.md does not document the `%s` command", cmd)
		}
		if !documented(skill) {
			t.Errorf("SKILL.md does not document the `%s` command", cmd)
		}
	}
}

// --- 2. nothing advertises what does not ship -------------------------------

// unshipped are the planned surfaces (SPEC §9, §13.2, §13.3) and the channels
// that are built but not published. A user-facing document may not mention
// them at all unless the mention is explicitly marked; docs/ARCHITECTURE.md may
// describe them because it is the design document, but only with the marker.
var unshipped = []struct {
	token string
	what  string
}{
	{"claude-readout configure", "the configure TUI"},
	{"claude-readout prompt", "the shell prompt"},
	{`palette = "solarized"`, "the solarized palette"},
	{`palette = "nord"`, "the nord palette"},
	{`palette = "gruvbox"`, "the gruvbox palette"},
	{`palette = "cvd"`, "the cvd palette"},
}

// A mention is allowed when the line, or the line before it, says so.
var markers = []string{"planned", "Planned", "not shipped", "not published", "does not ship"}

func TestNoDocumentAdvertisesAnUnshippedFeature(t *testing.T) {
	for _, doc := range docs {
		lines := strings.Split(repoFile(t, doc), "\n")
		for i, line := range lines {
			for _, u := range unshipped {
				if !strings.Contains(line, u.token) {
					continue
				}
				context := line
				if i > 0 {
					context = lines[i-1] + "\n" + line
				}
				if i+1 < len(lines) {
					context += "\n" + lines[i+1]
				}
				if !containsAny(context, markers) {
					t.Errorf("%s:%d mentions %s without saying it is unshipped:\n  %s",
						doc, i+1, u.what, strings.TrimSpace(line))
				}
			}
		}
	}
}

// The two Windows package managers are generated and not published, and the
// README is the document that would mislead someone into trying them.
func TestScoopAndWingetAreNotClaimedAsAvailable(t *testing.T) {
	readme := repoFile(t, "README.md")
	for _, cmd := range []string{"scoop install claude-readout", "winget install"} {
		if strings.Contains(readme, cmd) {
			t.Errorf("README.md gives `%s` as an install command, but neither manifest "+
				"is published (.goreleaser.yaml sets skip_upload: true)", cmd)
		}
	}
	if !strings.Contains(readme, "not published yet") {
		t.Error("README.md does not say that the Scoop and winget packages are unpublished")
	}
	// And the claim above must stay true of the config that decides it.
	gor := repoFile(t, ".goreleaser.yaml")
	for _, block := range []string{"scoops:", "winget:"} {
		i := strings.Index(gor, "\n"+block)
		if i < 0 {
			t.Fatalf(".goreleaser.yaml has no %s block", block)
		}
		if !strings.Contains(gor[i:], "skip_upload: true") {
			t.Errorf(".goreleaser.yaml %s no longer skips upload; the README says it is unpublished", block)
		}
	}
}

// The one command-line surface §9 describes and no command implements. If
// `--verbose` ever arrives, this test is the reminder that §9 already
// documents it and the deviation note must go.
func TestTheVerboseGlobalIsStillRecordedAsUnimplemented(t *testing.T) {
	c := buildCLI(t)
	spec := repoFile(t, "docs/ARCHITECTURE.md")
	if c.flags["--verbose"] {
		t.Error("--verbose is implemented now; remove §9's deviation note in docs/ARCHITECTURE.md")
		return
	}
	if !strings.Contains(spec, "`--verbose` is implemented by no command") {
		t.Error("docs/ARCHITECTURE.md §9 no longer records that --verbose is unimplemented")
	}
}

// --- 3. links ---------------------------------------------------------------

var (
	mdLink  = regexp.MustCompile(`\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	heading = regexp.MustCompile(`(?m)^#{1,6}\s+(.*)$`)
)

func TestEveryRelativeLinkResolves(t *testing.T) {
	for _, doc := range docs {
		src := repoFile(t, doc)
		dir := filepath.Dir(repoPath(doc))
		anchors := anchorsOf(src)

		for _, m := range mdLink.FindAllStringSubmatch(src, -1) {
			target := m[1]
			switch {
			case strings.HasPrefix(target, "http://"), strings.HasPrefix(target, "https://"),
				strings.HasPrefix(target, "mailto:"):
				continue
			case strings.HasPrefix(target, "#"):
				if !anchors[strings.ToLower(target[1:])] {
					t.Errorf("%s: link to %s, which is not a heading in this document", doc, target)
				}
				continue
			}
			path, frag, _ := strings.Cut(target, "#")
			full := filepath.Join(dir, filepath.FromSlash(path))
			if _, err := os.Stat(full); err != nil {
				t.Errorf("%s: link to %q, which does not exist", doc, target)
				continue
			}
			if frag == "" {
				continue
			}
			b, err := os.ReadFile(full)
			if err != nil {
				continue // a link into a directory or a binary; the file exists.
			}
			if !anchorsOf(string(b))[strings.ToLower(frag)] {
				t.Errorf("%s: link to %q, but %s has no such heading", doc, target, path)
			}
		}
	}
}

// anchorsOf renders GitHub's heading-to-anchor rule closely enough for the
// headings this repo actually writes: lowercase, punctuation dropped, spaces
// to hyphens.
func anchorsOf(src string) map[string]bool {
	drop := regexp.MustCompile(`[^\w\- ]`)
	out := map[string]bool{}
	for _, m := range heading.FindAllStringSubmatch(src, -1) {
		text := strings.ToLower(strings.TrimSpace(m[1]))
		text = strings.ReplaceAll(text, "`", "")
		text = drop.ReplaceAllString(text, "")
		out[strings.ReplaceAll(strings.TrimSpace(text), " ", "-")] = true
	}
	return out
}

// Every file docs/ARCHITECTURE.md §11 lists must be in the repository. The layout
// section is a promise about the tree, and it is the first thing to go stale.
func TestTheRepositoryLayoutSectionIsTrue(t *testing.T) {
	spec := repoFile(t, "docs/ARCHITECTURE.md")
	start := strings.Index(spec, "## 11. Repository layout")
	if start < 0 {
		t.Fatal("docs/ARCHITECTURE.md has no §11")
	}
	block := spec[start:]
	open := strings.Index(block, "```")
	end := strings.Index(block[open+3:], "```")
	if open < 0 || end < 0 {
		t.Fatal("§11 has no fenced layout block")
	}

	for _, line := range strings.Split(block[open+3:open+3+end], "\n") {
		name, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		if name == "" {
			continue
		}
		if _, err := os.Stat(repoPath(strings.TrimSuffix(name, "/"))); err != nil {
			t.Errorf("§11 lists %q, which is not in the repository", name)
		}
	}
}

// --- 4. the capability tables describe the code -----------------------------

// docs/CAPABILITIES.md's requirement table is the artefact §14 expects other
// people to cite. It has to agree with the gate the program actually applies.
func TestCapabilityTierRequirementsMatchTheCode(t *testing.T) {
	src := repoFile(t, "docs/CAPABILITIES.md")

	for _, tier := range caps.Tiers() {
		row := tableRow(src, "`"+string(tier)+"`")
		if row == "" {
			t.Errorf("docs/CAPABILITIES.md has no requirements row for tier %q", tier)
			continue
		}
		for _, r := range caps.TierRequires(tier) {
			// Every required codepoint must be named in the row, either
			// outright or inside one of its ranges ("U+258F…U+2589").
			if !strings.Contains(row, codepoint(r)) && !rowCoversRange(row, r) {
				t.Errorf("docs/CAPABILITIES.md's %q row does not name %s, which the tier requires",
					tier, codepoint(r))
			}
		}
	}

	// And nothing the table claims is required may have been dropped from the
	// gate, or the document over-promises.
	nerd := tableRow(src, "`nerdfont`")
	for _, r := range []rune{0xE0A0, 0xE0B0, 0xE0B1, 0xF219, 0xF407} {
		if strings.Contains(nerd, codepoint(r)) && !containsRune(caps.TierRequires(caps.NerdFont), r) {
			t.Errorf("docs/CAPABILITIES.md says %s is required for nerdfont; the code does not require it",
				codepoint(r))
		}
	}
}

// The measured-fonts table is a published measurement, so it is re-derived
// from the fixtures rather than trusted.
func TestMeasuredFontTableMatchesTheFixtures(t *testing.T) {
	src := repoFile(t, "docs/CAPABILITIES.md")

	for _, f := range []struct {
		file string
		tier caps.Tier
	}{
		{"monaco.ttf", caps.Unicode},
		{"cascadia-code.ttf", caps.Extended},
		{"dejavu-sans-mono.ttf", caps.Extended},
		{"cascadia-code-nf.ttf", caps.NerdFont},
	} {
		b, err := os.ReadFile(repoPath("internal/caps/testdata/fonts/" + f.file))
		if err != nil {
			t.Fatalf("read fixture %s: %v", f.file, err)
		}
		cov, err := caps.ParseFont(b)
		if err != nil {
			t.Fatalf("parse %s: %v", f.file, err)
		}
		family, ok := caps.FamilyOf(b)
		if !ok {
			t.Fatalf("%s: no family name", f.file)
		}
		got := caps.TierFor(cov)
		if got != f.tier {
			t.Fatalf("%s measures as %q, not %q — the fixture changed", f.file, got, f.tier)
		}

		row := tableRow(src, family)
		if row == "" {
			t.Errorf("docs/CAPABILITIES.md has no row for %s", family)
			continue
		}
		if !strings.Contains(row, "`"+string(got)+"`") {
			t.Errorf("docs/CAPABILITIES.md's %s row must name the tier `%s`, which is what the "+
				"fixture measures. The row reads:\n  %s", family, got, strings.TrimSpace(row))
		}
		if count := thousands(cov.Count()); !strings.Contains(row, count) {
			t.Errorf("docs/CAPABILITIES.md says %s maps a different number of codepoints; it maps %s",
				family, count)
		}
	}
}

// --- 5. the configuration the README hands out actually parses --------------

// The README's TOML sample is the one piece of documentation a reader will
// copy verbatim into a file the program then has to read.
func TestReadmeConfigSampleParsesCleanly(t *testing.T) {
	readme := repoFile(t, "README.md")
	sample := fencedBlock(readme, "toml")
	if sample == "" {
		t.Fatal("README.md has no ```toml block")
	}

	_, problems := config.Parse("README.md", []byte(sample))
	for _, p := range problems {
		t.Errorf("README.md's config sample: %s", p)
	}
}

// The README shows one session at four widths. Those lines are output, so they
// are checked against the golden file that draws the same session.
func TestReadmeNarrowWindowExampleIsRealOutput(t *testing.T) {
	golden := repoFile(t, "testdata/golden/shrink/everyday.txt")
	shown := regexp.MustCompile(`(?m)^ *\d+  ◆ .*$`).FindAllString(repoFile(t, "README.md"), -1)
	if len(shown) < 3 {
		t.Fatalf("README.md shows %d widths; expected the narrow-window example", len(shown))
	}
	for _, line := range shown {
		if !strings.Contains(golden, line+"\n") {
			t.Errorf("README.md shows a line the program does not draw:\n  %s", line)
		}
	}
}

// Every segment kind the docs enumerate must be a kind the program registers,
// and every registered kind must be documented — a kind that exists and is
// undocumented is a feature nobody can use.
func TestDocumentedSegmentKindsMatchTheRegistry(t *testing.T) {
	readme := repoFile(t, "README.md")
	skill := repoFile(t, "SKILL.md")

	for _, kind := range segment.Kinds() {
		k := string(kind)
		for _, d := range []struct{ name, src string }{{"README.md", readme}, {"SKILL.md", skill}} {
			if !strings.Contains(d.src, "`"+k+"`") {
				t.Errorf("%s does not document the %q segment kind", d.name, k)
			}
		}
	}
}

// --- 6. install channels ----------------------------------------------------

// The README's install instructions have to name the same artefacts the
// release actually produces, or the first thing a new user does fails.
func TestInstallInstructionsMatchTheArtefacts(t *testing.T) {
	readme := repoFile(t, "README.md")
	installer := repoFile(t, "install.sh")
	gor := repoFile(t, ".goreleaser.yaml")

	if !strings.Contains(readme, "brew install SteveVitali/tap/claude-readout") {
		t.Error("README.md does not give the Homebrew install command")
	}
	if !strings.Contains(gor, "name: homebrew-tap") {
		t.Error(".goreleaser.yaml no longer publishes to homebrew-tap, but the README says brew install works")
	}

	const rawURL = "https://raw.githubusercontent.com/SteveVitali/claude-readout/main/install.sh"
	if !strings.Contains(readme, rawURL) {
		t.Errorf("README.md does not give the curl one-liner for %s", rawURL)
	}
	if !strings.Contains(installer, rawURL) {
		t.Error("install.sh's own usage no longer matches the URL the README publishes")
	}

	const goInstall = "go install github.com/SteveVitali/claude-readout/cmd/claude-readout@latest"
	if !strings.Contains(readme, goInstall) {
		t.Error("README.md does not give the `go install` path")
	}
	mod := repoFile(t, "go.mod")
	if !strings.Contains(mod, "module github.com/SteveVitali/claude-readout") {
		t.Error("the module path changed; README.md's `go install` line is wrong")
	}
}

// The environment variables the README lists are the ones the program reads.
// This is the contract invariant most easily broken by adding a knob.
func TestDocumentedEnvironmentVariablesAreReal(t *testing.T) {
	readme := repoFile(t, "README.md")
	for _, key := range []string{
		config.EnvConfig, config.EnvPreset, config.EnvPalette, config.EnvZoneDiv,
		config.EnvJitter, config.EnvMeterStyle,
		caps.EnvTheme, caps.EnvColorDepth, caps.EnvGlyphs, caps.EnvWidth,
	} {
		if !strings.Contains(readme, key) {
			t.Errorf("README.md does not document %s, which the program reads", key)
		}
	}

	named := regexp.MustCompile(`CLAUDE_READOUT_[A-Z_]+`)
	known := map[string]bool{}
	for _, k := range []string{
		config.EnvConfig, config.EnvPreset, config.EnvPalette, config.EnvZoneDiv,
		config.EnvJitter, config.EnvMeterStyle,
		caps.EnvTheme, caps.EnvColorDepth, caps.EnvGlyphs, caps.EnvWidth,
	} {
		known[k] = true
	}
	// The fixture-font generator's per-fixture override is documented in
	// PROVENANCE.md and is not a runtime knob.
	known["CLAUDE_READOUT_FONT_"] = true

	for _, doc := range userFacing {
		for _, k := range named.FindAllString(repoFile(t, doc), -1) {
			if !known[k] && !strings.HasPrefix(k, "CLAUDE_READOUT_FONT_") {
				t.Errorf("%s names %s, which the program does not read", doc, k)
			}
		}
	}
}

// --- 7. the spec's own cross-references -------------------------------------

// §8 cited a "§7.5" that never existed, and nothing caught it for the length
// of the build. Every §-reference must resolve to a heading.
func TestSpecHasNoDanglingSectionReference(t *testing.T) {
	spec := repoFile(t, "docs/ARCHITECTURE.md")

	sections := map[string]bool{}
	for _, m := range heading.FindAllStringSubmatch(spec, -1) {
		if num, _, ok := strings.Cut(strings.TrimSpace(m[1]), " "); ok {
			sections[strings.TrimSuffix(num, ".")] = true
		}
	}
	if len(sections) < 10 {
		t.Fatalf("read only %d numbered sections out of the spec; the parser is wrong", len(sections))
	}

	// `§13 rule 5` and `§15/M0` are references to a section, not to a
	// subsection, so only the leading number is resolved.
	ref := regexp.MustCompile(`§(\d+(?:\.\d+)*)`)
	var missing []string
	for _, m := range ref.FindAllStringSubmatch(spec, -1) {
		if !sections[m[1]] {
			missing = append(missing, "§"+m[1])
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		t.Errorf("docs/ARCHITECTURE.md refers to sections that do not exist: %s",
			strings.Join(dedupe(missing), ", "))
	}
}

// --- helpers ----------------------------------------------------------------

// tableRow returns the first markdown table row containing key.
func tableRow(src, key string) string {
	for _, line := range strings.Split(src, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "|") && strings.Contains(line, key) {
			return line
		}
	}
	return ""
}

// fencedBlock returns the first fenced code block with the given info string.
func fencedBlock(src, lang string) string {
	open := strings.Index(src, "```"+lang+"\n")
	if open < 0 {
		return ""
	}
	rest := src[open+len("```"+lang+"\n"):]
	end := strings.Index(rest, "```")
	if end < 0 {
		return ""
	}
	return rest[:end]
}

// codepoint renders a rune the way the tables spell it. The width is a
// minimum rather than a truncation: nerd-font ranges above the BMP need five
// digits and must not silently render as four.
func codepoint(r rune) string { return fmt.Sprintf("U+%04X", r) }

// rowCoversRange reports whether the row names a range like "U+258F…U+2589"
// that contains r.
var rangeRef = regexp.MustCompile(`U\+([0-9A-F]{4})\s*(?:…|\.\.\.|\.\.|-|—)\s*U\+([0-9A-F]{4})`)

func rowCoversRange(row string, r rune) bool {
	for _, m := range rangeRef.FindAllStringSubmatch(row, -1) {
		lo, hi := parseHex(m[1]), parseHex(m[2])
		if lo > hi {
			lo, hi = hi, lo
		}
		if r >= lo && r <= hi {
			return true
		}
	}
	return false
}

func parseHex(s string) rune {
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0
	}
	return rune(v)
}

func containsRune(rs []rune, r rune) bool {
	for _, x := range rs {
		if x == r {
			return true
		}
	}
	return false
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// thousands renders 1624 as "1,624", the form the tables are written in.
func thousands(n int) string {
	s := []byte{}
	digits := []byte{}
	for n > 0 {
		digits = append(digits, byte('0'+n%10))
		n /= 10
	}
	if len(digits) == 0 {
		return "0"
	}
	for i := len(digits) - 1; i >= 0; i-- {
		s = append(s, digits[i])
		if i > 0 && i%3 == 0 {
			s = append(s, ',')
		}
	}
	return string(s)
}
