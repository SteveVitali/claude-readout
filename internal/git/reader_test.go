package git_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/git"
)

func TestParsePorcelainV2(t *testing.T) {
	out := `# branch.oid 1234567890abcdef1234567890abcdef12345678
# branch.head feature/x
# branch.upstream origin/feature/x
# branch.ab +2 -3
1 M. N... 100644 100644 100644 aaa bbb staged.go
1 .M N... 100644 100644 100644 aaa bbb unstaged.go
1 MM N... 100644 100644 100644 aaa bbb both.go
2 R. N... 100644 100644 100644 aaa bbb R100 new.go	old.go
u UU N... 100644 100644 100644 100644 aaa bbb ccc conflict.go
? untracked-one.go
? untracked-two.go
`
	var s git.State
	git.Parse(out, &s)

	if s.Branch != "feature/x" {
		t.Errorf("Branch = %q", s.Branch)
	}
	if s.OID != "1234567" {
		t.Errorf("OID = %q, want the short form", s.OID)
	}
	if s.Ahead != 2 || s.Behind != 3 {
		t.Errorf("drift = +%d -%d, want +2 -3", s.Ahead, s.Behind)
	}
	// "both.go" is staged and unstaged; the rename counts as staged.
	if s.Staged != 3 {
		t.Errorf("Staged = %d, want 3", s.Staged)
	}
	if s.Unstaged != 2 {
		t.Errorf("Unstaged = %d, want 2", s.Unstaged)
	}
	if s.Untracked != 2 {
		t.Errorf("Untracked = %d, want 2", s.Untracked)
	}
	if s.Conflict != 1 {
		t.Errorf("Conflict = %d, want 1", s.Conflict)
	}
}

func TestParseCleanRepository(t *testing.T) {
	var s git.State
	git.Parse("# branch.oid abc1234567\n# branch.head main\n", &s)
	if s.Branch != "main" {
		t.Errorf("Branch = %q", s.Branch)
	}
	if s.Staged+s.Unstaged+s.Untracked+s.Conflict+s.Ahead+s.Behind != 0 {
		t.Errorf("a clean repository reported changes: %+v", s)
	}
}

// A detached HEAD has no branch name worth printing; the short oid is what
// identifies where you are.
func TestParseDetachedHead(t *testing.T) {
	var s git.State
	git.Parse("# branch.oid abcdef1234567\n# branch.head (detached)\n", &s)
	if s.Branch != "abcdef1" {
		t.Errorf("Branch = %q, want the short oid", s.Branch)
	}

	var noOID git.State
	git.Parse("# branch.head (detached)\n", &noOID)
	if noOID.Branch != "detached" {
		t.Errorf("Branch = %q, want %q", noOID.Branch, "detached")
	}
}

// A branch name may contain a space; only the first two fields are structure.
func TestParseBranchNameWithSpace(t *testing.T) {
	var s git.State
	git.Parse("# branch.head feature/a b\n", &s)
	if s.Branch != "feature/a b" {
		t.Errorf("Branch = %q", s.Branch)
	}
}

// Malformed output degrades to nothing rather than taking the render with it.
// A truncated status field is short enough to be unreadable, so it is skipped
// rather than indexed into.
func TestParseIgnoresJunk(t *testing.T) {
	var s git.State
	git.Parse("garbage\n\n# branch.ab nonsense\n# branch.ab\n1\n1 x\n2\nu\n", &s)
	if s != (git.State{}) {
		t.Errorf("junk produced state: %+v", s)
	}
}

// A directory that is not a repository is not an error; it renders as nothing.
func TestReadNonRepository(t *testing.T) {
	dir := t.TempDir()
	if got := (git.Reader{}).Read(git.Request{Cwd: dir}); got != (git.State{}) {
		t.Errorf("Read(non-repo) = %+v, want the zero value", got)
	}
	if got := (git.Reader{}).Read(git.Request{}); got != (git.State{}) {
		t.Errorf("Read(empty cwd) = %+v, want the zero value", got)
	}
}

func TestReadRealRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-b", "trunk"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "T"},
		{"commit", "--allow-empty", "-m", "first"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		// Keep the developer's own git config out of the fixture.
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := (git.Reader{}).Read(git.Request{Cwd: dir})
	if got.Branch != "trunk" {
		t.Errorf("Branch = %q, want trunk", got.Branch)
	}
	if got.Untracked != 1 {
		t.Errorf("Untracked = %d, want 1", got.Untracked)
	}
	if got.Repo != filepath.Base(dir) {
		t.Errorf("Repo = %q, want the directory name %q", got.Repo, filepath.Base(dir))
	}

	// The hint is what the user calls the project, and outranks the basename.
	if hinted := (git.Reader{}).Read(git.Request{Cwd: dir, RepoHint: "my-project"}); hinted.Repo != "my-project" {
		t.Errorf("Repo = %q, want the hint", hinted.Repo)
	}
}

// A repository with no commits yet reports an oid of "(initial)". The short
// form of that is not an oid, but it is never shown either: the branch name is
// what renders.
func TestParseInitialCommit(t *testing.T) {
	var s git.State
	git.Parse("# branch.oid (initial)\n# branch.head main\n? README.md\n", &s)
	if s.Branch != "main" {
		t.Errorf("Branch = %q, want main", s.Branch)
	}
	if s.Untracked != 1 {
		t.Errorf("Untracked = %d, want 1", s.Untracked)
	}
}

