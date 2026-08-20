package caps_test

import (
	"os"
	"testing"
	"time"

	"github.com/SteveVitali/claude-readout/internal/caps"
	"github.com/SteveVitali/claude-readout/internal/paint"
)

// §6.1 rung 3. The trailing field of COLORFGBG is the background's palette
// index; 7 and 9-15 are light, everything else dark.
func TestColorFGBG(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  caps.Appearance
		ok    bool
	}{
		{"15;0", caps.Dark, true},
		{"0;15", caps.Light, true},
		{"15;7", caps.Light, true},
		{"15;9", caps.Light, true},
		{"15;8", caps.Dark, true},
		{"15;6", caps.Dark, true},
		{"15;default;0", caps.Dark, true},
		{"0;default;15", caps.Light, true},
		{"default;default;7", caps.Light, true},
		// Not answers: the rung falls through rather than guessing.
		{"", "", false},
		{"7", "", false},
		{"15;grey", "", false},
		{"15;", "", false},
	} {
		got, ok := caps.FromColorFGBG(tc.value)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("FromColorFGBG(%q) = %q, %v; want %q, %v", tc.value, got, ok, tc.want, tc.ok)
		}
	}
}

// fakeStore is a cache with one entry and a controllable age.
type fakeStore struct {
	key  string
	data []byte
	age  time.Duration
	put  map[string][]byte
}

func (s *fakeStore) Get(key string, ttl time.Duration) ([]byte, bool) {
	if key != s.key || s.data == nil || s.age >= ttl {
		return nil, false
	}
	return s.data, true
}

func (s *fakeStore) Put(key string, data []byte) error {
	if s.put == nil {
		s.put = map[string][]byte{}
	}
	s.put[key] = data
	return nil
}

// The whole of §6.1, rung by rung, with each rung shown losing to the one
// above it. The order is the product's central claim, so it is asserted rather
// than assumed.
func TestAppearanceLadder(t *testing.T) {
	itermDark := f1Files(t, "com.googlecode.iterm2.plist", "GlobalPreferences-dark.plist")
	cached := func(env map[string]string, hex string) *fakeStore {
		return &fakeStore{key: caps.BackgroundKey(fakeEnv(env)), data: []byte(hex)}
	}

	base := map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM": "xterm-256color"}
	withFGBG := merge(base, map[string]string{"COLORFGBG": "0;15"})

	for _, tc := range []struct {
		name       string
		env        map[string]string
		cache      caps.Store
		readFile   func(string) ([]byte, error)
		want       caps.Appearance
		wantSource caps.AppearanceSource
	}{
		{
			name:       "nothing at all defaults to dark",
			env:        map[string]string{},
			want:       caps.Dark,
			wantSource: caps.AppearanceFromDefault,
		},
		{
			name:       "the terminal's config answers when nothing else does",
			env:        base,
			readFile:   itermDark,
			want:       caps.Dark,
			wantSource: caps.AppearanceFromTermConf,
		},
		{
			// The rung order that was learned the hard way: COLORFGBG is
			// published by the running terminal, the config file is what it
			// was told once, and when they disagreed COLORFGBG was right.
			name:       "COLORFGBG outranks the terminal's config",
			env:        withFGBG,
			readFile:   itermDark,
			want:       caps.Light,
			wantSource: caps.AppearanceFromColorFGBG,
		},
		{
			name:       "a cached OSC 11 answer outranks COLORFGBG",
			env:        withFGBG,
			cache:      cached(withFGBG, "#101010"),
			readFile:   itermDark,
			want:       caps.Dark,
			wantSource: caps.AppearanceFromOSC11,
		},
		{
			name:       "the environment outranks every probe",
			env:        merge(withFGBG, map[string]string{caps.EnvTheme: "dark"}),
			cache:      cached(withFGBG, "#ffffff"),
			readFile:   itermDark,
			want:       caps.Dark,
			wantSource: caps.AppearanceFromEnv,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read := tc.readFile
			if read == nil {
				read = func(string) ([]byte, error) { return nil, os.ErrNotExist }
			}
			got := caps.Detect(caps.Options{
				Env:      fakeEnv(tc.env),
				Home:     f1Home,
				GOOS:     "darwin",
				Cache:    tc.cache,
				ReadFile: read,
			})
			if got.Appearance != tc.want {
				t.Errorf("appearance = %q, want %q", got.Appearance, tc.want)
			}
			if got.AppearanceSource != tc.wantSource {
				t.Errorf("source = %q, want %q", got.AppearanceSource, tc.wantSource)
			}
		})
	}
}

