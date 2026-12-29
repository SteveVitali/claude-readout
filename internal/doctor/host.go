package doctor

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/SteveVitali/claude-readout/internal/claudecode"
	"github.com/SteveVitali/claude-readout/internal/schema"
)

// claudeVersionTimeout bounds the one thing this section shells out for.
const claudeVersionTimeout = 2 * time.Second

// claudeCode is the first section: what the host is, and what it was told to
// run. Everything below it describes a terminal; this describes the program
// that will actually invoke us, which is the part a broken install fails at.
func (d Deps) claudeCode(set claudecode.Settings, fields *schema.FieldReport) Section {
	return Section{Title: "Claude Code", Findings: []Finding{
		d.claudeVersion(),
		d.settingsFile(set),
		d.statusLineCommand(set),
		d.paddingAndRefresh(set),
		d.payloadSchema(fields),
	}}
}

func (d Deps) claudeVersion() Finding {
	f := Finding{ID: "claude-code.version", Label: "version", Status: OK}
	out, err := d.Run(claudeVersionTimeout, "claude", "--version")
	version := strings.TrimSpace(out)
	if err != nil || version == "" {
		// Not a fault. The status line is a program Claude Code executes; it
		// does not need Claude Code on its own PATH to work, and a version it
		// could not read is a fact about this shell, not about the install.
		return f.withValue("unknown").
			note("`claude` is not on this PATH, so its version could not be read. " +
				"Nothing in the status line depends on it.")
	}
	// "2.1.228 (Claude Code)" — the number is the part that means anything.
	return f.withValue(strings.Fields(version)[0])
}

func (d Deps) settingsFile(set claudecode.Settings) Finding {
	f := Finding{ID: "claude-code.settings", Label: "settings.json",
		Value: pathIn(set.Path, d.Home), Status: OK}
	switch {
	case set.Path == "":
		return f.withValue("unknown").
			note("No home directory, so Claude Code's settings could not be located.")
	case !set.Exists:
		return f.note("Not present. Claude Code writes it when you configure a status line.")
	case set.Malformed:
		return f.fail(manualFix("claude-code.settings.malformed",
			"%s is not valid JSON. Claude Code cannot read it either, so nothing it "+
				"configures is in effect; fix the JSON and this line goes green.",
			pathIn(set.Path, d.Home)))
	}
	return f
}

// statusLineCommand is the finding that says whether this program is the
// status line at all — and the one place §7.1's Git Bash trap is caught.
func (d Deps) statusLineCommand(set claudecode.Settings) Finding {
	f := Finding{ID: "claude-code.status-line", Label: "statusLine.command", Status: OK}
	command := set.StatusLine.Command
	self := d.selfPath()

	if set.Malformed {
		// The row above already carries the error, and the fix for it is the
		// same one. Reporting it twice would make one broken file look like
		// two broken things.
		return f.withValue("unknown").
			note("settings.json could not be read; see the row above.")
	}
	if !set.StatusLine.Present || command == "" {
		return f.withValue("(not configured)").fail(manualFix("claude-code.status-line.absent",
			"Claude Code is not running any status line. Add this to %s: "+
				`"statusLine": {"type": "command", "command": %q}`,
			pathIn(set.Path, d.Home), self+" render"))
	}

	f = f.withValue(tildeIn(command, d.Home))

	// §7.1's trap, and the reason it is an error rather than a warning: Claude
	// Code routes the command through Git Bash when it is installed, Git Bash
	// eats the unquoted backslashes, and the status line then fails with no
	// message anywhere. Nothing else in this report describes a failure that
	// is completely silent.
	if claudecode.BackslashPath(command) {
		fixed := claudecode.ForwardSlashes(command)
		return f.fail(&Fix{
			ID:     "claude-code.status-line.backslashes",
			Target: set.Path,
			Instruction: fmt.Sprintf(
				"Claude Code runs this through Git Bash when it is installed, and Git Bash "+
					"consumes the backslashes — the command arrives with its separators eaten "+
					"and fails silently. Write it with forward slashes: %q. "+
					"(This program does not edit Claude Code's settings; make the change yourself.)",
				fixed),
		})
	}

	if !claudecode.NamesThisProgram(command) {
		// Somebody else's status line, working or not. Saying so is the whole
		// diagnosis; replacing it is emphatically not this command's business.
		return f.fail(manualFix("claude-code.status-line.other",
			"Claude Code is running this, not claude-readout. To switch, set "+
				`statusLine.command in %s to %q — the file it replaces is left alone.`,
			pathIn(set.Path, d.Home), self+" render"))
	}
	if !strings.Contains(command, "render") {
		return f.fail(manualFix("claude-code.status-line.no-subcommand",
			"The command names claude-readout but not its `render` subcommand, so Claude "+
				"Code will get the help text instead of a status line. Append ` render`."))
	}
	if t := set.StatusLine.Type; t != "" && t != "command" {
		// Claude Code runs a status line by executing a command; a statusLine
		// of any other type never invokes this program at all.
		return f.fail(manualFix("claude-code.status-line.type",
			`statusLine.type is %q, so Claude Code will not execute this command. `+
				`Set "type": "command" in %s.`, t, pathIn(set.Path, d.Home)))
	}
	if path := claudecode.CommandPath(command); path != "" && !d.exists(path) {
		return f.fail(manualFix("claude-code.status-line.missing-binary",
			"%s does not exist, so Claude Code has nothing to run. Point statusLine.command "+
				"at %q.", pathIn(path, d.Home), self+" render"))
	}
	return f
}

