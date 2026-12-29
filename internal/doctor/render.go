package doctor

import (
	"fmt"
	"os"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/claudeconf"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/git"
	"github.com/SteveVitali/claude-readout/internal/layout"
	"github.com/SteveVitali/claude-readout/internal/render"
	"github.com/SteveVitali/claude-readout/internal/sample"
	"github.com/SteveVitali/claude-readout/internal/schema"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// safetyMargin is the columns the fitter holds back from the terminal width so
// that a line measuring exactly to the edge still cannot wrap (§6.4).
const safetyMargin = layout.SafetyMargin

// renderBudget is §5.1's hard budget: 10 ms p99, because this runs on every UI
// event. It is a benchmark gate in CI; here it is the line a measurement on a
// real machine is held against.
const renderBudget = 10 * time.Millisecond

// render is the last section: what the line costs and what it has to give up.
//
// Both halves are measurements of *this* machine, and neither is available
// from a test suite: how long a render takes here depends on how fast git is
// on this filesystem, and how much the fitter has to drop depends on how wide
// this window is.
func (d Deps) render(cfg config.Resolved, detected caps.Detection, payload schema.Payload, padding int) Section {
	cold, warm, ok := d.timeRenders(payload)
	findings := make([]Finding, 0, 3)
	if ok {
		findings = append(findings, coldTiming(cold), warmTiming(warm))
	}
	findings = append(findings, d.widest(cfg, detected, padding))
	return Section{Title: "Render", Findings: findings}
}

// coldTiming is the first render of a session: the git reader forks, the
// renewal date is re-read, and the capability ladders walk past an empty cache
// to the terminal's own configuration files.
//
// It is reported and never warned about, because it is paid once per cache
// window rather than per UI event — and because the honest remedy for a slow
// cold render is the cache, which is already there.
func coldTiming(took time.Duration) Finding {
	f := Finding{ID: "render.cold", Label: "cold", Status: OK}.withValue("%s", millis(took))
	if took > renderBudget {
		return f.note("Longer than the %s budget, but this is the first render of a "+
			"session: every external answer is being paid for and then cached. The row "+
			"below is what the rest of them cost.", millis(renderBudget))
	}
	return f
}

// warmTiming is what every render after the first one costs, and the number
// §5.1's budget is actually about.
func warmTiming(took time.Duration) Finding {
	f := Finding{ID: "render.warm", Label: "warm", Status: OK}.withValue("%s", millis(took))
	if took > renderBudget {
		return f.withEvidence("budget %s", millis(renderBudget)).
			fail(manualFix("render.warm.over-budget",
				"Every UI event costs this, with the cache warm. Something on the render "+
					"path is doing more than reading a cache entry: check the Config section "+
					"for a custom segment, and `config dump` for a very wide meter."))
	}
	return f
}

// millis prints a duration the way §10's report does: milliseconds, one
// decimal. Below a tenth of a millisecond the digit stops meaning anything, so
// it says so rather than printing 0.0.
func millis(d time.Duration) string {
	ms := float64(d) / float64(time.Millisecond)
	if ms < 0.05 {
		return "<0.1ms"
	}
	return fmt.Sprintf("%.1fms", ms)
}

// timeRenders runs the whole render path twice against a throwaway cache: the
// first call pays for everything, the second finds it all cached.
//
// The throwaway cache is the point. Timing the cold case means emptying a
// cache, and emptying the cache `render` depends on — to produce a report —
// would make this command slow down the next status line it was run to
// diagnose.
func (d Deps) timeRenders(payload schema.Payload) (cold, warm time.Duration, ok bool) {
	pipeline := d.Pipeline
	if pipeline == nil {
		dir, err := d.scratchCache()
		if err != nil {
			return 0, 0, false
		}
		defer os.RemoveAll(dir)
		pipeline = d.realPipeline(cache.NewDir(dir), payload)
	}
	return d.Time(pipeline), d.Time(pipeline), true
}

// scratchCache is a cache directory that exists for the length of one
// measurement.
//
// It is created *inside* this program's own cache directory rather than in the
// system temp directory, because everything this program writes stays inside
// the two directories it owns — and a diagnostic is not the place to make an
// exception to that. A machine with no cache directory at all falls back to
// the temp directory, which is the only remaining place a cold measurement can
// be taken from.
func (d Deps) scratchCache() (string, error) {
	root := d.Cache.Root()
	if root != "" {
		if err := os.MkdirAll(root, 0o700); err != nil {
			root = ""
		}
	}
	return os.MkdirTemp(root, "doctor-scratch-")
}

// realPipeline is `render` itself, minus reading stdin: the same config load,
// the same capability ladders, the same readers, the same composition. Timing
// anything less would be timing a subset of what Claude Code actually waits
// for.
//
// Custom segments are the one deliberate omission. Running the user's own
// commands to produce a report would be a diagnostic with side effects, and §8
// already records what each one cost in its own cache entry — which is where
// the Config section reads them from.
func (d Deps) realPipeline(store *cache.Store, payload schema.Payload) func() {
	now := d.Now()
	return func() {
		cfg, _ := config.Load(config.Options{
			Env: d.Env, Home: d.Home, Path: d.ConfigPath, ProjectDir: d.Dir, NoColor: d.NoColor,
		})
		detected := caps.Detect(caps.Options{
			Env: d.Env, Home: d.Home, Cache: store, ReadFile: d.ReadFile,
			ReadDir: d.ReadDir, GOOS: d.GOOS, Run: d.Run,
		}).Apply(cfg.Override())
		state := git.Reader{Cache: store}.Read(git.Request{
			Cwd: d.Dir, SessionID: payload.SessionID,
		})
		renewal := claudeconf.Reader{Cache: store}.Days(d.Home, now)
		render.Line(render.Input{
			Payload: payload, Git: state, Renewal: renewal,
			Now:  float64(now.UnixNano()) / 1e9,
			Home: d.Home, Caps: detected.Caps, Config: cfg,
		})
	}
}

// widest is what the line costs at its busiest, and what the fitter has to
// give up to make it fit (§13.1, §6.4).
//
// It is measured from the built-in sample rather than from the current
// session, because "does my line wrap when I am busy" is not a question a user
// can answer by looking at an idle one.
func (d Deps) widest(cfg config.Resolved, detected caps.Detection, padding int) Finding {
	opts := cfg.LayoutOptions(detected.Caps)
	segs := buildSample(cfg, detected)
	full := layout.WidthOf(segs, opts)
	budget := layout.Budget(detected.Width, padding, opts)
	kept := layout.Fit(segs, budget, opts)
	printed := layout.WidthOf(kept, opts)

	f := Finding{ID: "render.widest", Label: "widest output", Status: OK}.
		withValue("%d cols at width=%s  -> %s",
			full, widthSpelling(cfg, detected), givenUp(segs, kept))

	if printed > budget {
		return f.fail(manualFix("render.widest.overflow",
			"A %d-column line does not fit a %d-column budget and the fitter had nothing "+
				"left to drop. This is a bug in claude-readout, not in your configuration: "+
				"the line must never be allowed to wrap.", printed, budget))
	}
	if padding > 0 {
		return f.note("Fits in %d of %d columns (terminal width %d, less %d column(s) of "+
			"padding on each side and a %d-column safety margin).",
			printed, budget, detected.Width, padding, safetyMargin)
	}
	return f.note("Fits in %d of %d columns (terminal width %d, less a %d-column safety margin).",
		printed, budget, detected.Width, safetyMargin)
}

// givenUp says what fitting cost: how many pieces of the line are shorter than
// they would like to be, and how many are not there at all.
func givenUp(segs, kept []segment.Seg) string {
	// Two rows of one kind share a key, so a piece is at full length if any
	// segment with its key is that long.
	type piece struct {
		key  string
		cost int
	}
	natural := make(map[piece]bool, len(segs))
	for _, s := range segs {
		natural[piece{s.Key, s.Cost()}] = true
	}
	shortened := 0
	for _, s := range kept {
		if !natural[piece{s.Key, s.Cost()}] {
			shortened++
		}
	}
	dropped := fmt.Sprintf("%d dropped", len(segs)-len(kept))
	if shortened == 0 {
		return dropped
	}
	return fmt.Sprintf("%d shortened, %s", shortened, dropped)
}

// buildSample builds the sample session's segments with the real style and the
// real configuration, so the count reflects the segments this user has enabled.
//
// The session is the shared `pressure` fixture, which is also what `preview`
// draws: one built-in busy session, so the width this section reports is the
// width that command shows.
func buildSample(cfg config.Resolved, detected caps.Detection) []segment.Seg {
	return segment.Build(sample.Pressure().Sources(), cfg.Style(detected.Caps), cfg.Segments)
}

// widthSpelling is how §10 writes the width in use: the pinned number, or
// auto with what detection settled on.
func widthSpelling(cfg config.Resolved, detected caps.Detection) string {
	if cfg.Layout.Width.Auto() {
		return fmt.Sprintf("auto(%d)", detected.Width)
	}
	return itoa(detected.Width)
}
