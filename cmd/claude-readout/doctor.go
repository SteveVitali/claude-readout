package main

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/doctor"
)

// doctorOptions are the flags §10 names, plus the dry run that makes `--fix`
// something a cautious person will run.
type doctorOptions struct {
	asJSON  bool
	fix     bool
	dryRun  bool
	payload string
}

func newDoctorCmd(g *globals) *cobra.Command {
	var o doctorOptions
	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose the terminal, the font, the config and the install",
		Long: "doctor is the diagnosis: what this terminal can do, what Claude Code was\n" +
			"told to run, what the configuration resolves to, and what the line costs to\n" +
			"draw — each with the evidence that produced it.\n\n" +
			"It also does the two measurements `render` cannot: it asks the terminal for\n" +
			"its background colour with an OSC 11 query, and it reads the configured\n" +
			"font's character map. Both answers are cached, which is how a status line\n" +
			"spawned without a terminal gets to use them.\n\n" +
			"Exit status is non-zero when the report contains an error, so it can gate a\n" +
			"CI job. Use --json there.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runDoctor(cmd.OutOrStdout(), cmd.InOrStdin(), osDoctorDeps(g), o)
		},
	}
	cmd.Flags().BoolVar(&o.asJSON, "json", false, "emit the report as JSON, for CI")
	cmd.Flags().BoolVar(&o.fix, "fix", false, "apply the safe remediations")
	cmd.Flags().BoolVar(&o.dryRun, "dry-run", false,
		"with --fix, report what would change without writing anything")
	cmd.Flags().StringVar(&o.payload, "payload", "",
		"check a Claude Code payload against the schema this build reads (`-` for stdin)")
	return cmd
}

// osDoctorDeps binds the report to the real machine. Every one of these is a
// value rather than a direct call inside doctor, which is what lets a report
// about a Windows terminal with no font be produced on a Mac.
func osDoctorDeps(g *globals) doctor.Deps {
	home, _ := os.UserHomeDir()
	dir, _ := os.Getwd()
	return doctor.Deps{
		Env:  caps.OSEnv,
		Home: home,
		Dir:  dir,
		// The same store render reads: doctor's job is to fill it (§6.1 rung
		// 2, §6.3).
		Cache:      cache.New(caps.OSEnv, home),
		Probe:      caps.ProbeBackground,
		ConfigPath: g.configPath,
		NoColor:    g.noColor,
		Version:    version,
	}
}

func runDoctor(out io.Writer, stdin io.Reader, d doctor.Deps, o doctorOptions) error {
	if o.payload != "" {
		data, err := readPayload(stdin, o.payload)
		if err != nil {
			return err
		}
		d.Payload, d.PayloadSource = data, payloadSource(o.payload)
	}

	report := doctor.Diagnose(d)
	if o.fix {
		report.Apply(o.dryRun)
	}

	if o.asJSON {
		if err := doctor.WriteJSON(out, report, d.Version); err != nil {
			return err
		}
	} else {
		doctor.WriteText(out, report)
	}

	if report.Summary.Errors > 0 {
		// A silent zero exit on a report full of errors would make `--json`
		// useless in the CI job it exists for. The report has already said
		// what is wrong and how to fix it; this only sets the status.
		return fmt.Errorf("%d error(s) in the report above", report.Summary.Errors)
	}
	return nil
}

func readPayload(stdin io.Reader, path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(stdin)
	}
	return os.ReadFile(path)
}

func payloadSource(path string) string {
	if path == "-" {
		return "stdin"
	}
	return path
}
