package doctor

import (
	"encoding/json"
	"io"
)

// JSONSchema is the version of the `--json` document.
//
// §10 asks for `--json` "for CI", which makes this shape an API: something
// will grep it in a pipeline nobody here can see. So it is versioned from the
// first release, and the rules are the ordinary ones — fields may be added,
// existing fields keep their meaning, and anything else waits for a bump.
const JSONSchema = 1

// Document is what `--json` emits.
type Document struct {
	Schema   int       `json:"schema"`
	Version  string    `json:"version"`
	Summary  Summary   `json:"summary"`
	Sections []Section `json:"sections"`
}

// WriteJSON emits the report for a machine.
//
// Indented rather than compact: the consumer is as likely to be a person
// reading a CI log as a program, and the whole document is a few kilobytes.
func WriteJSON(w io.Writer, r Report, version string) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(Document{
		Schema:   JSONSchema,
		Version:  version,
		Summary:  r.Summary,
		Sections: r.Sections,
	})
}
