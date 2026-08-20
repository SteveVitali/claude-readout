package doctor

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/fileedit"
)

// A Fix is §10's "`--fix` applies the safe remediations", and the word doing
// the work is *safe*.
//
// Two rules decide what qualifies, and both are narrower than "whatever we
// could change":
//
//  1. **This program writes only its own files.** A remediation may write
//     under the config directory and the cache directory and nowhere else.
//     `~/.claude/settings.json` is Claude Code's file and is left to `init`,
//     which is the command a user runs to ask for it to be changed; `doctor`
//     is a command a user runs to be *told* things. So a settings.json
//     problem is reported with the exact edit and is never applied here.
//  2. **A pin is only written from a measurement.** `--fix` writes the config
//     key that silences a warning — but only when this run measured a value
//     better than the one detection settled for. Pinning a guess would turn a
//     visible warning into an invisible wrong answer, which is worse than the
//     warning.
//
// What is left is exactly the useful case: `doctor` has a terminal and
// `render` does not (§6.1 rung 2, §6.4), so the two axes it can measure and
// render cannot are the two it can honestly pin.
type Fix struct {
	ID string `json:"id"`
	// Instruction is the exact fix, stated so that a user who never runs
	// `--fix` can carry it out by hand. §7.1 requires exactly this for a
	// backslash path.
	Instruction string `json:"instruction"`
	// Target is the file the fix concerns. An automatic fix always names the
	// file it writes; a manual one may name the file the user has to edit,
	// which for §7.1's backslash path is Claude Code's settings.json — a file
	// this program reads and will not write.
	Target string `json:"target,omitempty"`
	// Automatic reports whether `--fix` applies this one.
	Automatic bool `json:"automatic"`
	// Applied and Outcome are filled in by Apply.
	Applied bool   `json:"applied"`
	Outcome string `json:"outcome,omitempty"`

	// apply performs the remediation. nil is a fix only the user can apply.
	apply func(dryRun bool) (string, error)
}

// manualFix is a remediation this program will not perform: the instruction is
// the whole of it.
func manualFix(id, format string, args ...any) *Fix {
	return &Fix{ID: id, Instruction: fmt.Sprintf(format, args...)}
}

// Apply runs every automatic fix in the report, in report order, and records
// what happened on the fix itself.
//
// Applying is idempotent by construction rather than by care: a fix exists
// only because a finding was raised, and the finding is raised only while the
// thing it describes is still true. The second run of `doctor --fix` diagnoses
// a machine where the pin is in place, raises no warning for that axis, and
// therefore has nothing to apply.
func (r *Report) Apply(dryRun bool) {
	for i := range r.Sections {
		for j := range r.Sections[i].Findings {
			f := r.Sections[i].Findings[j].Fix
			if f == nil || f.apply == nil {
				continue
			}
			outcome, err := f.apply(dryRun)
			switch {
			case err != nil:
				f.Outcome = "not applied: " + err.Error()
			case dryRun:
				f.Outcome = "would " + outcome
			default:
				f.Applied, f.Outcome = true, outcome
			}
		}
	}
}

// pinFix writes `key = value` into the `[table]` of the user's config file.
//
// The file is edited textually rather than re-serialised from a parsed
// document. A user's config is a file they wrote, with their comments and
// their ordering in it, and a remediation that silently reformatted it would
// be a worse thing to do to them than the warning it silenced.
func (w writer) pinFix(id, table, key, value, why string) *Fix {
	target := w.path
	return &Fix{
		ID:        id,
		Target:    target,
		Automatic: true,
		Instruction: fmt.Sprintf("set %s.%s = %s in %s (%s)",
			table, key, value, pathIn(target, w.home), why),
		apply: func(dryRun bool) (string, error) {
			return w.pin(table, key, value, dryRun)
		},
	}
}

// writer is the config file a fix edits, and the clock that dates the header
// of one it has to create.
type writer struct {
	path string
	home string
	now  func() time.Time
}

func (w writer) pin(table, key, value string, dryRun bool) (string, error) {
	if w.path == "" {
		return "", errors.New("no config file path")
	}
	src, existed, err := fileedit.ReadIfExists(w.path)
	if err != nil {
		return "", err
	}
	updated, err := fileedit.InsertTOMLKey(src, table, key, value)
	if err != nil {
		return "", err
	}
	if !existed {
		updated = w.header() + updated
	}

	// The guard that makes this safe: the edited text is put back through the
	// real loader before it is written. A file this program cannot parse, or
	// one where the key did not take effect, is not written at all — the
	// warning stays, which is the honest outcome.
	if err := verifyPin(w.path, updated, table, key, value); err != nil {
		return "", err
	}
	if dryRun {
		return fmt.Sprintf("set %s.%s = %s in %s", table, key, value, pathIn(w.path, w.home)), nil
	}
	if existed {
		if err := fileedit.Backup(w.path, src); err != nil {
			return "", err
		}
	}
	if err := fileedit.Atomic(w.path, updated); err != nil {
		return "", err
	}
	return fmt.Sprintf("set %s.%s = %s in %s", table, key, value, pathIn(w.path, w.home)), nil
}

func (w writer) header() string {
	now := time.Now
	if w.now != nil {
		now = w.now
	}
	// The header names no subcommand: `doctor --fix` and `init` both create
	// this file, by the same rule and with the same kind of value in it.
	return fmt.Sprintf("# claude-readout configuration.\n"+
		"# Created by claude-readout on %s, from what it measured on this machine.\n"+
		"# Every key here is a pin: a value detection would otherwise have to guess.\n\n",
		now().Format("2006-01-02"))
}

// verifyPin parses the edited text with the real config loader and checks the
// key took the value intended. Anything else is a bug in the splice, and a bug
// in the splice must not reach the user's file.
func verifyPin(path, text, table, key, value string) error {
	resolved, problems := config.Parse(path, []byte(text))
	for _, p := range problems {
		if p.Severity == config.Error {
			return fmt.Errorf("the edited config would not load: %s", p.Message)
		}
	}
	got, ok := pinnedValue(resolved, table, key)
	if !ok {
		return fmt.Errorf("cannot verify %s.%s", table, key)
	}
	if want := strings.Trim(value, `"`); got != want {
		return fmt.Errorf("%s.%s came back as %q, not %q", table, key, got, want)
	}
	return nil
}

// pinnedValue reads back one of the keys a fix is allowed to write. It is a
// closed switch rather than reflection because the set is closed: a fix writes
// a capability pin, and there are two of those.
func pinnedValue(r config.Resolved, table, key string) (string, bool) {
	switch table + "." + key {
	case "theme.appearance":
		return r.Theme.Appearance, true
	case "layout.width":
		return r.Layout.Width.String(), true
	}
	return "", false
}

// pathIn is how this report prints a path: the home directory contracted and
// the separators written forward, so the same machine reads the same way
// whichever of §12.1's three runners is describing it.
func pathIn(path, home string) string { return fileedit.Display(path, home) }

// tildeIn is for the strings that are *not* paths — a status line command,
// above all. It contracts the home directory and changes nothing else,
// because §7.1's diagnosis is exactly that the backslashes in that command
// are load-bearing.
func tildeIn(command, home string) string { return fileedit.Tilde(command, home) }
