package git_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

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
	if got := git.Read(dir, ""); got != (git.State{}) {
		t.Errorf("Read(non-repo) = %+v, want the zero value", got)
	}
	if got := git.Read("", ""); got != (git.State{}) {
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

	got := git.Read(dir, "")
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
	if hinted := git.Read(dir, "my-project"); hinted.Repo != "my-project" {
		t.Errorf("Repo = %q, want the hint", hinted.Repo)
	}
}
