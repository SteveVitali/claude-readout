// Package corpus loads the frozen reference corpus: 112 cases captured from
// the Python prototype that this port reproduces byte-for-byte.
//
// The corpus is an oracle, not an output. It is never regenerated from the Go
// implementation — that would make the test assert only that the code agrees
// with itself.
package corpus

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
)

// Corpus is the whole frozen file.
type Corpus struct {
	GeneratedBy string  `json:"generated_by"`
	FrozenClock float64 `json:"frozen_clock"`
	Note        string  `json:"note"`
	Cases       []Case  `json:"cases"`
}

// Case is one pinned render: a payload and an environment in, exact bytes out.
type Case struct {
	ID    string            `json:"id"`
	State string            `json:"state"`
	Width int               `json:"width"`
	Theme string            `json:"theme"`
	Env   map[string]string `json:"env"`
	Stdin json.RawMessage   `json:"stdin"`
	// Stdout includes the trailing newline the prototype writes.
	Stdout string `json:"stdout"`
	Exit   int    `json:"exit"`
}

// Path is the corpus file's location.
const Path = "reference/corpus/golden.json"

// Load reads the corpus from the repository, wherever the test happens to be
// running from.
func Load() (*Corpus, error) {
	b, err := os.ReadFile(filepath.Join(Root(), Path))
	if err != nil {
		return nil, err
	}
	var c Corpus
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// Root is the repository root, resolved from this file's own location so that
// tests do not depend on the working directory.
func Root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}
