package caps

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
)

// A property-list reader, because F1 lives in one.
//
// macOS preferences are binary property lists. The obvious way to read one is
// to shell out to `plutil` or `defaults`, and the reference implementation's
// Python did the equivalent — but this is the capability layer of a program
// whose entire budget is 10 ms per render (§5.1), and a fork costs a
// millisecond before it has done anything. So the format is parsed directly.
// It is a small, stable, fully-documented format, and this reads the six
// object types a preferences file actually contains. Measured on the real
// 15 KB iTerm2 preferences file this costs 140 us — 1.4% of a render's whole
// budget, against roughly 10 ms for a `plutil` fork.
//
// XML property lists are read too: the fixtures are XML so that the regression
// test for F1 is a file a reviewer can read.

// plistValue is the decoded form: map[string]plistValue, []plistValue, string,
// float64, int64 or bool. It is deliberately not a struct — a preferences file
// is other people's data and the only sane contract is "whatever is there".
type plistValue any

func parsePlist(data []byte) (plistValue, error) {
	if bytes.HasPrefix(data, []byte("bplist00")) {
		return parseBinaryPlist(data)
	}
	return parseXMLPlist(data)
}

// plistDict and plistFloat are the accessors the callers use. Anything missing
// or of the wrong shape is a miss, never a panic: this is exactly the code that
// runs against a file some other program wrote.
func plistDict(v plistValue) (map[string]plistValue, bool) {
	m, ok := v.(map[string]plistValue)
	return m, ok
}

func plistFloat(v plistValue) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	}
	return 0, false
}

// ---------------------------------------------------------------- XML

type xmlPlist struct {
	Value xmlValue `xml:",any"`
}

type xmlValue struct {
	XMLName  xml.Name
	Chardata string     `xml:",chardata"`
	Values   []xmlValue `xml:",any"`
}

func parseXMLPlist(data []byte) (plistValue, error) {
	var doc xmlPlist
	if err := xml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return xmlToValue(doc.Value)
}

