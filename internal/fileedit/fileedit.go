// Package fileedit writes files that belong to somebody else.
//
// Three files in this program are edited rather than generated: the user's
// config.toml, which they wrote and commented; Claude Code's settings.json,
// which is another program's file and the one keeping their status line alive;
// and the backups of both. None of them may be reformatted, reordered or lost
// because this program had an opinion about one key in them.
//
// So every edit here is a *splice*: the surrounding bytes come out exactly as
// they went in, and the file is replaced atomically or not at all. The
// alternative — parse, re-serialise, write — is shorter to write and silently
// destroys comments, key order and whatever the parser did not model.
package fileedit

import (
	"os"
	"path/filepath"
	"strings"
)

// ReadIfExists reads a file, reporting a missing one as absent rather than as
// an error: creating the file is a normal outcome for every caller here.
func ReadIfExists(path string) (contents string, existed bool, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	return string(b), true, nil
}

// BackupSuffix is what a kept copy is named. It is a suffix rather than a
// timestamped name so that a second edit overwrites the first backup instead
// of littering the directory — the copy worth keeping is the one from before
// this program started touching the file.
const BackupSuffix = ".bak"

// Backup keeps the file the user had, under a name that says what it is.
//
// It writes at most once. A second call leaves the existing copy alone, which
// is the whole point: install and uninstall share one write path, so an
// unconditional copy meant uninstall overwrote the pre-install backup with the
// installed state and the file the user actually had became unrecoverable.
// The copy worth keeping is the one from before this program touched anything.
//
// The contents are passed in rather than re-read, because the caller has
// already read them and a file that changed in between is a file whose backup
// would not match what the edit was computed from.
func Backup(path, contents string) error {
	bak := path + BackupSuffix
	switch _, err := os.Stat(bak); {
	case err == nil:
		return nil // already holds the pre-install copy
	case !os.IsNotExist(err):
		return err
	}
	return Atomic(bak, contents)
}

// BackupExists reports whether a kept copy is already on disk, so a caller can
// say "kept" rather than "written" without racing the write itself.
func BackupExists(path string) bool {
	_, err := os.Stat(path + BackupSuffix)
	return err == nil
}

// Atomic writes via a temporary file beside the target and a rename, so an
// interrupted write leaves the old file rather than half of a new one. For
// settings.json that matters more than usual: a truncated file is one Claude
// Code cannot parse, and the status line this program exists to draw is the
// first thing that would stop working.
func Atomic(path, contents string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".claude-readout-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)

	if _, err := f.WriteString(contents); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(0o644); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Tilde contracts the home directory, so a path in a report reads the way a
// user would write it. What it is given is otherwise returned verbatim: it may
// be a status line *command* rather than a path, and §7.1's whole diagnosis is
// that a command with backslashes in it has to be shown exactly as Claude Code
// will hand it to Git Bash.
//
// Both separators are tried, on every host. Claude Code's settings live under
// a home directory this program may have been told about as a forward-slashed
// Windows path (C:/Users/me), and a report that describes one machine while
// running on another — which is how §7.1's three platforms get tested at all —
// has no business contracting differently depending on who ran it.
func Tilde(path, home string) string {
	if home == "" || path == "" {
		return path
	}
	if path == home {
		return "~"
	}
	for _, sep := range []string{"/", `\`} {
		if rest, ok := strings.CutPrefix(path, home+sep); ok {
			return "~" + sep + rest
		}
	}
	return path
}

// Display is Tilde for a string that is definitely a path: the home directory
// contracted, and the separators written forward.
//
// §7.1 settled the question for the command `init` writes — "forward slashes
// are correct on all of them, and a rule with an exception is a rule someone
// will get wrong" — and a report that tells a Windows user to edit
// "C:/Users/me/.claude/settings.json" while printing that same path back to
// them with backslashes is the exception. It also makes a report a description
// of the machine it describes rather than of the machine that rendered it,
// which is what lets §12.1's three runners share one golden.
func Display(path, home string) string {
	return Tilde(forwardSlashes(path), forwardSlashes(home))
}

// forwardSlashes is filepath.ToSlash without the compile-time separator:
// ToSlash does nothing at all on a Unix host, which is precisely the case
// where a described Windows path is the one that needs converting. It is
// deliberately not claudecode.ForwardSlashes — that one rewrites a *command*
// for the user to paste, and this package has no business knowing about
// Claude Code.
func forwardSlashes(path string) string { return strings.ReplaceAll(path, `\`, "/") }
