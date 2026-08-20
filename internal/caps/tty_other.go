//go:build !darwin && !linux

package caps

// ttyWidth has no portable answer here; the ladder falls through to the
// default and doctor says so.
func ttyWidth() (int, bool) { return 0, false }
