// Package git reads the repository state the status line shows. One
// `git status --porcelain=v2 --branch` yields branch, upstream drift and file
// states together, which is the only shape of this that fits a 10 ms budget —
// and even that is too expensive to pay on every UI event, so the answer is
// cached with a short TTL (§5.1).
package git

// State is what the line knows about the repository. The zero value means
// "not a repository, or we could not tell" — and renders as nothing at all,
// which is the correct answer for a directory that is not under version
// control.
//
// The JSON tags are the cache's wire format. They are stable once introduced:
// an entry written by one build is read by the next, and a renamed field would
// silently become a missing one.
type State struct {
	Repo   string `json:"repo,omitempty"`
	Branch string `json:"branch,omitempty"`
	OID    string `json:"oid,omitempty"`

	Staged    int `json:"staged,omitempty"`
	Unstaged  int `json:"unstaged,omitempty"`
	Untracked int `json:"untracked,omitempty"`
	Conflict  int `json:"conflict,omitempty"`

	Ahead  int `json:"ahead,omitempty"`
	Behind int `json:"behind,omitempty"`
}