// paddingOf is the host's claim on the line, as render reads it: absent, or
// negative, is none (§6.4 rung 5). The Render section subtracts it from the
// same width render does, so the budget this report prints is the budget the
// status line is actually fitted to.
func paddingOf(set claudecode.Settings) int {
	if set.StatusLine.Padding == nil || *set.StatusLine.Padding < 0 {
		return 0
	}
	return *set.StatusLine.Padding
}

// paddingAndRefresh reports the two numbers Claude Code applies around the
// line, because both change what "fits" means.
func (d Deps) paddingAndRefresh(set claudecode.Settings) Finding {
	f := Finding{ID: "claude-code.padding", Label: "padding / refresh", Status: OK}
	if !set.StatusLine.Present {
		return f.withValue("(not configured)")
	}
	padding, refresh := paddingOf(set), "default"
	if set.StatusLine.RefreshInterval != nil {
		refresh = fmt.Sprintf("%ds", *set.StatusLine.RefreshInterval)
	}
	f = f.withValue("%d / %s", padding, refresh)

	// render subtracts this from the width before the fitter's own safety
	// margin (§6.4 rung 5), so the columns are accounted for. Saying so is
	// worth one note: the arithmetic is otherwise invisible, and someone who
	// sets padding to 6 and sees a shorter line deserves to know why.
	if padding > 0 {
		return f.note("Claude Code adds %d column(s) of padding on each side of the line; "+
			"render subtracts both, and the fitter's %d-column safety margin, from the width.",
			padding, safetyMargin)
	}
	return f
}

// payloadSchema is §16's "schema version logged by doctor".
//
// Tolerant decoding is what stops a schema change breaking the line; it is
// also what stops anyone noticing one. So when a real payload is available,
// this row says which fields were read and which were not recognised — a
// renamed field appears as an unknown key here long before anyone works out
// why a meter went empty.
func (d Deps) payloadSchema(fields *schema.FieldReport) Finding {
	f := Finding{ID: "claude-code.payload-schema", Label: "payload schema", Status: OK}
	if fields == nil {
		return f.withValue(fmt.Sprintf("%d fields known", schema.KnownFieldCount())).
			note("No payload to check against. Pipe one in with `--payload FILE` (or `-`) " +
				"to see which fields this build recognises in what Claude Code actually sends.")
	}
	value := fmt.Sprintf("%d of %d fields read", fields.Read, schema.KnownFieldCount())
	if fields.Version != "" {
		f = f.withEvidence("Claude Code " + fields.Version)
	}
	f = f.withValue(value).via("%s", d.PayloadSource)
	if len(fields.Unknown) > 0 {
		f = f.note("Not recognised by this build: %s. Every field is optional, so nothing "+
			"failed — but a field Claude Code renamed would appear here.",
			strings.Join(fields.Unknown, ", "))
	}
	return f
}

// selfPath is this executable, as a status line command would name it. It is
// what every "point Claude Code at this instead" instruction quotes, so it has
// to be the binary the user just ran rather than a name they may not have on
// their PATH.
func (d Deps) selfPath() string {
	exe := d.Self
	if exe == "" {
		exe, _ = os.Executable()
	}
	if exe == "" {
		return "claude-readout"
	}
	return pathIn(exe, d.Home)
}

func (d Deps) exists(path string) bool {
	if strings.HasPrefix(path, "~") && d.Home != "" {
		path = d.Home + path[1:]
	}
	return d.Exists(path)
}
