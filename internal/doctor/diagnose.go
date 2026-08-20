package doctor

import (
	"os"
	"time"

	"github.com/SteveVitali/claude-readout/internal/cache"
	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/claudecode"
	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/paint"
	"github.com/SteveVitali/claude-readout/internal/schema"
)

// Deps is everything outside the process this diagnosis reads.
//
// All of it is injected, for the reason §6.1 rung 4 and §6.3 already inject
// their readers: a report about a machine has to be reproducible from a
// description of a machine, or the goldens would only ever assert that this
// laptop is still this laptop. Every field has a real-world default.
type Deps struct {
	Env  caps.Env
	Home string
	GOOS string
	// ReadFile reads settings.json, the terminal's configuration and the font.
	ReadFile func(string) ([]byte, error)
	ReadDir  func(string) ([]caps.DirEntry, error)
	// Exists reports whether a path is there. It is separate from ReadFile
	// because the thing most worth checking is a binary, and reading a binary
	// to find out that it exists is thirty megabytes of pointless.
	Exists func(string) bool
	// Run executes a helper: `claude --version`, and fontconfig underneath
	// caps. Both are bounded; neither is on any hot path.
	Run func(time.Duration, string, ...string) (string, error)
	// Cache is the store render reads its capability answers from. doctor is
	// one of the two commands that has a terminal and can fill it (§6.1 rung
	// 2, §6.3).
	Cache *cache.Store
	// Probe asks the terminal for its background colour. nil means no probe
	// is attempted, which is what a test wants and what a pipe gets.
	Probe func(time.Duration) (paint.RGB, error)
	// TTYWidth measures the terminal this command is attached to. It is the
	// one measurement doctor can make that `render` cannot, which is what
	// makes pinning `layout.width` a fix rather than a guess (§6.4).
	TTYWidth func() (int, bool)
	Now      func() time.Time
	// Time measures one operation, for the Render section. Injected so a
	// golden report is not a benchmark of the machine it was generated on.
	Time func(func()) time.Duration
	// Dir is where the search for a project config starts.
	Dir string
	// ConfigPath is --config, NoColor is --no-color.
	ConfigPath string
	NoColor    bool
	// Payload is a real Claude Code payload to diagnose against (§16), and
	// PayloadSource is where it came from, for the report.
	Payload       []byte
	PayloadSource string
	// Version is this binary's version string.
	Version string
	// Self is this executable's path, as a status line command would name it.
	// Empty means ask the OS.
	Self string
	// Pipeline is the operation the Render section times, run twice: the
	// first call is the cold case, the second is the warm one. nil means the
	// real render path, built on a throwaway cache so that measuring the cold
	// case never disturbs the warm one a user's status line depends on.
	Pipeline func()
}

func (d Deps) withDefaults() Deps {
	if d.Env == nil {
		d.Env = caps.OSEnv
	}
	if d.GOOS == "" {
		d.GOOS = runtimeGOOS()
	}
	if d.ReadFile == nil {
		d.ReadFile = os.ReadFile
	}
	if d.ReadDir == nil {
		d.ReadDir = caps.OSReadDir
	}
	if d.Exists == nil {
		d.Exists = func(path string) bool { _, err := os.Stat(path); return err == nil }
	}
	if d.Run == nil {
		d.Run = caps.OSRun
	}
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Time == nil {
		d.Time = stopwatch
	}
	if d.TTYWidth == nil {
		d.TTYWidth = func() (int, bool) { return caps.TTYWidthOf(os.Stdout) }
	}
	return d
}

// stopwatch is the real measurement: one run, wall clock. The Render section
// reports what one invocation cost, not a distribution — a status line is
// spawned once per event, and the number a user needs is what the next one
// will take.
func stopwatch(op func()) time.Duration {
	start := time.Now()
	op()
	return time.Since(start)
}

