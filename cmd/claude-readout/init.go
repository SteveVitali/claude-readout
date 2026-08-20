package main

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/doctor"
	"github.com/SteveVitali/claude-readout/internal/setup"
)

// initOptions are `init`'s flags. Three of the four exist to answer §14's
// "will it break my setup?" before it is asked.
type initOptions struct {
	dryRun    bool
	force     bool
	uninstall bool
	asJSON    bool
}

func newInitCmd(g *globals) *cobra.Command {
	var o initOptions
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Measure this terminal, write the config, and install the status line",
		Long: "init is the one command that changes anything. It asks the terminal for its\n" +
			"background colour, reads the configured font's character map, caches both\n" +
			"where `render` will find them, makes sure you have a config file, and points\n" +
			"Claude Code's statusLine at this binary.\n\n" +
			"Claude Code's settings.json is backed up before it is touched, and only the\n" +
			"statusLine entry is changed — every other key in it, and every other key\n" +
			"inside statusLine, comes out exactly as it went in. Run it twice and the\n" +
			"second run writes nothing.\n\n" +
			"Use --dry-run first if you would rather look before you leap, and\n" +
			"--uninstall to take it out again.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runInit(cmd.OutOrStdout(), osSetupDeps(g), o)
		},
	}
	cmd.Flags().BoolVar(&o.dryRun, "dry-run", false,
		"report what would change without writing anything at all")
	cmd.Flags().BoolVar(&o.force, "force", false,
		"replace a status line that is not this program's")
	cmd.Flags().BoolVar(&o.uninstall, "uninstall", false,
		"remove this program's status line entry instead of adding one")
	cmd.Flags().BoolVar(&o.asJSON, "json", false, "emit the report as JSON")
	return cmd
}

// osSetupDeps binds `init` to the real machine. It is deliberately the same
// shape as doctor's: this command is a diagnosis that also writes, and the two
// must agree about what they are looking at.
func osSetupDeps(g *globals) setup.Deps {
	home, _ := os.UserHomeDir()
	dir, _ := os.Getwd()
	self, _ := os.Executable()
	return setup.Deps{
		Env:  caps.OSEnv,
		Home: home,
		Dir:  dir,
		// The store `render` reads its capability answers from. Filling it is
		// half of what this command is for: the status line is spawned
		// without a terminal and cannot ask (§6.1 rung 2, §6.3).
		Cache:      cache.New(caps.OSEnv, home),
		Probe:      caps.ProbeBackground,
		ConfigPath: g.configPath,
		NoColor:    g.noColor,
		Version:    version,
		Self:       self,
	}
}

func runInit(out io.Writer, d setup.Deps, o initOptions) error {
	report, err := setup.Run(d, setup.Options{
		DryRun:    o.dryRun,
		Force:     o.force,
		Uninstall: o.uninstall,
	})

	if o.asJSON {
		if err := doctor.WriteJSON(out, report, d.Version); err != nil {
			return err
		}
	} else {
		doctor.WriteText(out, report)
		if err == nil {
			writeTrailer(out, o)
		}
	}

	// The report is printed either way: an install that did not happen has
	// already said why, in the row it belongs to, with the exact fix. This
	// only sets the status.
	return err
}

// writeTrailer is what to do next, which is the part of an install command a
// user actually reads. It says it in the imperative and it names the two
// commands that make the next question answerable without another restart.
func writeTrailer(out io.Writer, o initOptions) {
	fmt.Fprintln(out)
	switch {
	case o.dryRun:
		fmt.Fprintln(out, "Nothing was written — not the settings, not the config, not the "+
			"capability\ncaches. Run `claude-readout init` to apply it.")
	case o.uninstall:
		fmt.Fprintln(out, "Claude Code will stop drawing this status line at its next UI event.\n"+
			"Your configuration and the backup beside settings.json were left in place.")
	default:
		fmt.Fprintln(out, "Claude Code picks this up at its next UI event; no restart needed.\n"+
			"Next: `claude-readout preview` to see it, `claude-readout config edit` to\n"+
			"change it, `claude-readout doctor` if it looks wrong.")
	}
}
