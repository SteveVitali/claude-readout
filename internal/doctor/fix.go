package doctor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SteveVitali/claude-readout/internal/config"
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
			table, key, value, tildeIn(target, w.home), why),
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
	src, existed, err := readIfExists(w.path)
	if err != nil {
		return "", err
	}
	updated, err := insertKey(src, table, key, value)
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
		return fmt.Sprintf("set %s.%s = %s in %s", table, key, value, tildeIn(w.path, w.home)), nil
	}
	if existed {
		if err := backup(w.path, src); err != nil {
			return "", err
		}
	}
	if err := writeFile(w.path, updated); err != nil {
		return "", err
	}
	return fmt.Sprintf("set %s.%s = %s in %s", table, key, value, tildeIn(w.path, w.home)), nil
}

func (w writer) header() string {
	now := time.Now
	if w.now != nil {
		now = w.now
	}
	return fmt.Sprintf("# claude-readout configuration.\n"+
		"# Created by `claude-readout doctor --fix` on %s.\n"+
		"# Every key here is a pin: a value detection would otherwise have to guess.\n\n",
		now().Format("2006-01-02"))
}

func readIfExists(path string) (string, bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}
		return "", false, err
	}
	return string(b), true, nil
}

// insertKey puts `key = value` into `[table]`, preserving every other byte.
//
// Three cases, in the order they are checked: the key is already in the table
// and its value is replaced; the table exists and the key is inserted directly
// under its header; neither exists and both are appended.
func insertKey(src, table, key, value string) (string, error) {
	header := "[" + table + "]"
	lines := strings.Split(src, "\n")

	inTable := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			// A new table header ends the previous table. Anything starting
			// with "[" that is not our header is one, including "[[segment]]".
			inTable = trimmed == header
			continue
		}
		if !inTable {
			continue
		}
		if name, _, ok := strings.Cut(trimmed, "="); ok && strings.TrimSpace(name) == key {
			lines[i] = fmt.Sprintf("%s = %s", key, value)
			return strings.Join(lines, "\n"), nil
		}
	}

	for i, line := range lines {
		if strings.TrimSpace(line) == header {
			rest := append([]string{fmt.Sprintf("%s = %s", key, value)}, lines[i+1:]...)
			return strings.Join(append(lines[:i+1:i+1], rest...), "\n"), nil
		}
	}

	out := strings.TrimRight(src, "\n")
	if out != "" {
		out += "\n\n"
	}
	return out + fmt.Sprintf("%s\n%s = %s\n", header, key, value), nil
}

// verifyPin parses the edited text with the real config loader and checks the
// key took the value intended. Anything else is a bug in insertKey, and a bug
// in insertKey must not reach the user's file.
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

// backup keeps the file the user had. It is written before the new one and
// under a name that says what it is, because a remediation that loses a
// hand-written config is not a remediation.
func backup(path, contents string) error {
	return writeFile(path+".bak", contents)
}

// writeFile writes atomically: a temporary file beside the target, then a
// rename. A config half-written by an interrupted fix would be a file that
// does not parse, which is precisely the state this command exists to prevent.
func writeFile(path, contents string) error {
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

// tildeIn contracts the home directory, so a path in a report reads the way a
// user would write it.
func tildeIn(path, home string) string {
	if home == "" || path == "" {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~" + string(filepath.Separator) + rest
	}
	return path
}
