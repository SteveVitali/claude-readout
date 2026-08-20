package caps

import "strings"

// Path arithmetic for the operating system this Options *describes*, which is
// not necessarily the one the binary was built for.
//
// Every ladder in this package takes its OS as a parameter (see font.go's
// header): §7.1 promises six targets, and a Windows path that is only ever
// exercised on Windows is a path exercised once a release. `path/filepath`
// cannot serve that design — its separator is chosen at compile time, so
// `filepath.Join` on a Windows runner turns a described macOS font directory
// into `\System\Library\Fonts` and the described filesystem stops answering.
// The separator has to come from o.GOOS, exactly like every other answer here.
//
// In production o.GOOS *is* the host, so these are `filepath` by another name.
// The difference only shows up in the tests, which is the point: it is what
// lets one machine test all three ladders, and what makes the Windows runner
// worth having rather than a second Linux.

// sep is the separator o.GOOS writes paths with.
//
// An unset GOOS means the host, exactly as withDefaults would have filled it
// in. Detect fills in only Env before walking the §6.1 ladders, so the shipped
// `render` path reaches configPaths with GOOS still empty — and "unknown" has
// to mean "this machine", never "Unix".
func (o Options) sep() string {
	goos := o.GOOS
	if goos == "" {
		goos = runtimeGOOS
	}
	if goos == "windows" {
		return `\`
	}
	return "/"
}

// join builds a path for o.GOOS. Empty elements are dropped and a separator
// already at the end of an element is not doubled, so joining onto `C:\` or
// onto a directory read out of the environment behaves.
func (o Options) join(elem ...string) string {
	sep := o.sep()
	var b strings.Builder
	for _, e := range elem {
		if e == "" {
			continue
		}
		if b.Len() > 0 && !strings.HasSuffix(b.String(), sep) {
			b.WriteString(sep)
		}
		b.WriteString(e)
	}
	return b.String()
}

// base is the last element of a path written for o.GOOS.
func (o Options) base(path string) string {
	if i := strings.LastIndex(path, o.sep()); i >= 0 {
		return path[i+1:]
	}
	return path
}
