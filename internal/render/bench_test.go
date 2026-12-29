package render_test

import (
	"sort"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/render"
)

// The hot budget (§5.1). render is invoked on every UI event and on every
// refresh interval, so this is a product requirement, not a nicety.
const p99Budget = 10 * time.Millisecond

// TestRenderP99 gates the budget in the ordinary test run, so a regression
// fails the build rather than waiting for someone to read a benchmark.
//
// It measures the pipeline — decode through paint — at every colour depth and
// every glyph tier, which is the part that runs on every render. The external
// readers (git, the renewal date) are deliberately outside it: they are cached,
// and their caching is a separate concern from this arithmetic.
func TestRenderP99(t *testing.T) {
	if testing.Short() {
		t.Skip("timing test")
	}
	c := loadCorpus(t)
	shipped := loadedConfig(t, "")
	inputs := make([]render.Input, 0, len(c.Cases)*8)
	for _, tc := range c.Cases {
		in := inputFor(t, tc)
		// The default config, not the corpus's: this is a promise about the
		// line people run, and the shrinking fitter is the one with more to do.
		in.Config = shipped
		inputs = append(inputs, in)
		// Every tier. The eighth-block ramp adds an index computation and a
		// slice read per meter, and the ascii tier renders a wider ellipsis
		// that changes how far down its ladder the fitter goes — neither is
		// free, so neither is assumed to be (§6.3).
		for _, tier := range []caps.Tier{caps.ASCII, caps.Extended, caps.NerdFont} {
			retiered := in
			retiered.Caps.Tier = tier
			inputs = append(inputs, retiered)
		}
		// Every depth, not just the corpus's truecolor. Quantisation is a
		// search over 240 candidate colours per painted segment (§6.2), which
		// is the one part of the paint stage whose cost is not obviously
		// constant — so it is measured against the budget rather than assumed
		// to be free.
		for _, depth := range []caps.Depth{caps.Depth256, caps.Depth16, caps.NoColor} {
			quantised := in
			quantised.Caps.Depth = depth
			inputs = append(inputs, quantised)
		}
	}

	const rounds = 20
	samples := make([]time.Duration, 0, len(inputs)*rounds)
	for i := 0; i < rounds; i++ {
		for _, in := range inputs {
			start := time.Now()
			render.Line(in)
			samples = append(samples, time.Since(start))
		}
	}
	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })

	p99 := samples[len(samples)*99/100]
	t.Logf("render over %d samples: p50 %v, p99 %v, max %v",
		len(samples), samples[len(samples)/2], p99, samples[len(samples)-1])
	if p99 > p99Budget {
		t.Errorf("p99 render = %v, budget %v", p99, p99Budget)
	}
}

func BenchmarkRender(b *testing.B) {
	c, err := corpusForBench()
	if err != nil {
		b.Fatal(err)
	}
	for _, name := range []string{"nominal.w120.dark", "danger.w160.light", "empty.w100.dark"} {
		in, ok := c[name]
		if !ok {
			b.Fatalf("no corpus case %s", name)
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				render.Line(in)
			}
		})
	}
}
