// Package setup is `init` (§9): the one command that changes a user's machine
// on purpose.
//
// Everything else in this program reads. This writes three things and no
// others — the capability caches, the user's own config file, and the
// `statusLine` entry of Claude Code's settings.json — and it is built around
// the objection §14 puts first: *will it break my setup?*
//
// The answer is made of four properties, each of them tested rather than
// claimed:
//
//   - **It backs up settings.json before touching it**, and splices one key
//     rather than rewriting the file, so the hooks and permissions beside it
//     come out byte-for-byte as they went in.
//   - **It is idempotent.** A second run changes nothing, writes nothing, and
//     says so. That is what makes it safe to run after every upgrade.
//   - **`--dry-run` leaves nothing behind** — not the settings, not the config,
//     not a cache entry — and prints exactly what the real run would do. The
//     only filesystem activity is the throwaway directory `doctor` times a
//     cold render in, which is removed before the report is printed.
//   - **It will not replace somebody else's status line** without being told
//     twice, because the script it would be replacing is the one currently
//     working.
//
// The report it prints is `doctor`'s (D7): the same findings, the same
// evidence-and-consequence rule, with its own actions at the top. A command
// that changes your machine should describe the machine it left behind, and
// `doctor` is the thing that knows how to do that.
package setup

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/claudecode"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/doctor"
	"github.com/SteveVitali/claude-readout/internal/fileedit"
	"github.com/SteveVitali/claude-readout/internal/paint"
)

// Deps is everything outside the process this command reads or writes.
//
// It is the subset of `doctor.Deps` this command needs, forwarded to the
// diagnosis unchanged — because `init` is a diagnosis that also writes, and
// two different ideas of what machine is being looked at would produce a
// report about one machine and an edit to another.
//
// Everything is injected for the reason the rest of this program injects it: a
// command that writes Claude Code's settings has to be testable against a
// machine that is not the developer's own.
type Deps struct {
	Env  caps.Env
	Home string
	GOOS string
	// Dir is where the search for a project config starts.
	Dir string
	// ConfigPath is --config, NoColor is --no-color.
	ConfigPath string
	NoColor    bool
	// Cache is the store the probe and the font measurement are written to.
	Cache *cache.Store
	// Probe asks the terminal for its background colour (§6.1 rung 2). This
	// command has a terminal; the status line it is installing will not.
	Probe    func(time.Duration) (paint.RGB, error)
	TTYWidth func() (int, bool)
	// ReadFile, ReadDir and Run are the capability ladders' readers.
	ReadFile func(string) ([]byte, error)
	ReadDir  func(string) ([]caps.DirEntry, error)
	Exists   func(string) bool
	Run      func(time.Duration, string, ...string) (string, error)
	Now      func() time.Time
	// Self is this executable's path — the command Claude Code will be told
	// to run. Empty means ask the OS.
	Self string
	// Version is this binary's version string.
	Version string
}

// Options are `init`'s flags.
type Options struct {
	// DryRun performs every measurement and writes nothing.
	DryRun bool
	// Force replaces a status line that is not this program's.
	Force bool
	// Uninstall removes this program's status line entry instead of adding
	// one. §14's "clean uninstall": the same file, the same backup, and
	// nothing else in it disturbed.
	Uninstall bool
}

// Run performs the installation, and returns the report to print plus whether
// this command did what it was asked.
//
// The order is the whole design. The settings are patched *first*, and only
// then is the machine diagnosed — so the report describes the machine as this
// command has just left it, rather than the one it found. A report that still
// said "no status line configured" a line below having configured one would be
// worse than no report.
//
// The error is about the *actions*, not about the diagnosis attached to them.
// `doctor`'s exit status answers "is anything wrong with this machine"; this
// one answers "did the install happen", and they are different questions: a
// dry run on a machine with no status line yet is a correct dry run, and an
// uninstall that leaves no status line configured is a successful uninstall.
func Run(d Deps, o Options) (doctor.Report, error) {
	d = d.withDefaults()

	statusLine := d.statusLine(o)

	// Whether the config file was there before this run, read now because the
	// pin below may create it and "already there" would then be a lie.
	configPath := config.UserPath(d.Env, d.Home, d.ConfigPath)
	_, configExisted, _ := fileedit.ReadIfExists(configPath)

	// The diagnosis runs second, and it is what performs the two measurements
	// `render` cannot make for itself: the OSC 11 probe and the font's
	// character map, both written to the cache the status line reads (§6.1
	// rung 2, §6.3). Applying its fixes is the "write config" half of §9 —
	// and it writes a pin only for an axis this run actually measured, never
	// for one it defaulted.
	report := doctor.Diagnose(d.doctorDeps(o))
	report.Apply(o.DryRun)

	// Last, because a pin may have created the file this checks for.
	cfg := d.ensureConfig(o, configPath, configExisted)

	install := doctor.Section{Title: "Install", Findings: []doctor.Finding{statusLine, cfg}}
	report.Sections = append([]doctor.Section{install}, report.Sections...)
	report.Summarise()

	for _, f := range install.Findings {
		if f.Status == doctor.Error {
			return report, fmt.Errorf("%s: %s", f.Label, instructionOf(f))
		}
	}
	return report, nil
}

