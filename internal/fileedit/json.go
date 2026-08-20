package fileedit

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrNotAnObject is a document this package will not edit: the files it edits
// are JSON objects, and anything else is a file whose shape nobody here
// understands well enough to splice.
var ErrNotAnObject = errors.New("not a JSON object")

// span is one top-level member of the object: where its key starts and where
// its value ends, as byte offsets into the source.
type span struct {
	key      string
	keyStart int
	valStart int
	valEnd   int
}

// JSONKey reports the raw text of a top-level key's value.
func JSONKey(src, key string) (string, bool, error) {
	spans, _, _, err := scanObject(src)
	if err != nil {
		return "", false, err
	}
	for _, s := range spans {
		if s.key == key {
			return src[s.valStart:s.valEnd], true, nil
		}
	}
	return "", false, nil
}

// SetJSONKey sets a top-level key to `value` (raw JSON text), preserving every
// other byte of the document.
//
// Claude Code's settings.json holds the user's hooks, their permissions and
// their model preference alongside the one key this program cares about. A
// round-trip through a Go map would sort those keys, restyle their indentation
// and drop anything the decoder was not told about — so the value is spliced
// in place instead, and everything else comes out exactly as it went in.
func SetJSONKey(src, key, value string) (string, error) {
	spans, openAt, closeAt, err := scanObject(src)
	if err != nil {
		return "", err
	}
	for _, s := range spans {
		if s.key == key {
			return src[:s.valStart] + value + src[s.valEnd:], nil
		}
	}

	// Not there: insert it as the first member, where a reader will see it.
	indent := indentOf(src, spans)
	member := fmt.Sprintf("%s%q: %s", indent, key, value)
	if len(spans) == 0 {
		return src[:openAt+1] + "\n" + member + "\n" + src[closeAt:], nil
	}
	return src[:openAt+1] + "\n" + member + "," + src[openAt+1:], nil
}

// DeleteJSONKey removes a top-level key, its value and the comma that joined
// it to its neighbours. It reports whether the key was there.
func DeleteJSONKey(src, key string) (string, bool, error) {
	spans, openAt, closeAt, err := scanObject(src)
	if err != nil {
		return "", false, err
	}
	for i, s := range spans {
		if s.key != key {
			continue
		}
		switch {
		case len(spans) == 1:
			// The last member. What is left is an empty object, and the only
			// honest rendering of one is "{}" — there is no interior
			// formatting left to preserve.
			return src[:openAt] + "{}" + src[closeAt+1:], true, nil
		case i == 0:
			// The first member: the comma to remove is the one after it.
			return src[:s.keyStart] + src[spans[1].keyStart:], true, nil
		default:
			// Any other: the comma to remove is the one before it, so the cut
			// starts at the end of the previous value.
			return src[:spans[i-1].valEnd] + src[s.valEnd:], true, nil
		}
	}
	return src, false, nil
}

// scanObject finds every top-level member of a JSON object, plus the offsets
// of the braces around them.
//
// It is a token walk rather than a hand-written parser: encoding/json decides
// what is valid, and the offsets come from the decoder's own position, so a
// string containing a brace or an escaped quote cannot confuse it.
func scanObject(src string) (spans []span, openAt, closeAt int, err error) {
	dec := json.NewDecoder(strings.NewReader(src))
	tok, err := dec.Token()
	if err != nil {
		return nil, 0, 0, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, 0, 0, ErrNotAnObject
	}
	openAt = int(dec.InputOffset()) - 1

	for dec.More() {
		before := int(dec.InputOffset())
		tok, err := dec.Token()
		if err != nil {
			return nil, 0, 0, err
		}
		name, ok := tok.(string)
		if !ok {
			return nil, 0, 0, ErrNotAnObject
		}
		keyEnd := int(dec.InputOffset())

		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, 0, 0, err
		}
		spans = append(spans, span{
			key:      name,
			keyStart: skipSeparators(src, before),
			valStart: valueStart(src, keyEnd),
			valEnd:   int(dec.InputOffset()),
		})
	}
	if _, err := dec.Token(); err != nil { // the closing brace
		return nil, 0, 0, err
	}
	closeAt = int(dec.InputOffset()) - 1
	return spans, openAt, closeAt, nil
}

// skipSeparators walks forward over the whitespace and the comma that sit
// between the previous member and this one, landing on the opening quote of
// the key.
func skipSeparators(src string, from int) int {
	for from < len(src) {
		switch src[from] {
		case ' ', '\t', '\r', '\n', ',':
			from++
		default:
			return from
		}
	}
	return from
}

// valueStart walks forward from the end of a key over the colon to the first
// byte of the value.
func valueStart(src string, from int) int {
	for from < len(src) && src[from] != ':' {
		from++
	}
	from++ // the colon
	for from < len(src) && (src[from] == ' ' || src[from] == '\t') {
		from++
	}
	return from
}

// indentOf is the indentation an inserted member should carry: whatever the
// document's existing members use, or two spaces for a document that has none
// to copy.
func indentOf(src string, spans []span) string {
	if len(spans) == 0 {
		return "  "
	}
	line := strings.LastIndexByte(src[:spans[0].keyStart], '\n')
	if line < 0 {
		return "  "
	}
	prefix := src[line+1 : spans[0].keyStart]
	if strings.TrimLeft(prefix, " \t") != "" {
		return "  "
	}
	return prefix
}
