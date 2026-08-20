package doctor

import (
	"fmt"
	"time"

	"github.com/SteveVitali/claude-readout/internal/config"
	"github.com/SteveVitali/claude-readout/internal/segment"
)

// configuration is §8's half of the report: which files were read, what they
// resolved to, and what anything wrong with them costs.
//
// The custom-segment rows are the interesting ones. §8 promises that `doctor`
// reports a custom segment that exceeds its budget, and the report is produced
// *without running the command*: every run persists what it cost in its own
// cache entry, so this reads the same entry `render` wrote. A diagnostic that
// shells out to the user's own commands to find out how slow they are would be
// a diagnostic that changes what it measures.
func (d Deps) configuration(cfg config.Resolved, rep config.Report) Section {
	findings := []Finding{d.configFile(rep)}
	if rep.ProjectPath != "" {
		findings = append(findings, Finding{ID: "config.project", Label: "project file",
			Status: OK}.withValue("%s", tildeIn(rep.ProjectPath, d.Home)).
			note("A project file overrides your own config for this directory tree."))
	}
	if rep.Preset != "" && rep.Preset != config.PresetDefault {
		findings = append(findings, Finding{ID: "config.preset", Label: "preset",
			Status: OK}.withValue("%s", rep.Preset))
	}
	findings = append(findings, segmentCount(cfg))
	findings = append(findings, d.customSegments(cfg)...)
	findings = append(findings, d.configProblems(rep)...)
	return Section{Title: "Config", Findings: findings}
}

func (d Deps) configFile(rep config.Report) Finding {
	f := Finding{ID: "config.file", Label: "file", Status: OK}.
		withValue("%s", tildeIn(rep.UserPath, d.Home))
	if !rep.UserExists {
		return f.withEvidence("not present").
			note("Every key has a default, so no file is not a fault — it is what a fresh " +
				"install looks like.")
	}
	return f
}

func segmentCount(cfg config.Resolved) Finding {
	custom := 0
	for _, s := range cfg.Segments {
		if s.Kind == segment.KindCustom {
			custom++
		}
	}
	value := fmt.Sprintf("%d enabled", len(cfg.Segments))
	if custom > 0 {
		value += fmt.Sprintf(", %d custom", custom)
	}
	return Finding{ID: "config.segments", Label: "segments", Status: OK}.withValue("%s", value)
}

// customSegments reports what each `custom` segment last cost, from its cache
// entry.
func (d Deps) customSegments(cfg config.Resolved) []Finding {
	var out []Finding
	n := 0
	for _, spec := range cfg.Segments {
		if spec.Kind != segment.KindCustom || spec.Command == "" {
			continue
		}
		n++
		out = append(out, d.customSegment(spec, n))
	}
	return out
}

func (d Deps) customSegment(spec segment.Spec, n int) Finding {
	budget := spec.TimeoutMS
	if budget <= 0 {
		budget = segment.DefaultTimeoutMS
	}
	// Numbered rather than named: §8's `label` belongs to a meter and has no
	// effect on a custom row, so the only thing that identifies one is its
	// command — which is too long for a label column and is printed under the
	// row instead.
	f := Finding{
		ID:     fmt.Sprintf("config.custom.%d", n),
		Label:  fmt.Sprintf("custom #%d", n),
		Status: OK,
	}.via("%s", spec.Command)

	key := segment.CustomCacheKey(spec.Command)
	entry, ok := d.Cache.Peek(key)
	if !ok {
		return f.withValue("not yet run (budget %dms)", budget).
			note("Nothing in the cache, so this segment has not run since the cache was " +
				"last swept. Its cost appears here after the next render.")
	}
	result, ok := segment.DecodeResult(entry.Data)
	if !ok {
		return f.withValue("unreadable cache entry").
			note("The cached result could not be decoded; the next render will overwrite it.")
	}

	f = f.withValue("last run %dms (budget %dms)", result.Millis, budget).
		withEvidence("%s old", roundAge(entry.Age))

	switch {
	case result.TimedOut:
		f = f.warn("segment.timeout_ms",
			"The command was killed at its %dms timeout, and the failure is cached like any "+
				"other result — otherwise it would cost the full timeout on every render. "+
				"Raise [[segment]] timeout_ms, make the command faster, or remove the row.",
			budget)
		f.Fix = d.forgetFix("config.custom."+itoa(n)+".forget", key,
			"drop the cached failure so the next render tries again")
	case result.Err != "":
		f = f.warn("segment.command",
			"The command failed (%s), so the segment renders nothing. Fix or remove the "+
				"[[segment]] command.", result.Err)
		f.Fix = d.forgetFix("config.custom."+itoa(n)+".forget", key,
			"drop the cached failure so the next render tries again")
	case result.Millis > int64(budget):
		f = f.warn("segment.timeout_ms",
			"The last run took longer than its own [[segment]] timeout_ms. It is cached for "+
				"%ds, so the cost is paid once per window rather than on every render — but "+
				"every cache miss costs it.", spec.CacheTTLS)
	}
	return f
}