// git writes LF, but a status read through a Windows pipe can arrive with CRLF
// endings; a stray carriage return must not become part of a branch name.
func TestParseTolerantOfCRLF(t *testing.T) {
	var s git.State
	git.Parse("# branch.oid abc1234567\r\n# branch.head main\r\n? new.go\r\n", &s)
	if s.Branch != "main" {
		t.Errorf("Branch = %q, want main with no carriage return", s.Branch)
	}
	if s.Untracked != 1 {
		t.Errorf("Untracked = %d, want 1", s.Untracked)
	}
}

// Every state the line can show, produced by the real git that is installed
// rather than by a fixture of what its output looked like once. A parse fixture
// that has drifted from the format still passes; this does not.
func TestReadRealRepositoryEveryState(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	git_ := func(cwd string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = cwd
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// An upstream to drift from, so ahead/behind are real rather than asserted.
	upstream := t.TempDir()
	git_(upstream, "init", "--bare", "-b", "main")
	git_(dir, "init", "-b", "main")
	write("tracked.go", "one\n")
	git_(dir, "add", ".")
	git_(dir, "commit", "-m", "first")
	git_(dir, "remote", "add", "origin", upstream)
	git_(dir, "push", "-u", "origin", "main")

	// One commit ahead, and one behind: another clone pushes while we sit here.
	other := t.TempDir()
	git_(other, "clone", upstream, ".")
	if err := os.WriteFile(filepath.Join(other, "theirs.go"), []byte("theirs\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git_(other, "add", ".")
	git_(other, "commit", "-m", "theirs")
	git_(other, "push")

	write("tracked.go", "two\n")
	git_(dir, "commit", "-am", "ours")
	git_(dir, "fetch")

	write("staged.go", "s\n")
	git_(dir, "add", "staged.go")
	write("tracked.go", "three\n") // committed, then dirtied again: unstaged
	write("untracked.go", "u\n")

	got := (git.Reader{}).Read(git.Request{Cwd: dir})
	if got.Branch != "main" {
		t.Errorf("Branch = %q, want main", got.Branch)
	}
	if got.Ahead != 1 || got.Behind != 1 {
		t.Errorf("drift = ahead %d behind %d, want 1 and 1", got.Ahead, got.Behind)
	}
	if got.Staged != 1 {
		t.Errorf("Staged = %d, want 1", got.Staged)
	}
	if got.Unstaged != 1 {
		t.Errorf("Unstaged = %d, want 1", got.Unstaged)
	}
	if got.Untracked != 1 {
		t.Errorf("Untracked = %d, want 1", got.Untracked)
	}
	if got.Conflict != 0 {
		t.Errorf("Conflict = %d, want 0", got.Conflict)
	}

	// A detached HEAD reports the short oid rather than "(detached)".
	head := strings.TrimSpace(git_(dir, "rev-parse", "HEAD"))
	git_(dir, "checkout", "--detach", head)
	if det := (git.Reader{}).Read(git.Request{Cwd: dir}); det.Branch != head[:7] {
		t.Errorf("detached Branch = %q, want the short oid %q", det.Branch, head[:7])
	}
}

// Reading must not write to the repository. A `git status` that may save the
// index holds .git/index.lock while it runs, and one that is killed at the
// timeout leaves the lock behind.
func TestReadLeavesTheIndexAlone(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	// The control below needs git's default, whatever the caller has set.
	t.Setenv("GIT_OPTIONAL_LOCKS", "1")
	dir := t.TempDir()
	git_ := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	index := func() string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, ".git", "index"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	git_("init", "-b", "main")
	tracked := filepath.Join(dir, "tracked.go")
	if err := os.WriteFile(tracked, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git_("add", ".")
	git_("commit", "-m", "first")
	// Same content, another time: this is what makes `status` want to save.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(tracked, old, old); err != nil {
		t.Fatal(err)
	}

	before := index()
	if got := (git.Reader{}).Read(git.Request{Cwd: dir}); got.Branch != "main" || got.Unstaged != 0 {
		t.Fatalf("state = %+v, want a clean main", got)
	}
	if index() != before {
		t.Error("Read rewrote the index, so it takes .git/index.lock")
	}
	// The control: without the setting, the same command does rewrite it.
	git_("status", "--porcelain=v2", "--branch")
	if index() == before {
		t.Error("a plain git status left the index alone too, so this test proves nothing")
	}
}

// A real merge conflict, counted.
func TestReadRealRepositoryConflict(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
			"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com",
			"GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com")
		out, _ := cmd.CombinedOutput() // the merge is expected to fail
		return string(out)
	}
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	run("init", "-b", "main")
	write("base\n")
	run("add", ".")
	run("commit", "-m", "base")
	run("checkout", "-b", "side")
	write("side\n")
	run("commit", "-am", "side")
	run("checkout", "main")
	write("main\n")
	run("commit", "-am", "main")
	run("merge", "side")

	if got := (git.Reader{}).Read(git.Request{Cwd: dir}); got.Conflict != 1 {
		t.Errorf("Conflict = %d, want 1 (status was:\n%s)", got.Conflict, run("status", "--porcelain=v2", "--branch"))
	}
}
