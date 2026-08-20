package fileedit

import (
	"fmt"
	"strings"
)

// InsertTOMLKey puts `key = value` into `[table]`, preserving every other byte.
//
// Three cases, in the order they are checked: the key is already in the table
// and its value is replaced; the table exists and the key is inserted directly
// under its header; neither exists and both are appended.
//
// The value is written verbatim, so a caller writing a string writes it
// quoted. The result is not trusted: every caller puts it back through the
// real config loader before writing it (see doctor's verifyPin).
func InsertTOMLKey(src, table, key, value string) (string, error) {
	header := "[" + table + "]"
	lines := strings.Split(src, "\n")

	inTable := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			// A new table header ends the previous table. Anything starting
			// with "[" that is not our header is one, including "[[segment]]".
			inTable = trimmed == header
			continue
		}
		if !inTable {
			continue
		}
		if name, _, ok := strings.Cut(trimmed, "="); ok && strings.TrimSpace(name) == key {
			lines[i] = fmt.Sprintf("%s = %s", key, value)
			return strings.Join(lines, "\n"), nil
		}
	}

	for i, line := range lines {
		if strings.TrimSpace(line) == header {
			rest := append([]string{fmt.Sprintf("%s = %s", key, value)}, lines[i+1:]...)
			return strings.Join(append(lines[:i+1:i+1], rest...), "\n"), nil
		}
	}

	out := strings.TrimRight(src, "\n")
	if out != "" {
		out += "\n\n"
	}
	return out + fmt.Sprintf("%s\n%s = %s\n", header, key, value), nil
}
