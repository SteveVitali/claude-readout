// Package git reads the repository state the status line shows. One
// `git status --porcelain=v2 --branch` yields branch, upstream drift and file
// states together, which is the only shape of this that fits a 10 ms budget.
package git

// State is what the line knows about the repository. The zero value means
// "not a repository, or we could not tell" — and renders as nothing at all,
// which is the correct answer for a directory that is not under version
// control.
type State struct {
	Repo   string
	Branch string
	OID    string

	Staged    int
	Unstaged  int
	Untracked int
	Conflict  int

	Ahead  int
	Behind int
}
