package setup

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/SteveVitali/claude-readout/internal/claudecode"
	"github.com/SteveVitali/claude-readout/internal/doctor"
	"github.com/SteveVitali/claude-readout/internal/fileedit"
)

// statusLine patches — or unpatches — the one key in Claude Code's
// settings.json that this program is allowed to write.
//
// The file is read from disk here rather than through Deps.ReadFile, unlike
// everywhere else in this program. That seam exists so a *report* about a
// machine can be produced from a description of one; this is not a report, it
// is a write, and a writer that reads the file through a fake and then writes
// the real one would be a writer that clobbers what it never looked at.
func (d Deps) statusLine(o Options) doctor.Finding {
	f := doctor.Finding{ID: "init.status-line", Label: "statusLine.command", Status: doctor.OK}
	path := d.settingsPath()
	if path == "" {
		return cannot(f, path, "No home directory, so Claude Code's settings could not be located. "+
			"Set HOME, or CLAUDE_CONFIG_DIR.")
	}

	src, existed, err := fileedit.ReadIfExists(path)
	if err != nil {
		return cannot(f, path, "%s could not be read: %v", fileedit.Display(path, d.Home), err)
	}
	if !existed || strings.TrimSpace(src) == "" {
		// An empty file is what a program that created settings.json and
		// never wrote to it leaves behind. It is not valid JSON, but it is
		// also not somebody's edit, so it is treated as the empty object it
		// was meant to be rather than reported as damage.
		src = "{}\n"
	} else if !json.Valid([]byte(src)) {
		return cannot(f, path, "%s is not valid JSON. Claude Code cannot read it either, so "+
			"nothing it configures is in effect. Fix the JSON and run `init` again — this "+
			"command will not rewrite a file it cannot parse.", fileedit.Display(path, d.Home))
	}

	current := claudecode.ReadSettings(path, func(string) ([]byte, error) {
		if !existed {
			return nil, errors.New("no settings file")
		}
		return []byte(src), nil
	})

	if o.Uninstall {
		return d.uninstall(f, o, path, src, current)
	}
	return d.configure(f, o, path, src, current)
}

// configure writes the status line entry.
func (d Deps) configure(f doctor.Finding, o Options, path, src string, current claudecode.Settings) doctor.Finding {
	command := StatusLineCommand(d.self())
	f.Value = fileedit.Tilde(command, d.Home)

	switch {
	case !current.StatusLine.Present:
		// Nothing configured. The ordinary first install.
	case current.StatusLine.Command == command && current.StatusLine.Type == typeCommand:
		// The second run of `init`, and the whole of what idempotence means
		// here: the file already says what this command would write, so this
		// command writes nothing at all — no edit, and no backup either.
		return withVia(f, "already configured; nothing written")
	case !claudecode.NamesThisProgram(current.StatusLine.Command) && !o.Force:
		// Somebody else's status line, working or not. Replacing it silently
		// is the one thing a command like this must never do: the script it
		// would be replacing is the one currently drawing their status line.
		return cannot(f, path, "Claude Code is already running %q. That is not this program, "+
			"so it has been left alone. Run `init --force` to replace it — the current "+
			"value will be kept in %s.",
			current.StatusLine.Command, fileedit.Display(path+fileedit.BackupSuffix, d.Home))
	}

	updated, err := setStatusLine(src, current, command)
	if err != nil {
		return cannot(f, path, "%s could not be updated: %v", fileedit.Display(path, d.Home), err)
	}
	if err := verify(src, updated, command); err != nil {
		// The same guard the config pin uses: the spliced text is decoded
		// again and checked against what it was supposed to say. A file this
		// program cannot read back is not a file it writes.
		return cannot(f, path, "the edit did not come back as expected (%v), so nothing was written", err)
	}

	what := "added to"
	if current.StatusLine.Present {
		what = "updated in"
	}
	return d.write(f, o, path, src, updated, current.Exists, what)
}

// uninstall removes the entry, and only if it is this program's (§14: a clean
// uninstall).
func (d Deps) uninstall(f doctor.Finding, o Options, path, src string, current claudecode.Settings) doctor.Finding {
	f.Value = "(removed)"
	switch {
	case !current.Exists || !current.StatusLine.Present:
		return withVia(f, "nothing to remove; Claude Code is running no status line")
	case !claudecode.NamesThisProgram(current.StatusLine.Command) && !o.Force:
		f.Value = fileedit.Tilde(current.StatusLine.Command, d.Home)
		return cannot(f, path, "Claude Code is running %q, which is not this program, so it has "+
			"been left alone. Run `init --uninstall --force` to remove it anyway.",
			current.StatusLine.Command)
	}

	updated, removed, err := fileedit.DeleteJSONKey(src, "statusLine")
	if err != nil {
		return cannot(f, path, "%s could not be updated: %v", fileedit.Display(path, d.Home), err)
	}
	if !removed {
		return withVia(f, "nothing to remove; Claude Code is running no status line")
	}
	if err := verify(src, updated, ""); err != nil {
		return cannot(f, path, "the edit did not come back as expected (%v), so nothing was written", err)
	}
	return d.write(f, o, path, src, updated, current.Exists, "removed from")
}

