package paint

import "math"

// RoundToEven rounds half to even, matching Python's built-in round(), and
// returns an int. NaN and infinities round to 0 rather than an
// implementation-defined conversion — never fail loudly (§5.1).
//
// This lives in paint because the boundary-cell blend needs it, but every
// number the status line prints goes through it: percentages, compacted token
// counts and reset countdowns are all rounded by the reference the same way.
func RoundToEven(f float64) int {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return int(math.RoundToEven(f))
}
