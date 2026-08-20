package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/claudecode"
	"github.com/SteveVitali/claude-readout/internal/claudeconf"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/schema"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// deps are the parts of the outside world render touches. They are values so
// that the command can be driven end to end in a test without a clock, a
// repository or a home directory.
type deps struct {
	env      caps.Env
	home     string
	now      time.Time
	getwd    func() (string, error)
	readGit  func(git.Request) git.State
	renewal  func(home string, now time.Time) *int
	commands segment.Commands
	// capsCache is the store the background probe's answer was written to
	// (§6.1 rung 2). render can only read it: it has no tty to probe with.
	capsCache caps.Store
	// padding is the host's statusLine.padding: columns Claude Code keeps for
	// itself around the line, which come out of the budget before the fitter
	// sees it (§6.4 rung 5). nil means nobody is padding anything.
	padding func() int
	// sweep tidies the cache. It runs after the line has been written, never
	// before: housekeeping is not worth a frame of latency.
	sweep      func()
	noColor    bool
	configPath string
}

func osDeps(g *globals) deps {
	home, _ := os.UserHomeDir()
	// One store, shared by every reader that costs more than a render can
	// afford (§5.1). Each reader names its own TTL, because how long an answer
	// stays true is a property of the question, not of the cache.
	store := cache.New(caps.OSEnv, home)
	return deps{
		env:        caps.OSEnv,
		home:       home,
		now:        time.Now(),
		getwd:      os.Getwd,
		readGit:    git.Reader{Cache: store}.Read,
		renewal:    claudeconf.Reader{Cache: store}.Days,
		commands:   segment.Runner{Cache: store},
		capsCache:  store,
		padding:    func() int { return hostPadding(caps.OSEnv, home) },
		sweep:      func() { store.SweepDaily(cache.DefaultMaxAge) },
		noColor:    g.noColor,
		configPath: g.configPath,
	}
}

func newRenderCmd(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:   "render",
		Short: "Render the status line from the Claude Code payload on stdin",
		Long: "render reads Claude Code's JSON payload on stdin and writes one line of ANSI\n" +
			"to stdout. It is invoked on every UI event, so it never blocks, never wraps,\n" +
			"and never fails loudly: a malformed payload produces a degraded line or no\n" +
			"line at all, and the exit status is always zero.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d := osDeps(g)
			if line := renderLine(cmd.InOrStdin(), d); line != "" {
				fmt.Fprintln(cmd.OutOrStdout(), line)
			}
			// The keys are open-ended — one per session per directory — so
			// something has to bound the directory. It is done here, with the
			// line already on the screen.
			if d.sweep != nil {
				d.sweep()
			}
			return nil
		},
	}
}

// renderLine is the whole hot path, and the one place a panic is caught.
// Anything that goes wrong past this point costs the user their status line
// for one frame; nothing costs them a stack trace in the footer (§5.1).
func renderLine(stdin io.Reader, d deps) (line string) {
	defer func() {
		if recover() != nil {
			line = ""
		}
	}()

	data, err := io.ReadAll(stdin)
	if err != nil {
		return ""
	}
	payload, ok := schema.Decode(data)
	if !ok {
		// Not JSON at all. Print nothing rather than guess.
		return ""
	}

	// The git reader falls back to the process's own directory when the
	// payload names none; the path segment deliberately does not. A directory
	// we were not told about is worth asking git about, but it is not worth
	// showing as "where you are" — the reference draws the same distinction.
	cwd := payload.Workspace.CurrentDir
	if cwd == "" {
		cwd = payload.Cwd
	}
	if cwd == "" && d.getwd != nil {
		cwd, _ = d.getwd()
	}

	// The project config is looked for from the directory being rendered, so a
	// repository can carry its own status line. Problems are deliberately
	// discarded here: render has nowhere to show them and a config it cannot
	// honour degrades to the defaults for those keys. `config validate` is
	// where they are meant to be read.
	cfg, _ := config.Load(config.Options{
		Env:        d.env,
		Home:       d.home,
		Path:       d.configPath,
		ProjectDir: cwd,
		NoColor:    d.noColor,
	})
	// render has no tty, so Probe stays nil: §6.1's best rung is reached here
	// only through the cache that `doctor`, `init` and `theme probe` fill.
	detected := caps.Detect(caps.Options{
		Env:   d.env,
		Home:  d.home,
		Cache: d.capsCache,
	}).Apply(cfg.Override())

	// The readers are guarded rather than assumed: a missing one costs a
	// segment, where a nil call would cost the whole line.

	var state git.State
	if d.readGit != nil {
		state = d.readGit(git.Request{
			Cwd:       cwd,
			RepoHint:  payload.Workspace.Repo.Name,
			SessionID: payload.SessionID,
		})
	}
	var renewal *int
	if d.renewal != nil {
		renewal = d.renewal(d.home, d.now)
	}

	// What the host keeps for itself is not ours to fill. Read late and
	// cheaply — one small JSON file — because a wrong answer here is a wrapped
	// line, which is the one failure the fitter exists to prevent.
	padding := 0
	if d.padding != nil {
		padding = d.padding()
	}

	return render.Line(render.Input{
		Payload:  payload,
		Git:      state,
		Renewal:  renewal,
		Now:      float64(d.now.UnixNano()) / 1e9,
		Home:     d.home,
		Caps:     detected.Caps,
		Padding:  padding,
		Config:   cfg,
		Commands: d.commands,
	})
}

// hostPadding is `statusLine.padding` from Claude Code's settings, which §6.4
// subtracts from the width before the safety margin. Absent means zero: the
// host reserves nothing unless it was asked to.
//
// Anything that goes wrong reading it — no file, no permission, JSON that is
// not what it was — is zero as well. Padding is the host's claim on the line;
// failing to read the claim is not a reason to render nothing.
func hostPadding(env caps.Env, home string) int {
	set := claudecode.ReadSettings(claudecode.SettingsPath(env, home), os.ReadFile)
	if set.StatusLine.Padding == nil || *set.StatusLine.Padding < 0 {
		return 0
	}
	return *set.StatusLine.Padding
}