// write is the only place in this program that writes Claude Code's file.
//
// Three things happen in one order and it is not negotiable: the old contents
// are copied to the backup, the new contents are written atomically, and the
// finding says where the backup went. §14's promise — "init backs up
// settings.json" — is this function.
func (d Deps) write(f doctor.Finding, o Options, path, src, updated string, existed bool, what string) doctor.Finding {
	target := fileedit.Display(path, d.Home)
	if o.DryRun {
		return withVia(f, "would be %s %s", what, target)
	}
	if existed {
		if err := fileedit.Backup(path, src); err != nil {
			return cannot(f, path, "%s could not be backed up (%v), so it was not changed",
				target, err)
		}
	}
	if err := fileedit.Atomic(path, updated); err != nil {
		return cannot(f, path, "%s could not be written: %v", target, err)
	}
	f = withVia(f, "%s %s", what, target)
	if existed {
		return withVia(f, "backup in %s", fileedit.Display(path+fileedit.BackupSuffix, d.Home))
	}
	return withVia(f, "created; there was no settings file before this")
}

// cannot marks an action that did not happen, with the exact thing a user has
// to do instead.
//
// It is an error rather than a warning on purpose. §10's rule is that every
// warning names the config key that silences it, and none of these has one:
// they are not detection defaults, they are things this command was asked to
// do and did not do. An action either happened or it is an error with an
// instruction attached, which keeps that rule true across the whole report.
func cannot(f doctor.Finding, target, format string, args ...any) doctor.Finding {
	f.Status = doctor.Error
	instruction := fmt.Sprintf(format, args...)
	f.Fix = &doctor.Fix{ID: f.ID + ".manual", Instruction: instruction, Target: target}
	return withNote(f, "%s", instruction)
}

const typeCommand = "command"

// setStatusLine splices the entry, preserving everything around it *and*
// everything inside it.
//
// The inner splice is the part worth pointing at: `padding` and
// `refreshInterval` are the user's, set by them for their terminal, and an
// upgrade that quietly reset them would be an upgrade that broke their layout.
// So the existing object is edited key by key rather than replaced, and the
// only two keys this program has an opinion about are the two it writes.
func setStatusLine(src string, current claudecode.Settings, command string) (string, error) {
	inner := `{}`
	if current.StatusLine.Present {
		raw, ok, err := fileedit.JSONKey(src, "statusLine")
		if err != nil {
			return "", err
		}
		if ok {
			inner = raw
		}
	}
	quoted, err := json.Marshal(command)
	if err != nil {
		return "", err
	}
	if inner == `{}` {
		// A fresh entry is written on one line: there is no existing layout
		// to preserve, and two keys read better than five lines.
		inner = fmt.Sprintf(`{"type": %q, "command": %s}`, typeCommand, quoted)
	} else {
		if inner, err = fileedit.SetJSONKey(inner, "type", fmt.Sprintf("%q", typeCommand)); err != nil {
			return "", err
		}
		if inner, err = fileedit.SetJSONKey(inner, "command", string(quoted)); err != nil {
			return "", err
		}
	}
	return fileedit.SetJSONKey(src, "statusLine", inner)
}

// verify reads the edited text back the way Claude Code and `doctor` will, and
// checks two things: that the status line says what it was meant to say, and
// that every other top-level key came through untouched.
func verify(before, after, command string) error {
	read := func(text string) (claudecode.Settings, error) {
		if !json.Valid([]byte(text)) {
			return claudecode.Settings{}, errors.New("the result is not valid JSON")
		}
		return claudecode.ReadSettings("settings.json", func(string) ([]byte, error) {
			return []byte(text), nil
		}), nil
	}
	got, err := read(after)
	if err != nil {
		return err
	}
	switch {
	case command == "" && got.StatusLine.Present:
		return errors.New("the status line entry is still there")
	case command != "" && got.StatusLine.Command != command:
		return fmt.Errorf("the command came back as %q", got.StatusLine.Command)
	case command != "" && got.StatusLine.Type != typeCommand:
		return fmt.Errorf("the type came back as %q", got.StatusLine.Type)
	}

	var was, now map[string]json.RawMessage
	if err := json.Unmarshal([]byte(before), &was); err != nil {
		// A file that was not an object to begin with was not spliced.
		return err
	}
	if err := json.Unmarshal([]byte(after), &now); err != nil {
		return err
	}
	for key, value := range was {
		if key == "statusLine" {
			continue
		}
		if string(now[key]) != string(value) {
			return fmt.Errorf("%q changed", key)
		}
	}
	if len(now) > len(was)+1 {
		return errors.New("keys appeared that were not there before")
	}
	return nil
}