// A config pin outranks the whole ladder: detection is a default, never a cage
// (§6).
func TestConfigPinOutranksTheLadder(t *testing.T) {
	kv := map[string]string{"COLORFGBG": "0;15"}
	got := caps.Detect(caps.Options{Env: fakeEnv(kv)}).Apply(caps.Override{Appearance: "dark"})
	if got.Appearance != caps.Dark || got.AppearanceSource != caps.AppearanceFromConfig {
		t.Errorf("appearance = %q from %q, want dark from config", got.Appearance, got.AppearanceSource)
	}
}

// §6.1 rung 2 in both halves: what `theme probe` writes is what `render`
// reads, and an answer older than the TTL is not read at all.
func TestBackgroundCacheRoundTrip(t *testing.T) {
	kv := map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM": "xterm-256color"}
	store := &fakeStore{}

	if err := caps.CacheBackground(store, fakeEnv(kv), paint.RGB{R: 0xfa, G: 0xfa, B: 0xfa}); err != nil {
		t.Fatalf("CacheBackground: %v", err)
	}
	key := caps.BackgroundKey(fakeEnv(kv))
	written := string(store.put[key])
	if written != "#fafafa" {
		t.Fatalf("cached %q under %q, want #fafafa", written, key)
	}

	fresh := &fakeStore{key: key, data: []byte(written), age: time.Minute}
	got := caps.Detect(caps.Options{Env: fakeEnv(kv), Cache: fresh,
		ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist }})
	if got.Appearance != caps.Light || got.AppearanceSource != caps.AppearanceFromOSC11 {
		t.Errorf("fresh cache: %q from %q, want light from the probe", got.Appearance, got.AppearanceSource)
	}

	stale := &fakeStore{key: key, data: []byte(written), age: caps.BackgroundTTL + time.Second}
	got = caps.Detect(caps.Options{Env: fakeEnv(kv), Cache: stale,
		ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist }})
	if got.AppearanceSource == caps.AppearanceFromOSC11 {
		t.Error("a cache entry past its TTL was still believed")
	}

	// A corrupt entry is a miss, not a crash: the ladder goes on below it.
	corrupt := &fakeStore{key: key, data: []byte("not a colour"), age: time.Minute}
	got = caps.Detect(caps.Options{Env: fakeEnv(kv), Cache: corrupt,
		ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist }})
	if got.Appearance != caps.Dark || got.AppearanceSource == caps.AppearanceFromOSC11 {
		t.Errorf("corrupt cache: %q from %q, want the ladder to continue below it",
			got.Appearance, got.AppearanceSource)
	}
}

// Two terminals on one machine routinely have different themes, so one
// terminal's answer must not be served to another.
func TestBackgroundKeyIsPerTerminal(t *testing.T) {
	a := caps.BackgroundKey(fakeEnv(map[string]string{"TERM_PROGRAM": "iTerm.app", "TERM": "xterm-256color"}))
	b := caps.BackgroundKey(fakeEnv(map[string]string{"TERM_PROGRAM": "Apple_Terminal", "TERM": "xterm-256color"}))
	if a == b {
		t.Errorf("two terminals share the cache key %q", a)
	}
	if caps.BackgroundKey(fakeEnv(nil)) == "" {
		t.Error("a terminal that identifies itself with nothing still needs a key")
	}
}

// The classifier, at the boundary and at the ends.
func TestAppearanceFor(t *testing.T) {
	for _, tc := range []struct {
		color paint.RGB
		want  caps.Appearance
	}{
		{paint.RGB{}, caps.Dark},
		{paint.RGB{R: 255, G: 255, B: 255}, caps.Light},
		{paint.RGB{R: 0x15, G: 0x19, B: 0x1f}, caps.Dark},  // F1's real background
		{paint.RGB{R: 0xfa, G: 0xfa, B: 0xfa}, caps.Light}, // and its light-mode one
		// The split is at 0.5 of the gamma-encoded luma, so mid-grey lands
		// either side of it by one unit. Neither answer is meaningfully more
		// right; what matters is that the boundary is where it is documented.
		{paint.RGB{R: 127, G: 127, B: 127}, caps.Dark},
		{paint.RGB{R: 128, G: 128, B: 128}, caps.Light},
	} {
		if got := caps.AppearanceFor(tc.color); got != tc.want {
			t.Errorf("AppearanceFor(%v) = %q (luma %.3f), want %q",
				tc.color, got, caps.Luma(tc.color), tc.want)
		}
	}
}

func fakeEnv(pairs map[string]string) caps.Env { return env(pairs) }

func merge(base, extra map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}