func xmlToValue(v xmlValue) (plistValue, error) {
	switch v.XMLName.Local {
	case "dict":
		m := map[string]plistValue{}
		// <dict> is a flat alternating sequence of <key> and value elements.
		for i := 0; i+1 < len(v.Values); i += 2 {
			if v.Values[i].XMLName.Local != "key" {
				return nil, errors.New("plist: dict entry is not a key")
			}
			val, err := xmlToValue(v.Values[i+1])
			if err != nil {
				return nil, err
			}
			m[v.Values[i].Chardata] = val
		}
		return m, nil
	case "array":
		a := make([]plistValue, 0, len(v.Values))
		for _, child := range v.Values {
			val, err := xmlToValue(child)
			if err != nil {
				return nil, err
			}
			a = append(a, val)
		}
		return a, nil
	case "string", "data", "date":
		return v.Chardata, nil
	case "real":
		f, err := strconv.ParseFloat(strings.TrimSpace(v.Chardata), 64)
		return f, err
	case "integer":
		n, err := strconv.ParseInt(strings.TrimSpace(v.Chardata), 10, 64)
		return n, err
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return nil, errors.New("plist: unknown element <" + v.XMLName.Local + ">")
}

// ---------------------------------------------------------------- binary

// parseBinaryPlist decodes a bplist00 document.
//
// Layout: an 8-byte header, the objects, an offset table, and a 32-byte
// trailer that says how to read the other two. Objects are addressed by index
// into the offset table, which is what makes the format compact and what makes
// a malformed one able to point anywhere — so every index is bounds-checked
// and cycles are cut off by a depth limit.
func parseBinaryPlist(data []byte) (plistValue, error) {
	if len(data) < 8+32 {
		return nil, errors.New("plist: too short to be a binary plist")
	}
	trailer := data[len(data)-32:]
	offsetSize := int(trailer[6])
	refSize := int(trailer[7])
	count := int(binary.BigEndian.Uint64(trailer[8:16]))
	top := int(binary.BigEndian.Uint64(trailer[16:24]))
	tableStart := int(binary.BigEndian.Uint64(trailer[24:32]))

	if offsetSize < 1 || offsetSize > 8 || refSize < 1 || refSize > 8 {
		return nil, errors.New("plist: implausible integer widths in trailer")
	}
	// Every object needs at least one byte, so a file cannot contain more
	// objects than it has bytes. Without this bound a corrupted trailer can
	// claim 2^62 objects, and the allocation below is what fails rather than
	// the parse.
	if count < 0 || count > len(data) || top < 0 || top >= count || tableStart < 8 {
		return nil, errors.New("plist: trailer does not describe this file")
	}
	if tableStart+count*offsetSize > len(data)-32 {
		return nil, errors.New("plist: offset table runs past the end")
	}

	offsets := make([]int, count)
	for i := range offsets {
		off := int(readUint(data[tableStart+i*offsetSize:][:offsetSize]))
		if off < 8 || off >= tableStart {
			return nil, errors.New("plist: object offset out of range")
		}
		offsets[i] = off
	}
	p := &binaryPlist{data: data, offsets: offsets, refSize: refSize}
	return p.object(top, 0)
}

type binaryPlist struct {
	data    []byte
	offsets []int
	refSize int
}

// maxDepth bounds recursion. A preferences file is a handful of levels deep; a
// file crafted to be a thousand is not one this program needs to read.
const maxPlistDepth = 32

func (p *binaryPlist) object(index, depth int) (plistValue, error) {
	if depth > maxPlistDepth {
		return nil, errors.New("plist: nested too deeply")
	}
	if index < 0 || index >= len(p.offsets) {
		return nil, errors.New("plist: object reference out of range")
	}
	b := p.data[p.offsets[index]:]
	if len(b) == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	marker := b[0]
	high, low := marker>>4, int(marker&0x0f)
	body := b[1:]

	switch high {
	case 0x0:
		switch low {
		case 0x08:
			return false, nil
		case 0x09:
			return true, nil
		case 0x00:
			return nil, nil
		}
		return nil, errors.New("plist: unknown simple value")
	case 0x1: // integer: 2^low bytes, big-endian
		n := 1 << low
		if n > len(body) || n > 16 {
			return nil, io.ErrUnexpectedEOF
		}
		if n == 16 {
			// The format's widest integer. Apple writes it for values that do
			// not fit in eight signed bytes, and it turns up in ordinary
			// preferences files — .GlobalPreferences.plist on this machine has
			// one, which is how it was found: every unit test passed and the
			// real file still would not parse, taking AppleInterfaceStyle with
			// it and reviving F1 on the actual terminal.
			//
			// The low eight bytes are the value for anything this program
			// looks at; nothing here reads a number that large, and losing the
			// high half of one is better than failing the whole document over
			// a key we were not asked about.
			return int64(readUint(body[8:16])), nil
		}
		return int64(readUint(body[:n])), nil
	case 0x2: // real: 4 or 8 bytes, IEEE 754 big-endian
		n := 1 << low
		if n > len(body) {
			return nil, io.ErrUnexpectedEOF
		}
		switch n {
		case 4:
			return float64(math.Float32frombits(binary.BigEndian.Uint32(body))), nil
		case 8:
			return math.Float64frombits(binary.BigEndian.Uint64(body)), nil
		}
		return nil, errors.New("plist: real of unsupported width")
	case 0x3: // date: an 8-byte float, seconds since 2001. Kept as a number.
		if len(body) < 8 {
			return nil, io.ErrUnexpectedEOF
		}
		return math.Float64frombits(binary.BigEndian.Uint64(body)), nil
	case 0x4, 0x5, 0x6, 0xa, 0xd: // counted: data, ASCII, UTF-16, array, dict
		n, rest, err := p.count(low, body, depth)
		if err != nil {
			return nil, err
		}
		switch high {
		case 0x4: // data
			if n > len(rest) {
				return nil, io.ErrUnexpectedEOF
			}
			return string(rest[:n]), nil
		case 0x5: // ASCII string
			if n > len(rest) {
				return nil, io.ErrUnexpectedEOF
			}
			return string(rest[:n]), nil
		case 0x6: // UTF-16BE string, n is a count of code units
			if n*2 > len(rest) {
				return nil, io.ErrUnexpectedEOF
			}
			u := make([]uint16, n)
			for i := 0; i < n; i++ {
				u[i] = binary.BigEndian.Uint16(rest[i*2:])
			}
			return string(utf16.Decode(u)), nil
		case 0xa: // array
			refs, err := p.refs(rest, n)
			if err != nil {
				return nil, err
			}
			out := make([]plistValue, n)
			for i, r := range refs {
				v, err := p.object(r, depth+1)
				if err != nil {
					return nil, err
				}
				out[i] = v
			}
			return out, nil
		default: // dict: n key refs then n value refs
			refs, err := p.refs(rest, n*2)
			if err != nil {
				return nil, err
			}
			out := make(map[string]plistValue, n)
			for i := 0; i < n; i++ {
				k, err := p.object(refs[i], depth+1)
				if err != nil {
					return nil, err
				}
				key, ok := k.(string)
				if !ok {
					return nil, errors.New("plist: dictionary key is not a string")
				}
				v, err := p.object(refs[n+i], depth+1)
				if err != nil {
					return nil, err
				}
				out[key] = v
			}
			return out, nil
		}
	}
	return nil, errors.New("plist: unsupported object type")
}

// count reads a counted object's length: the low nibble, unless it is 0x0f, in
// which case an integer object follows inline.
func (p *binaryPlist) count(low int, body []byte, depth int) (int, []byte, error) {
	if low != 0x0f {
		return low, body, nil
	}
	if len(body) == 0 {
		return 0, nil, io.ErrUnexpectedEOF
	}
	if body[0]>>4 != 0x1 {
		return 0, nil, errors.New("plist: count marker is not an integer")
	}
	n := 1 << int(body[0]&0x0f)
	if n > 8 || 1+n > len(body) {
		return 0, nil, io.ErrUnexpectedEOF
	}
	size := int(readUint(body[1 : 1+n]))
	// Same bound as the object count, and for the same reason: a counted
	// object cannot be longer than the file that contains it.
	if size < 0 || size > len(p.data) {
		return 0, nil, errors.New("plist: count is larger than the file")
	}
	return size, body[1+n:], nil
}

func (p *binaryPlist) refs(b []byte, n int) ([]int, error) {
	if n < 0 || n > len(b) || n*p.refSize > len(b) {
		return nil, io.ErrUnexpectedEOF
	}
	out := make([]int, n)
	for i := 0; i < n; i++ {
		out[i] = int(readUint(b[i*p.refSize:][:p.refSize]))
	}
	return out, nil
}

func readUint(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}