// instructionOf is the fix attached to a failed action, for the one-line error
// a caller turns into an exit status. The report above it has already said the
// whole of it; this is the sentence a script gets.
func instructionOf(f doctor.Finding) string {
	if f.Fix != nil {
		return f.Fix.Instruction
	}
	return "failed"
}

func (d Deps) withDefaults() Deps {
	if d.Env == nil {
		d.Env = caps.OSEnv
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	return d
}

// doctorDeps is the diagnosis this command prints. A dry run withholds the
// cache — the probe and the font measurement still happen, because the report
// has to be true, but their answers are not written down, and the report says
// so where it would otherwise say "cached".
func (d Deps) doctorDeps(o Options) doctor.Deps {
	store := d.Cache
	if o.DryRun {
		store = nil
	}
	return doctor.Deps{
		Env:        d.Env,
		Home:       d.Home,
		GOOS:       d.GOOS,
		ReadFile:   d.ReadFile,
		ReadDir:    d.ReadDir,
		Exists:     d.Exists,
		Run:        d.Run,
		Cache:      store,
		Probe:      d.Probe,
		TTYWidth:   d.TTYWidth,
		Now:        d.Now,
		Dir:        d.Dir,
		ConfigPath: d.ConfigPath,
		NoColor:    d.NoColor,
		Version:    d.Version,
		Self:       d.Self,
	}
}

// ensureConfig is the "write config" half of §9's sentence, run after the
// pins.
//
// A capability pin creates the file on its own when it has something measured
// to write. When it does not — a machine where every ladder answered without
// help — there is still supposed to be a config file afterwards, because "run
// init, then edit your config" is the flow, and a file that is not there is
// one nobody edits. So what gets written is the commented starter: every line
// a default, nothing in effect, which makes uncommenting one a deliberate act.
func (d Deps) ensureConfig(o Options, path string, existedBefore bool) doctor.Finding {
	f := doctor.Finding{ID: "init.config", Label: "config", Status: doctor.OK,
		Value: fileedit.Display(path, d.Home)}
	if path == "" {
		f.Value = "(none)"
		return cannot(f, path, "No config directory could be located, so nothing was written. "+
			"Set XDG_CONFIG_HOME, or pass --config.")
	}
	if existedBefore {
		return withVia(f, "already there; left alone apart from any pin above")
	}
	if o.DryRun {
		// Deliberately vague about the contents: on a real run a pin may
		// create this file instead, and which of the two it would be depends
		// on a measurement that has not been written down yet.
		return withVia(f, "would be created")
	}
	if _, existsNow, err := fileedit.ReadIfExists(path); err == nil && existsNow {
		// A pin above created it, which is a better file than the starter:
		// it holds a measurement rather than a list of defaults.
		return withVia(f, "created by the pin above")
	}
	if err := fileedit.Atomic(path, config.Starter); err != nil {
		return cannot(f, path, "%s could not be written: %v", fileedit.Display(path, d.Home), err)
	}
	return withVia(f, "created, with every key commented out")
}

func withNote(f doctor.Finding, format string, args ...any) doctor.Finding {
	f.Details = append(f.Details, doctor.Detail{Kind: doctor.Note, Text: fmt.Sprintf(format, args...)})
	return f
}

func withVia(f doctor.Finding, format string, args ...any) doctor.Finding {
	f.Details = append(f.Details, doctor.Detail{Kind: doctor.Via, Text: fmt.Sprintf(format, args...)})
	return f
}

// StatusLineCommand is what Claude Code will be told to run: this executable,
// with `render`.
//
// §7.1's trap is closed here rather than reported here. Claude Code routes the
// status line command through Git Bash when it is installed, Git Bash consumes
// unquoted backslashes as escapes, and a Windows path written the Windows way
// arrives with its separators eaten and fails silently. So the path this
// command writes always uses forward slashes — on every platform, because
// forward slashes are correct on all of them and a rule with an exception is a
// rule someone will get wrong.
func StatusLineCommand(self string) string {
	path := claudecode.ForwardSlashes(self)
	if needsQuoting(path) {
		// Claude Code hands the whole string to a shell, which would split a
		// path with a space in it into a command and an argument.
		return `"` + path + `" render`
	}
	return path + " render"
}

// needsQuoting reports a path the shell would split. A quoted command is the
// exception rather than the rule because the quotes end up inside a JSON
// string, where they are one more thing to escape and one more thing to get
// wrong.
func needsQuoting(path string) bool {
	return strings.ContainsAny(path, " \t")
}

// self is this executable, as the status line command will name it.
//
// Symlinks are deliberately not resolved. A Homebrew install is a symlink from
// /opt/homebrew/bin into a versioned Cellar directory, and writing the
// resolved path into settings.json would pin Claude Code to a version that the
// next `brew upgrade` deletes.
func (d Deps) self() string {
	if d.Self != "" {
		return d.Self
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		return "claude-readout"
	}
	return exe
}

// settingsPath is the one file under ~/.claude this program writes.
func (d Deps) settingsPath() string {
	return claudecode.SettingsPath(d.Env, d.Home)
}
