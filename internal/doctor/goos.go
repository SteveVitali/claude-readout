package doctor

import "runtime"

// runtimeGOOS is the platform this binary was built for, and the default for
// Deps.GOOS. It is a function of its own so that the one file mentioning
// `runtime` is this one.
func runtimeGOOS() string { return runtime.GOOS }
