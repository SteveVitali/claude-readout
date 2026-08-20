package caps

import (
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/paint"
)

// The OSC 11 exchange, tested against every way a terminal can behave: it
// answers, it answers slowly, it answers in a different dialect, it answers
// rubbish, it answers in pieces, and it does not answer at all.
//
// The last one is the case §7.2 is really about. Inside tmux or screen the
// query may be swallowed or answered by the multiplexer, and the only way to
// tell from here is to wait — which is why there is a 250 ms timeout and why
// it is tested rather than assumed.

// fakeTerminal is a terminal that replies with a script of chunks, optionally
// after a delay measured on the test's own clock.
type fakeTerminal struct {
	mu      sync.Mutex
	written strings.Builder
	chunks  []string
	// delay is how far the fake clock must have advanced before the first
	// chunk appears.
	delay   time.Duration
	elapsed *time.Duration
	err     error
}

func (f *fakeTerminal) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.written.Write(p)
	return len(p), nil
}

func (f *fakeTerminal) Read(p []byte) (int, error) {
	if f.err != nil {
		return 0, f.err
	}
	if *f.elapsed < f.delay || len(f.chunks) == 0 {
		// A tty in the mode rawTTY sets returns no bytes rather than
		// blocking; io.EOF is how Go's os package spells that.
		return 0, io.EOF
	}
	n := copy(p, f.chunks[0])
	f.chunks = f.chunks[1:]
	return n, nil
}

// testClock advances only when the code under test sleeps, so a 250 ms timeout
// costs the test nothing and the result does not depend on the machine.
func testClock() (now func() time.Time, sleep func(time.Duration), elapsed *time.Duration) {
	var d time.Duration
	base := time.Unix(1787200000, 0)
	return func() time.Time { return base.Add(d) },
		func(step time.Duration) { d += step },
		&d
}

func TestQueryOSC11(t *testing.T) {
	for _, tc := range []struct {
		name    string
		chunks  []string
		delay   time.Duration
		want    paint.RGB
		wantErr string
	}{
		{
			name:   "xterm's four-digit reply, BEL terminated",
			chunks: []string{"\x1b]11;rgb:1515/1919/1f1f\a"},
			want:   paint.RGB{R: 0x15, G: 0x19, B: 0x1f},
		},
		{
			name:   "ST terminated",
			chunks: []string{"\x1b]11;rgb:fafa/fafa/fafa\x1b\\"},
			want:   paint.RGB{R: 0xfa, G: 0xfa, B: 0xfa},
		},
		{
			// Two digits per component is the other common dialect, and the
			// width is what says where the radix point is: "ff" and "ffff" are
			// both full intensity.
			name:   "two digits per component",
			chunks: []string{"\x1b]11;rgb:ff/80/00\a"},
			want:   paint.RGB{R: 255, G: 128, B: 0},
		},
		{
			name:   "one digit per component",
			chunks: []string{"\x1b]11;rgb:f/8/0\a"},
			want:   paint.RGB{R: 255, G: 136, B: 0},
		},
		{
			name:   "rgba, with the alpha ignored",
			chunks: []string{"\x1b]11;rgba:0000/0000/0000/ffff\a"},
			want:   paint.RGB{},
		},
		{
			// The reply arrives in pieces, which is the normal case on a slow
			// pty: parsing must wait for the terminator rather than reading a
			// truncated component.
			name:   "a reply split across reads",
			chunks: []string{"\x1b]11;rgb:15", "15/1919/1f", "1f\a"},
			want:   paint.RGB{R: 0x15, G: 0x19, B: 0x1f},
		},
		{
			// Something else was in the buffer first — a keystroke, another
			// escape sequence. The reply is still in there.
			name:   "a reply behind other bytes",
			chunks: []string{"q\x1b[0n", "\x1b]11;rgb:0000/0000/0000\a"},
			want:   paint.RGB{},
		},
		{
			name:   "a late but timely reply",
			chunks: []string{"\x1b]11;rgb:1515/1919/1f1f\a"},
			delay:  200 * time.Millisecond,
			want:   paint.RGB{R: 0x15, G: 0x19, B: 0x1f},
		},
		{
			// §7.2's known-hard case: nothing comes back.
			name:    "no answer at all",
			wantErr: "did not answer",
		},
		{
			name:    "an answer that arrives after the deadline",
			chunks:  []string{"\x1b]11;rgb:1515/1919/1f1f\a"},
			delay:   time.Second,
			wantErr: "did not answer",
		},
		{
			name:    "an answer in a dialect we do not speak",
			chunks:  []string{"\x1b]11;cmyk:0/0/0/1\a"},
			wantErr: "unreadable",
		},
		{
			name:    "a truncated answer",
			chunks:  []string{"\x1b]11;rgb:1515/19"},
			wantErr: "unreadable",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now, sleep, elapsed := testClock()
			term := &fakeTerminal{chunks: tc.chunks, delay: tc.delay, elapsed: elapsed}
			got, err := queryOSC11(term, ProbeTimeout, now, sleep)

			if term.written.String() != osc11Query {
				t.Errorf("wrote %q, want the OSC 11 query %q", term.written.String(), osc11Query)
			}
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("want an error containing %q, got colour %v", tc.wantErr, got)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("error = %v, want it to contain %q", err, tc.wantErr)
				}
				// The timeout is a promise: a terminal that never answers must
				// not cost more than ProbeTimeout.
				if *elapsed > ProbeTimeout {
					t.Errorf("waited %v, want no more than %v", *elapsed, ProbeTimeout)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("colour = %v, want %v", got, tc.want)
			}
		})
	}
}

// A read that fails for a real reason is not a timeout: report it rather than
// waiting 250 ms to say nothing.
func TestQueryOSC11ReportsReadErrors(t *testing.T) {
	now, sleep, elapsed := testClock()
	term := &fakeTerminal{elapsed: elapsed, err: errors.New("input/output error")}
	if _, err := queryOSC11(term, ProbeTimeout, now, sleep); err == nil ||
		!strings.Contains(err.Error(), "input/output error") {
		t.Errorf("error = %v, want the underlying read error", err)
	}
	if *elapsed != 0 {
		t.Errorf("waited %v on a hard error, want to fail immediately", *elapsed)
	}
}

func TestParseOSC11(t *testing.T) {
	for _, s := range []string{
		"",
		"\x1b]11;",              // no terminator yet
		"\x1b]11;rgb:1515/1919", // truncated
		"\x1b]11;rgb://///\a",
		"\x1b]11;rgb:zzzz/0000/0000\a",
		"\x1b]11;rgb:11111/0000/0000\a", // five digits is not a component
		"\x1b]10;rgb:0000/0000/0000\a",  // that is the foreground, not the background
	} {
		if c, ok := parseOSC11(s); ok {
			t.Errorf("parseOSC11(%q) = %v, want no answer", s, c)
		}
	}
}
