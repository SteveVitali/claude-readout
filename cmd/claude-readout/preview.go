package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/preview"
	"github.com/SteveVitali/claude-readout/internal/sample"
)

// previewOptions are §9's four flags.
type previewOptions struct {
	allThemes bool
	widths    []int
	glyphs    string
	state     string
}

func newPreviewCmd(g *globals) *cobra.Command {
	var o previewOptions
	cmd := &cobra.Command{
		Use:   "preview",
		Short: "Draw the status line from built-in sessions, without Claude Code",
		Long: "preview renders the status line here, in this terminal, from sessions built\n" +
			"into the binary — so a configuration change can be looked at immediately\n" +
			"instead of after restarting Claude Code and waiting for a UI event.\n\n" +
			"It reads your configuration and your detected capabilities, and the flags\n" +
			"vary one axis each: --all-themes for the light and dark palettes,\n" +
			"--width for a terminal you are not currently sitting in, and --glyphs for a\n" +
			"font you have not installed. Nothing is written, and custom segments are\n" +
			"not run.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runPreview(cmd.OutOrStdout(), osThemeDeps(g), o)
		},
	}
	cmd.Flags().BoolVar(&o.allThemes, "all-themes", false,
		"draw every palette in both light and dark")
	cmd.Flags().IntSliceVar(&o.widths, "width", nil,
		"draw at this terminal width instead of the detected one (repeatable)")
	cmd.Flags().StringVar(&o.glyphs, "glyphs", "",
		"draw with this glyph tier: ascii, unicode, extended or nerdfont")
	cmd.Flags().StringVar(&o.state, "state", "",
		"draw only this session: "+strings.Join(sample.Names(), ", "))
	return cmd
}

// runPreview turns the flags into the variant list and draws it.
//
// The baseline is whatever `render` would do here — the same config chain and
// the same capability ladders, read through the same deps the theme commands
// use — and each flag replaces one axis of it. That is what makes a preview
// evidence rather than an illustration: with no flags at all, the line printed
// is the line Claude Code will print.
func runPreview(out io.Writer, d themeDeps, o previewOptions) error {
	cfg, detected := d.resolve()

	sessions := sample.Sessions()
	if o.state != "" {
		s, err := preview.ParseState(o.state)
		if err != nil {
			return err
		}
		sessions = []sample.Session{s}
	}

	tier := detected.Tier
	if o.glyphs != "" {
		t, err := preview.ParseTier(o.glyphs)
		if err != nil {
			return err
		}
		tier = t
	}

	widths := []int{detected.Width}
	if len(o.widths) > 0 {
		for _, w := range o.widths {
			if w < config.MinWidth || w > config.MaxWidth {
				return fmt.Errorf("width %d is outside %d..%d", w, config.MinWidth, config.MaxWidth)
			}
		}
		widths = o.widths
	}

	palettes, appearances := []string{cfg.Theme.Palette}, []caps.Appearance{detected.Appearance}
	if o.allThemes {
		palettes, appearances = preview.AllThemes()
	}

	preview.Write(out, preview.Options{
		Config:   cfg,
		Caps:     detected.Caps,
		Sessions: sessions,
		Variants: preview.Variants(palettes, appearances, widths, tier),
	})
	return nil
}
