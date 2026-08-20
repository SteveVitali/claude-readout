package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/claudeconf"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/schema"
)

// deps are the parts of the outside world render touches. They are values so
// that the command can be driven end to end in a test without a clock, a
// repository or a home directory.
type deps struct {
	env     caps.Env
	home    string
	now     time.Time
	getwd   func() (string, error)
	readGit func(cwd, repoHint string) git.State
	renewal func(home string, now time.Time) *int
	noColor bool
}

func osDeps(noColor bool) deps {
	home, _ := os.UserHomeDir()
	return deps{
		env:     caps.OSEnv,
		home:    home,
		now:     time.Now(),
		getwd:   os.Getwd,
		readGit: git.Read,
		renewal: claudeconf.RenewalDays,
		noColor: noColor,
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
			if line := renderLine(cmd.InOrStdin(), osDeps(g.noColor)); line != "" {
				fmt.Fprintln(cmd.OutOrStdout(), line)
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

	detected := caps.Detect(d.env)
	if d.noColor {
		detected.Depth = caps.NoColor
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

	// The readers are guarded rather than assumed: a missing one costs a
	// segment, where a nil call would cost the whole line.

	var state git.State
	if d.readGit != nil {
		state = d.readGit(cwd, payload.Workspace.Repo.Name)
	}
	var renewal *int
	if d.renewal != nil {
		renewal = d.renewal(d.home, d.now)
	}

	return render.Line(render.Input{
		Payload: payload,
		Git:     state,
		Renewal: renewal,
		Now:     float64(d.now.UnixNano()) / 1e9,
		Home:    d.home,
		Caps:    detected.Caps,
	})
}