// forgetFix removes one cache entry. It is the only automatic fix that is not
// a config pin, and it qualifies for the same reason they do: it writes inside
// this program's own cache directory, and the thing it removes is a *failure*
// being remembered rather than an answer.
func (d Deps) forgetFix(id, key, instruction string) *Fix {
	store := d.Cache
	return &Fix{
		ID:          id,
		Target:      store.Path(key),
		Automatic:   true,
		Instruction: instruction,
		apply: func(dryRun bool) (string, error) {
			if dryRun {
				return "forget the cached result for this segment", nil
			}
			store.Remove(key)
			return "forgot the cached result for this segment", nil
		},
	}
}

// roundAge prints a duration at the resolution a human reads it at: a cache
// entry's age, and the TTL it will be believed for.
func roundAge(age time.Duration) string {
	switch {
	case age < time.Minute:
		return fmt.Sprintf("%ds", int(age.Seconds()))
	case age < time.Hour:
		return fmt.Sprintf("%dm", int(age.Minutes()))
	case age < 48*time.Hour:
		return fmt.Sprintf("%dh", int(age.Hours()))
	}
	return fmt.Sprintf("%dd", int(age.Hours()/24))
}

// configProblems turns every problem the loader found into a finding. They
// arrive already attributed to the layer that contains them, which is what
// makes the key in the silencing column point at the file the user has to
// edit rather than at the topmost one.
func (d Deps) configProblems(rep config.Report) []Finding {
	var out []Finding
	for i, p := range rep.Problems {
		// The message is prose and the column is 42 wide, so the row carries
		// the classification and the note carries the sentence. Which of the
		// two a reader needs depends on whether they already know what they
		// typed.
		f := Finding{
			ID:    fmt.Sprintf("config.problem.%d", i+1),
			Label: problemLabel(p),
		}.withValue("%s", problemHeadline(p)).
			via("%s", tildeIn(p.Source, d.Home)).
			note("%s.", p.Message)
		if p.Severity == config.Error {
			f = f.fail(manualFix(f.ID+".fix",
				"Correct or remove %s; until then this build uses the default.",
				problemKey(p)))
		} else {
			f = f.warn(problemKey(p),
				"%s is not recognised by this build, so it does nothing — and it does not "+
					"stop the status line rendering. A newer version may understand it.",
				problemKey(p))
		}
		out = append(out, f)
	}
	return out
}

// problemHeadline is the severity in the vocabulary §8 uses for it: an error
// is a value this build cannot honour, a warning is a key it does not know.
func problemHeadline(p config.Problem) string {
	if p.Severity == config.Error {
		return "not honoured"
	}
	return "not recognised"
}

func problemLabel(p config.Problem) string {
	if p.Key == "" {
		return string(p.Severity)
	}
	return p.Key
}

func problemKey(p config.Problem) string {
	if p.Key == "" {
		return "the offending key"
	}
	return p.Key
}
