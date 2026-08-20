package main

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

// globals are the flags every command shares (§9).
type globals struct {
	noColor    bool
	configPath string
}

func newRootCmd(g *globals) *cobra.Command {
	root := &cobra.Command{
		Use:   "claude-readout",
		Short: "A terminal-aware status line for Claude Code",
		Long: "claude-readout renders a Claude Code status line that fits the terminal it is\n" +
			"actually running in: the right palette for the background, the right glyphs for\n" +
			"the font, and never a wrapped line.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().BoolVar(&g.noColor, "no-color", false,
		"render without colour (NO_COLOR in the environment does the same)")
	root.PersistentFlags().StringVar(&g.configPath, "config", "",
		"read this config file instead of the one in the config directory")
	root.AddCommand(newRenderCmd(g), newInitCmd(g), newConfigCmd(g), newThemeCmd(g),
		newDoctorCmd(g), newPreviewCmd(g), newVersionCmd())
	return root
}

// run wires the command tree to a set of streams and returns the exit code.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	var g globals
	root := newRootCmd(&g)
	root.SetArgs(args)
	root.SetIn(stdin)
	root.SetOut(stdout)
	root.SetErr(stderr)
	if err := root.Execute(); err != nil {
		// Reported here rather than through cobra.CheckErr, which writes to
		// the process's real stderr and exits directly — that would bypass
		// the streams the caller passed in and make the exit code untestable.
		// render never reaches this path: it is the hot path and it never
		// fails loudly.
		fmt.Fprintln(stderr, "Error:", err)
		return 1
	}
	return 0
}
