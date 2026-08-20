package fileedit_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SteveVitali/claude-readout/internal/fileedit"
)

func TestAtomicCreatesDirectoriesAndReplaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.toml")
	if err := fileedit.Atomic(path, "first\n"); err != nil {
		t.Fatal(err)
	}
	if err := fileedit.Atomic(path, "second\n"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "second\n" {
		t.Errorf("got %q", got)
	}
	// The temporary file is renamed, never left behind.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("directory holds %d entries, want just the file", len(entries))
	}
}

func TestBackupKeepsWhatWasThere(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := fileedit.Backup(path, "{}\n"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path + fileedit.BackupSuffix)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "{}\n" {
		t.Errorf("backup = %q", got)
	}
}

func TestReadIfExists(t *testing.T) {
	dir := t.TempDir()
	if _, existed, err := fileedit.ReadIfExists(filepath.Join(dir, "absent")); err != nil || existed {
		t.Errorf("absent file: existed=%v err=%v", existed, err)
	}
	path := filepath.Join(dir, "present")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, existed, err := fileedit.ReadIfExists(path)
	if err != nil || !existed || got != "hello" {
		t.Errorf("present file: %q %v %v", got, existed, err)
	}
}

func TestTilde(t *testing.T) {
	home := filepath.FromSlash("/home/me")
	for _, tc := range []struct{ path, want string }{
		{filepath.Join(home, ".claude", "settings.json"), filepath.FromSlash("~/.claude/settings.json")},
		{home, "~"},
		{filepath.FromSlash("/etc/hosts"), filepath.FromSlash("/etc/hosts")},
		{filepath.FromSlash("/home/melissa/x"), filepath.FromSlash("/home/melissa/x")},
		// A Windows home this program was told about as a forward-slashed
		// path contracts too, whatever separator this build uses.
		{"C:/Users/me/.claude/settings.json", "C:/Users/me/.claude/settings.json"},
	} {
		if got := fileedit.Tilde(tc.path, home); got != tc.want {
			t.Errorf("Tilde(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
	if got := fileedit.Tilde("C:/Users/me/.claude/settings.json", "C:/Users/me"); got != "~/.claude/settings.json" {
		t.Errorf("forward-slashed home: %q", got)
	}
	if got := fileedit.Tilde("/etc/hosts", ""); got != "/etc/hosts" {
		t.Errorf("no home: %q", got)
	}
}

// Display is what a report prints, and a report is pinned by goldens that
// have to be byte-identical on all three of §12.1's runners. So the answer
// cannot depend on which one is asking.
func TestDisplayIsHostIndependent(t *testing.T) {
	for _, tc := range []struct{ name, path, home, want string }{
		{"a described mac", "/home/mac/.claude/settings.json", "/home/mac", "~/.claude/settings.json"},
		{"a described windows machine", `C:\Users\me\.claude\settings.json`, "C:/Users/me", "~/.claude/settings.json"},
		{"a windows machine, backslashed home", `C:\Users\me\.claude\settings.json`, `C:\Users\me`, "~/.claude/settings.json"},
		{"outside the home directory", `C:\Windows\Fonts\consola.ttf`, "C:/Users/me", "C:/Windows/Fonts/consola.ttf"},
		{"the home directory itself", `C:\Users\me`, "C:/Users/me", "~"},
		{"no home", `C:\Users\me\x`, "", "C:/Users/me/x"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := fileedit.Display(tc.path, tc.home); got != tc.want {
				t.Errorf("Display(%q, %q) = %q, want %q", tc.path, tc.home, got, tc.want)
			}
		})
	}
}

// Tilde, by contrast, hands back what it was given. §7.1's diagnosis is that
// the backslashes in a status line command are eaten by Git Bash, and a report
// that tidied them away would be describing a command that works.
func TestTildeLeavesACommandAlone(t *testing.T) {
	const command = `C:\Users\me\bin\claude-readout.exe render`
	if got := fileedit.Tilde(command, "C:/Users/me"); got != command {
		t.Errorf("Tilde rewrote a command: %q", got)
	}
}

// Every case here is one a real config file produces. It is the whole of the
// config edit `doctor --fix` and `init` make.
func TestInsertTOMLKey(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
	}{{
		name: "an empty file",
		src:  "",
		want: "[layout]\nwidth = 120\n",
	}, {
		name: "a file with no such table",
		src:  "[theme]\nappearance = \"dark\"\n",
		want: "[theme]\nappearance = \"dark\"\n\n[layout]\nwidth = 120\n",
	}, {
		name: "a table that exists",
		src:  "[layout]\nzone_divider = false\n",
		want: "[layout]\nwidth = 120\nzone_divider = false\n",
	}, {
		name: "a key that exists",
		src:  "[layout]\nwidth = 80\nzone_divider = false\n",
		want: "[layout]\nwidth = 120\nzone_divider = false\n",
	}, {
		name: "comments and a segment list are left alone",
		src:  "# mine\n[layout]\n# why\nzone_divider = false\n\n[[segment]]\nkind = \"model\"\n",
		want: "# mine\n[layout]\nwidth = 120\n# why\nzone_divider = false\n\n[[segment]]\nkind = \"model\"\n",
	}, {
		name: "a same-named key in another table is not the one",
		src:  "[meter]\nwidth = 8\n",
		want: "[meter]\nwidth = 8\n\n[layout]\nwidth = 120\n",
	}, {
		name: "an array-of-tables header does not count as the table",
		src:  "[[segment]]\nkind = \"model\"\nwidth = 9\n",
		want: "[[segment]]\nkind = \"model\"\nwidth = 9\n\n[layout]\nwidth = 120\n",
	}} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := fileedit.InsertTOMLKey(tc.src, "layout", "width", "120")
			if err != nil {
				t.Fatalf("InsertTOMLKey: %v", err)
			}
			if got != tc.want {
				t.Errorf("InsertTOMLKey =\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}
