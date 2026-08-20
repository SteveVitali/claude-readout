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
// The contents are passed in rather than re-read, because the caller has
// already read them and a file that changed in between is a file whose backup
// would not match what the edit was computed from.
func Backup(path, contents string) error {
	return Atomic(path+BackupSuffix, contents)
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
// user would write it.
func Tilde(path, home string) string {
	if home == "" || path == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	// Claude Code's settings live under a home directory this program may
	// have been told about as a forward-slashed Windows path (C:/Users/me)
	// while filepath.Separator here is "\". Contracting is cosmetic, so it is
	// attempted both ways rather than made to depend on the build's OS.
	if rest, ok := strings.CutPrefix(path, home+"/"); ok {
		return "~/" + rest
	}
	return path
}
