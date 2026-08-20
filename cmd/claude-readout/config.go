package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
)

// configDeps are the parts of the outside world the config commands touch.
// They are values so the commands can be driven end to end against a temporary
// HOME and a fake editor — never the developer's real config.
type configDeps struct {
	env     caps.Env
	home    string
	getwd   func() (string, error)
	edit    func(editor, path string) error
	lookup  func(file string) (string, error)
	globals *globals
}

func osConfigDeps(g *globals) configDeps {
	home, _ := os.UserHomeDir()
	return configDeps{
		env:   caps.OSEnv,
		home:  home,
		getwd: os.Getwd,
		edit: func(editor, path string) error {
			cmd := exec.Command(editor, path)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			return cmd.Run()
		},
		lookup:  exec.LookPath,
		globals: g,
	}
}

// load resolves the config the way the running command would see it: the same
// chain `render` walks, starting the project search at the process's own
// directory rather than a payload's.
func (d configDeps) load() (config.Resolved, config.Report) {
	dir, _ := d.getwd()
	return config.Load(config.Options{
		Env:        d.env,
		Home:       d.home,
		Path:       d.globals.configPath,
		ProjectDir: dir,
		NoColor:    d.globals.noColor,
	})
}

func newConfigCmd(g *globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Inspect and edit the configuration",
		Long: "config manages the TOML configuration described in the README.\n\n" +
			"Precedence, lowest to highest: built-in defaults, the preset they name,\n" +
			"your config file, the project's .claude-readout.toml, the environment,\n" +
			"and flags. The four capability axes — appearance, colour depth, glyph\n" +
			"tier and width — are the exception: a value pinned in config outranks\n" +
			"the environment, because detection is a default, never a cage.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(
		newConfigPathCmd(g),
		newConfigEditCmd(g),
		newConfigValidateCmd(g),
		newConfigDumpCmd(g),
	)
	return cmd
}

func newConfigPathCmd(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:   "path",
		Short: "Print where the configuration is read from",
		Long: "path prints the file each layer is read from, and whether it exists.\n" +
			"A file that does not exist is not an error: every key has a default.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d := osConfigDeps(g)
			_, rep := d.load()
			out := cmd.OutOrStdout()

			fmt.Fprintf(out, "%s\t%s\n", rep.UserPath, existence(rep.UserExists))
			if rep.ProjectPath != "" {
				fmt.Fprintf(out, "%s\t%s\n", rep.ProjectPath, existence(true))
			}
			return nil
		},
	}
}

func existence(ok bool) string {
	if ok {
		return "(exists)"
	}
	return "(not present — using defaults)"
}

func newConfigEditCmd(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:   "edit",
		Short: "Open the configuration in $VISUAL or $EDITOR",
		Long: "edit opens your config file in $VISUAL, or $EDITOR, or the first of\n" +
			"a few common editors that is actually installed. If there is no config\n" +
			"file yet it writes a commented one first, in which every line is the\n" +
			"default — so uncommenting one is a deliberate change.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runConfigEdit(osConfigDeps(g), cmd.ErrOrStderr())
		},
	}
}

func runConfigEdit(d configDeps, stderr io.Writer) error {
	path := config.UserPath(d.env, d.home, d.globals.configPath)

	if _, err := os.Stat(path); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("create config directory: %w", err)
		}
		// O_EXCL, not a plain create: if something else won the race between
		// the Stat and here, that file is the user's and must not be clobbered.
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_, werr := io.WriteString(f, config.Starter)
			cerr := f.Close()
			if werr != nil {
				return fmt.Errorf("write starter config: %w", werr)
			}
			if cerr != nil {
				return fmt.Errorf("write starter config: %w", cerr)
			}
			fmt.Fprintf(stderr, "created %s\n", path)
		} else if !os.IsExist(err) {
			return fmt.Errorf("create config: %w", err)
		}
	}

	editor, err := d.editorFor()
	if err != nil {
		return err
	}
	return d.edit(editor, path)
}

// editorFor honours $VISUAL then $EDITOR, and otherwise looks for an editor
// that is actually installed rather than assuming vi.
func (d configDeps) editorFor() (string, error) {
	for _, key := range []string{"VISUAL", "EDITOR"} {
		if v, ok := d.env(key); ok && v != "" {
			return v, nil
		}
	}
	for _, candidate := range []string{"nano", "vim", "vi", "notepad"} {
		if _, err := d.lookup(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("no editor found: set $VISUAL or $EDITOR")
}

func newConfigValidateCmd(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "Check the configuration and report anything wrong with it",
		Long: "validate walks the same precedence chain render walks and reports\n" +
			"every problem it finds, located by file and key.\n\n" +
			"Errors are values this build cannot honour; the default is used\n" +
			"instead. Warnings are keys it does not recognise, which a newer\n" +
			"version may — an unknown key never stops the status line rendering.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d := osConfigDeps(g)
			_, rep := d.load()
			out, errOut := cmd.OutOrStdout(), cmd.ErrOrStderr()

			for _, p := range rep.Problems {
				fmt.Fprintln(errOut, p)
			}
			if rep.Problems.HasErrors() {
				// A silent non-zero exit is a worse diagnostic than a loud one.
				return fmt.Errorf("configuration has %d problem(s)", len(rep.Problems))
			}
			if len(rep.Problems) > 0 {
				fmt.Fprintf(out, "ok, with %d warning(s)\n", len(rep.Problems))
				return nil
			}
			fmt.Fprintln(out, "ok")
			return nil
		},
	}
}

func newConfigDumpCmd(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:   "dump",
		Short: "Print the fully-resolved configuration as TOML",
		Long: "dump prints every key at its effective value, after the whole\n" +
			"precedence chain has been applied. What it writes parses back to the\n" +
			"same configuration, so it doubles as a starting point for a hand-edited\n" +
			"file.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d := osConfigDeps(g)
			r, _ := d.load()
			b, err := config.Dump(r)
			if err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(b)
			return err
		},
	}
}
