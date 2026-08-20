package caps

import (
	"path/filepath"

	"github.com/SteveVitali/claude-readout/internal/paint"
)

// F1 — the failure this whole ladder exists for.
//
// iTerm2's profile carries *both* a "Background Color" and a "Background Color
// (Dark)". With macOS in dark mode and the profile's "Use Separate Colors for
// Light and Dark Mode" switched on, the second one is what is on the screen —
// and reading the first one gave "light" for a terminal that was plainly
// black, which is how a status line ends up invisible.
//
// §6.1 states the fix as law: the variant keys are handled, gated on
// AppleInterfaceStyle. testdata/f1/ holds the profile that produced the bug,
// transcribed from the machine it happened on, so it can never come back.

const (
	itermPrefs      = "com.googlecode.iterm2.plist"
	itermBookmarks  = "New Bookmarks"
	itermDefaultKey = "Default Bookmark Guid"
	itermVariantKey = "Use Separate Colors for Light and Dark Mode"
	itermBGKey      = "Background Color"
)

func (o Options) itermBackground() (paint.RGB, bool) {
	if o.Home == "" {
		return paint.RGB{}, false
	}
	data, err := o.readFile(filepath.Join(o.Home, "Library", "Preferences", itermPrefs))
	if err != nil {
		return paint.RGB{}, false
	}
	root, err := parsePlist(data)
	if err != nil {
		return paint.RGB{}, false
	}
	prefs, ok := plistDict(root)
	if !ok {
		return paint.RGB{}, false
	}
	profile, ok := o.itermProfile(prefs)
	if !ok {
		return paint.RGB{}, false
	}

	// The gate. Two conditions, and both matter: macOS has to be in dark mode,
	// and the profile has to be the kind that keeps two colour sets. A profile
	// with the switch off shows its single "Background Color" in both modes,
	// so preferring the variant there would invent the mirror image of F1.
	key := itermBGKey
	if separate, _ := profile[itermVariantKey].(bool); separate {
		if dark, known := o.appleDarkMode(); known && dark {
			key = itermBGKey + " (Dark)"
		} else if known {
			key = itermBGKey + " (Light)"
		}
	}
	if c, ok := itermColor(profile[key]); ok {
		return c, true
	}
	// A profile that has the switch on but not the variant this mode wants is
	// malformed rather than impossible; fall back to the plain key rather than
	// to no answer at all.
	return itermColor(profile[itermBGKey])
}

// itermProfile picks the profile this session is actually using: the one named
// by ITERM_PROFILE, else the one the Default Bookmark Guid points at, else the
// first. The reference implementation took the first unconditionally, which is
// right on a single-profile setup and quietly wrong on any other.
func (o Options) itermProfile(prefs map[string]plistValue) (map[string]plistValue, bool) {
	list, ok := prefs[itermBookmarks].([]plistValue)
	if !ok || len(list) == 0 {
		return nil, false
	}
	profiles := make([]map[string]plistValue, 0, len(list))
	for _, entry := range list {
		if p, ok := plistDict(entry); ok {
			profiles = append(profiles, p)
		}
	}
	if len(profiles) == 0 {
		return nil, false
	}
	if name, ok := o.Env("ITERM_PROFILE"); ok && name != "" {
		for _, p := range profiles {
			if n, _ := p["Name"].(string); n == name {
				return p, true
			}
		}
	}
	if guid, ok := prefs[itermDefaultKey].(string); ok && guid != "" {
		for _, p := range profiles {
			if g, _ := p["Guid"].(string); g == guid {
				return p, true
			}
		}
	}
	return profiles[0], true
}

// itermColor reads one of iTerm's colour dictionaries: components as floats in
// 0..1, which is Cocoa's convention and not the 0..255 one.
func itermColor(v plistValue) (paint.RGB, bool) {
	d, ok := plistDict(v)
	if !ok {
		return paint.RGB{}, false
	}
	r, rok := plistFloat(d["Red Component"])
	g, gok := plistFloat(d["Green Component"])
	b, bok := plistFloat(d["Blue Component"])
	if !rok || !gok || !bok {
		return paint.RGB{}, false
	}
	return paint.RGB{R: channel8(r), G: channel8(g), B: channel8(b)}, true
}

func channel8(f float64) uint8 {
	switch {
	case f <= 0:
		return 0
	case f >= 1:
		return 255
	}
	return uint8(f*255 + 0.5)
}

// appleDarkMode reads macOS's global appearance.
//
// The value is read from the preferences file rather than from `defaults read`,
// because this runs on the render path and a fork costs more than the whole
// render budget. The key's *absence* is the signal for light mode — that is
// macOS's own convention, not a guess — so a file that parses without it is a
// known answer, and only an unreadable file is unknown.
//
// One caveat, and `doctor` is where it belongs: cfprefsd holds preferences in
// memory and the file on disk can lag a mode switch by a few seconds. Every
// rung above this one is unaffected, and the answer is re-derived on the next
// render.
func (o Options) appleDarkMode() (dark, known bool) {
	if o.Home == "" {
		return false, false
	}
	data, err := o.readFile(filepath.Join(o.Home, "Library", "Preferences", ".GlobalPreferences.plist"))
	if err != nil {
		return false, false
	}
	root, err := parsePlist(data)
	if err != nil {
		return false, false
	}
	prefs, ok := plistDict(root)
	if !ok {
		return false, false
	}
	style, _ := prefs["AppleInterfaceStyle"].(string)
	return style == "Dark", true
}

// appleAppearanceBackground is the coarse macOS rung: no colour, just which
// way the OS is dressed. It is what Terminal.app gets, because Terminal.app
// answers neither OSC 11 nor a readable colour key (§7.2), and a nominal
// background of the right polarity beats defaulting to dark on a white screen.
func (o Options) appleAppearanceBackground() (paint.RGB, bool) {
	dark, known := o.appleDarkMode()
	if !known {
		return paint.RGB{}, false
	}
	if dark {
		return paint.RGB{R: 0x1e, G: 0x1e, B: 0x1e}, true
	}
	return paint.RGB{R: 0xff, G: 0xff, B: 0xff}, true
}
