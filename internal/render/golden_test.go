package render_test

import (
	"testing"

	"github.com/SteveVitali/claude-readout/internal/render"
)

// TestCorpusByteIdentical is the exit criterion for the port: every one of the
// 112 frozen cases must reproduce the prototype's stdout byte-for-byte. The
// corpus is the oracle; a failure here is a defect in this program, never a
// reason to refresh the corpus.
func TestCorpusByteIdentical(t *testing.T) {
	c := loadCorpus(t)
	for _, tc := range c.Cases {
		t.Run(tc.ID, func(t *testing.T) {
			got := render.Line(inputFor(t, tc)) + "\n"
			if got != tc.Stdout {
				t.Errorf("stdout differs\n got: %q\nwant: %q", got, tc.Stdout)
			}
		})
	}
}
