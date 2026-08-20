package caps

import (
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/SteveVitali/claude-readout/internal/paint"
)

// §6.1 rung 2: ask the terminal what colour it is.
//
// OSC 11 is the only signal that reports the pixels actually on the screen
// rather than something a config file said once, which is why the ladder puts
// it at the top and why the configurator is not optional garnish. It needs a
// tty, so `render` cannot use it directly (§5.1); the commands that have one
// run it and cache the answer.

// ProbeTimeout is §7.2's number. tmux and screen are the known-hard case: the
// query may be swallowed, or answered by the multiplexer instead of by the
// host terminal, and there is no way to tell the difference from here except
// by waiting. 250 ms is long enough for a terminal that is going to answer and
// short enough that a person running `doctor` does not notice.
const ProbeTimeout = 250 * time.Millisecond

// osc11Query is the request: OSC 11, "?" for "tell me", BEL to end it.
const osc11Query = "\x1b]11;?\a"

// ErrNoTTY reports that there is no terminal to ask. It is a fact about the
// environment, not a failure — `render` is in exactly this position on every
// invocation.
var ErrNoTTY = errors.New("no terminal available to probe")

// ProbeBackground asks the controlling terminal for its background colour.
//
// It is the function `theme probe`, `doctor` and `init` call. On success the
// caller is expected to cache the answer (see Options.Probe), because this is
// the only path by which the best signal ever reaches the hot path.
func ProbeBackground(timeout time.Duration) (paint.RGB, error) {
	tty, restore, err := rawTTY()
	if err != nil {
		return paint.RGB{}, err
	}
	defer restore()
	return queryOSC11(tty, timeout, time.Now, time.Sleep)
}

// queryOSC11 is the protocol, separated from the terminal so it can be tested
// against a reply that is late, truncated, malformed or absent — which is most
// of what this function has to survive.
func queryOSC11(rw io.ReadWriter, timeout time.Duration, now func() time.Time, sleep func(time.Duration)) (paint.RGB, error) {
	if _, err := io.WriteString(rw, osc11Query); err != nil {
		return paint.RGB{}, err
	}
	deadline := now().Add(timeout)
	var buf []byte
	chunk := make([]byte, 64)
	for now().Before(deadline) {
		n, err := rw.Read(chunk)
		if n > 0 {
			buf = append(buf, chunk[:n]...)
			if c, ok := parseOSC11(string(buf)); ok {
				return c, nil
			}
			// A reply that has arrived but is not yet complete: keep reading
			// without sleeping, the rest is already on its way.
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return paint.RGB{}, err
		}
		// Nothing yet. A tty in the mode rawTTY sets returns after a tenth of
		// a second with no bytes, which is a "not yet" and not an EOF; a test's
		// fake returns immediately, so the sleep is what keeps this from being
		// a spin loop in either case.
		sleep(5 * time.Millisecond)
	}
	if len(buf) > 0 {
		return paint.RGB{}, errors.New("terminal answered OSC 11 with something unreadable")
	}
	return paint.RGB{}, errors.New("terminal did not answer OSC 11 within " + timeout.String())
}

// parseOSC11 reads the reply: ESC ] 11 ; rgb:RRRR/GGGG/BBBB terminated by BEL
// or by ST (ESC \).
//
// Components are hexadecimal and may be 1 to 4 digits wide; xterm sends 4,
// others send 2, and the width is what says where the radix point is — "ff" and
// "ffff" are both full intensity, "0f" is not the same colour as "000f".
func parseOSC11(s string) (paint.RGB, bool) {
	i := strings.Index(s, "]11;")
	if i < 0 {
		return paint.RGB{}, false
	}
	body := s[i+len("]11;"):]
	// The terminator tells us the reply is complete. Without one, more bytes
	// may still be coming and parsing now would read a truncated component.
	end := strings.IndexAny(body, "\a\x1b")
	if end < 0 {
		return paint.RGB{}, false
	}
	body = body[:end]

	// "rgb:" is the standard spelling; "rgba:" appears on a few terminals and
	// carries an extra trailing component, which is ignored.
	switch {
	case strings.HasPrefix(body, "rgba:"):
		body = body[len("rgba:"):]
	case strings.HasPrefix(body, "rgb:"):
		body = body[len("rgb:"):]
	default:
		return paint.RGB{}, false
	}
	parts := strings.Split(body, "/")
	if len(parts) < 3 {
		return paint.RGB{}, false
	}
	var out [3]uint8
	for i := 0; i < 3; i++ {
		v, ok := hexComponent(parts[i])
		if !ok {
			return paint.RGB{}, false
		}
		out[i] = v
	}
	return paint.RGB{R: out[0], G: out[1], B: out[2]}, true
}

// hexComponent scales an n-digit hex component to 8 bits.
func hexComponent(s string) (uint8, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 4 {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, false
	}
	max := float64(uint32(1)<<(4*len(s)) - 1)
	return uint8(float64(n)/max*255 + 0.5), true
}
