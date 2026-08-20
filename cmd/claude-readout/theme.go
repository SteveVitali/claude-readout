package main

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/theme"
)

// themeDeps are the parts of the outside world the theme commands touch: the
// environment, the cache the probe writes to, and the probe itself. All three
// are values so that `theme probe` can be driven end to end in a test with a
// terminal that answers, a terminal that does not, and no terminal at all.
type themeDeps struct {
	env   caps.Env
	home  string
	cache caps.Store
	// probe asks the terminal for its background colour (§6.1 rung 2). It is
	// the whole reason these commands exist: `render` has no tty, so this is
	// where the best signal enters the program.
	probe   func(timeout time.Duration) (paint.RGB, error)
	getwd   func() (string, error)
	globals *globals
}

func osThemeDeps(g *globals) themeDeps {
	home, _ := os.UserHomeDir()
	return themeDeps{
		env:     caps.OSEnv,
		home:    home,
		cache:   cache.New(caps.OSEnv, home),
		probe:   caps.ProbeBackground,
		getwd:   os.Getwd,
		globals: g,
	}
}

// resolve answers the question every one of these commands starts from: what
// would `render` do here? Same config chain, same capability ladders — with
// the probe left out, because listing palettes should not seize the terminal.
func (d themeDeps) resolve() (config.Resolved, caps.Detection) {
	dir, _ := d.getwd()
	cfg, _ := config.Load(config.Options{
		Env:        d.env,
		Home:       d.home,
		Path:       d.globals.configPath,
		ProjectDir: dir,
		NoColor:    d.globals.noColor,
	})
	detected := caps.Detect(caps.Options{
		Env:   d.env,
		Home:  d.home,
		Cache: d.cache,
	}).Apply(cfg.Override())
	return cfg, detected
}

func newThemeCmd(g *globals) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "theme",
		Short: "Inspect palettes and probe the terminal's background",
		Long: "theme shows what this terminal is being rendered as and why.\n\n" +
			"`probe` is the one that does work: it asks the terminal for its background\n" +
			"colour with an OSC 11 query and caches the answer, because `render` has no\n" +
			"terminal to ask and reads that cache instead.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(newThemeListCmd(g), newThemeShowCmd(g), newThemeProbeCmd(g))
	return cmd
}

func newThemeListCmd(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List the available palettes",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d := osThemeDeps(g)
			cfg, detected := d.resolve()
			out := cmd.OutOrStdout()
			for _, name := range theme.Palettes() {
				marker := " "
				if name == cfg.Theme.Palette {
					marker = "*"
				}
				fmt.Fprintf(out, "%s %s\n", marker, name)
			}
			fmt.Fprintf(out, "\nactive: %s %s (appearance from %s)\n",
				cfg.Theme.Palette, detected.Appearance, detected.AppearanceSource)
			return nil
		},
	}
}

func newThemeShowCmd(g *globals) *cobra.Command {
	var appearance string
	cmd := &cobra.Command{
		Use:   "show [palette]",
		Short: "Show a palette's colours as this terminal will render them",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			d := osThemeDeps(g)
			cfg, detected := d.resolve()
			name := cfg.Theme.Palette
			if len(args) == 1 {
				name = args[0]
			}
			if !theme.Known(name) {
				return fmt.Errorf("unknown palette %q; this build has %s",
					name, strings.Join(theme.Palettes(), ", "))
			}
			c := detected.Caps
			if appearance != "" {
				a, ok := caps.ParseAppearance(appearance)
				if !ok {
					return fmt.Errorf("unknown appearance %q; want light or dark", appearance)
				}
				c.Appearance = a
			}
			writeSwatches(cmd.OutOrStdout(), name, c)
			return nil
		},
	}
	cmd.Flags().StringVar(&appearance, "appearance", "",
		"show the light or dark palette instead of the detected one")
	return cmd
}