func (d Deps) capsOptions() caps.Options {
	return caps.Options{
		Env:      d.Env,
		Home:     d.Home,
		Cache:    d.Cache,
		ReadFile: d.ReadFile,
		ReadDir:  d.ReadDir,
		GOOS:     d.GOOS,
		Run:      d.Run,
		// doctor is typed into a window, so it can answer §6.4 rung 4 where
		// `render` — spawned without a terminal — usually cannot. The width
		// finding says which of the two answered, because that difference is
		// the whole reason the axis is worth reporting.
		TTYWidth: d.TTYWidth,
	}
}

// Diagnose produces the whole report.
//
// The order is not cosmetic. The probe and the font measurement run *first*
// and write their answers to the cache, and only then does detection walk its
// ladders — so the report describes the machine as it will be once doctor has
// run, which is the machine `render` will meet. Anything else would print a
// diagnosis that its own execution had already invalidated.
func Diagnose(d Deps) Report {
	d = d.withDefaults()

	cfg, cfgReport := config.Load(config.Options{
		Env:        d.Env,
		Home:       d.Home,
		Path:       d.ConfigPath,
		ProjectDir: d.Dir,
		NoColor:    d.NoColor,
	})

	probe := d.probeBackground()
	font := d.measureTier()
	detected := caps.Detect(d.capsOptions()).Apply(cfg.Override())

	set := claudecode.ReadSettings(claudecode.SettingsPath(d.Env, d.Home), d.ReadFile)
	payload, fields := d.decodePayload()

	w := writer{path: cfgReport.UserPath, home: d.Home, now: d.Now}

	r := Report{Sections: []Section{
		d.claudeCode(set, fields),
		d.terminal(detected, probe, w),
		d.font(font, detected),
		d.configuration(cfg, cfgReport),
		d.render(cfg, detected, payload, paddingOf(set)),
	}}
	r.Summarise()
	return r
}

// probeResult is what the OSC 11 query produced, and what became of it.
type probeResult struct {
	Attempted bool
	Colour    paint.RGB
	OK        bool
	Err       error
	Cached    bool
	CacheErr  error
}

// probeBackground runs §6.1's rung 2 and caches the answer.
//
// This is half the reason the command exists. `render` is spawned without a
// terminal and cannot ask; doctor can, so it asks and writes the answer down
// where render will find it. A probe that fails costs 250 ms and is reported —
// §7.2's contract is honest degradation, loudly reported, not a guess
// presented as a fact.
func (d Deps) probeBackground() probeResult {
	if d.Probe == nil {
		return probeResult{}
	}
	res := probeResult{Attempted: true}
	c, err := d.Probe(caps.ProbeTimeout)
	if err != nil {
		res.Err = err
		return res
	}
	res.Colour, res.OK = c, true
	if err := caps.CacheBackground(d.Cache, d.Env, c); err != nil {
		res.CacheErr = err
		return res
	}
	res.Cached = true
	return res
}

// fontResult is the font measurement, and what became of it.
type fontResult struct {
	Measurement caps.TierMeasurement
	OK          bool
	Cached      bool
	CacheErr    error
}

// measureTier runs §6.3's measurement and caches it, for the same reason the
// probe is cached: resolving a family and parsing a cmap costs milliseconds
// that `render` does not have, so the command with time to be thorough does it
// once and every render after that reads the answer.
func (d Deps) measureTier() fontResult {
	m, ok := d.capsOptions().MeasureTier()
	res := fontResult{Measurement: m, OK: ok}
	if !ok {
		return res
	}
	if err := caps.CacheTier(d.Cache, d.Env, m.Tier); err != nil {
		res.CacheErr = err
		return res
	}
	res.Cached = true
	return res
}

// decodePayload reads the payload the user supplied, if any (§16).
func (d Deps) decodePayload() (schema.Payload, *schema.FieldReport) {
	if len(d.Payload) == 0 {
		return schema.Payload{}, nil
	}
	p, ok := schema.Decode(d.Payload)
	if !ok {
		return schema.Payload{}, nil
	}
	fields, ok := schema.Fields(d.Payload)
	if !ok {
		return p, nil
	}
	return p, &fields
}