// writeSwatches prints one line per colour: the role, a painted sample, the
// authored 24-bit value, and — when the terminal cannot render that — what it
// was quantised to. The last column is the point of the command: it is how a
// user sees that their 256-colour terminal is being sent index 209 rather than
// the orange the palette was authored in (§6.2).
func writeSwatches(out io.Writer, name string, c caps.Caps) {
	p := theme.For(c.Appearance)
	painter := paint.Painter{Mode: c.Depth.PaintMode()}

	fmt.Fprintf(out, "%s / %s / %s\n\n", name, c.Appearance, c.Depth)
	for _, role := range []struct {
		name  string
		color paint.RGB
	}{
		{"accent", p.Accent},
		{"location", p.Location},
		{"primary", p.Primary},
		{"secondary", p.Secondary},
		{"muted", p.Muted},
		{"track", p.Track},
		{"good fill", p.Good.Fill},
		{"good text", p.Good.Text},
		{"warn fill", p.Warn.Fill},
		{"warn text", p.Warn.Text},
		{"danger fill", p.Danger.Fill},
		{"danger text", p.Danger.Text},
	} {
		hex := fmt.Sprintf("#%02x%02x%02x", role.color.R, role.color.G, role.color.B)
		fmt.Fprintf(out, "  %-12s %s %s%s\n",
			role.name, painter.Paint("████", role.color), hex, quantisedAs(role.color, c.Depth))
	}
}

func quantisedAs(c paint.RGB, d caps.Depth) string {
	switch d {
	case caps.Depth256:
		return fmt.Sprintf("  -> xterm %d", paint.Quantise(c, paint.Indexed256))
	case caps.Depth16:
		return fmt.Sprintf("  -> ansi %d", paint.Quantise(c, paint.Indexed16))
	}
	return ""
}

func newThemeProbeCmd(g *globals) *cobra.Command {
	var noCache bool
	cmd := &cobra.Command{
		Use:   "probe",
		Short: "Ask the terminal for its background colour and cache the answer",
		Long: "probe writes an OSC 11 query to the terminal and reads the reply, which is\n" +
			"the only signal that reports the colour actually on the screen rather than\n" +
			"what a configuration file said at some point.\n\n" +
			"The answer is cached, because the status line itself is spawned without a\n" +
			"terminal and cannot ask. Run this once per terminal — `doctor` and `init`\n" +
			"do it for you.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			d := osThemeDeps(g)
			return runThemeProbe(cmd.OutOrStdout(), d, noCache)
		},
	}
	cmd.Flags().BoolVar(&noCache, "no-cache", false,
		"report the answer without writing it to the cache")
	return cmd
}

func runThemeProbe(out io.Writer, d themeDeps, noCache bool) error {
	if name, ok := caps.Multiplexer(d.env); ok {
		// §7.2's known-hard case, said out loud before the wait rather than
		// after it: inside a multiplexer the query may be swallowed, or
		// answered by the multiplexer instead of by the terminal.
		fmt.Fprintf(out, "note: this session is inside %s, where OSC 11 may be swallowed or\n"+
			"      answered by %s rather than by the terminal. If the answer below looks\n"+
			"      wrong, pin it: [theme] appearance = \"dark\" (or \"light\") in your config.\n\n",
			name, name)
	}

	bg, err := d.probe(caps.ProbeTimeout)
	if err != nil {
		fmt.Fprintf(out, "no answer: %v\n", err)
		// The ladder is not over just because its top rung is: say what the
		// rest of it produces, so the user learns what they will actually get.
		_, detected := d.resolve()
		fmt.Fprintf(out, "falling back to %s, from %s\n", detected.Appearance, detected.AppearanceSource)
		return nil
	}

	appearance := caps.AppearanceFor(bg)
	fmt.Fprintf(out, "background: #%02x%02x%02x (luminance %.2f)\nappearance: %s\n",
		bg.R, bg.G, bg.B, caps.Luma(bg), appearance)

	if noCache {
		return nil
	}
	if err := caps.CacheBackground(d.cache, d.env, bg); err != nil {
		fmt.Fprintf(out, "not cached: %v\n", err)
		return nil
	}
	fmt.Fprintf(out, "cached as %q for %s; every render in this terminal now uses it\n",
		caps.BackgroundKey(d.env), caps.BackgroundTTL)
	return nil
}
