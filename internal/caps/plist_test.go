package caps

import (
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// The property-list reader. It exists because macOS keeps F1's evidence in one
// and a fork costs more than the whole render budget (§5.1), which means this
// program parses a format it does not own — so the tests are about surviving
// files it did not write as much as about reading the one it did.

// The two forms of the same document must decode identically. That is the
// whole claim the binary reader makes.
func TestBinaryAndXMLPlistAgree(t *testing.T) {
	xmlData, err := os.ReadFile(filepath.Join("testdata", "f1", "com.googlecode.iterm2.plist"))
	if err != nil {
		t.Fatal(err)
	}
	binData, err := os.ReadFile(filepath.Join("testdata", "f1", "com.googlecode.iterm2.binary.plist"))
	if err != nil {
		t.Fatal(err)
	}

	fromXML, err := parsePlist(xmlData)
	if err != nil {
		t.Fatalf("XML: %v", err)
	}
	fromBinary, err := parsePlist(binData)
	if err != nil {
		t.Fatalf("binary: %v", err)
	}
	if !reflect.DeepEqual(fromXML, fromBinary) {
		t.Errorf("the two encodings of one document decoded differently\n xml: %#v\n bin: %#v",
			fromXML, fromBinary)
	}

	// And the value that matters is the one F1 turns on.
	prefs, ok := plistDict(fromBinary)
	if !ok {
		t.Fatal("the document is not a dictionary")
	}
	list, ok := prefs[itermBookmarks].([]plistValue)
	if !ok || len(list) != 2 {
		t.Fatalf("New Bookmarks = %#v, want two profiles", prefs[itermBookmarks])
	}
	profile, _ := plistDict(list[0])
	c, ok := itermColor(profile["Background Color (Dark)"])
	if !ok || c.R != 0x15 || c.G != 0x19 || c.B != 0x1f {
		t.Errorf("Background Color (Dark) = %v, %v; want #15191f", c, ok)
	}
}

// A malformed property list is a file some other program wrote, or truncated,
// or corrupted on disk. Every one of these must be an error rather than a
// panic, an allocation the size of the disk, or a loop.
func TestPlistRejectsMalformedInput(t *testing.T) {
	good, err := os.ReadFile(filepath.Join("testdata", "f1", "com.googlecode.iterm2.binary.plist"))
	if err != nil {
		t.Fatal(err)
	}

	cases := [][]byte{
		nil,
		[]byte("bplist00"),
		[]byte("bplist00" + string(make([]byte, 32))),
		[]byte("<plist><dict><key>a</key></dict></plist>"),
		[]byte("<plist><frobnicator/></plist>"),
		[]byte("not a plist at all"),
	}
	// Every truncation of a real file.
	for cut := 1; cut < len(good); cut += 7 {
		cases = append(cases, good[:cut])
	}
	// And a real file with single bytes corrupted, which is what catches an
	// unchecked offset or count.
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 500; i++ {
		bad := append([]byte(nil), good...)
		bad[r.Intn(len(bad))] = byte(r.Intn(256))
		cases = append(cases, bad)
	}

	for i, data := range cases {
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Fatalf("case %d panicked: %v", i, p)
				}
			}()
			// The result is not asserted: a corrupted file may still decode to
			// something. What must never happen is a panic or a hang.
			_, _ = parsePlist(data)
		}()
	}
}

// A dictionary whose values point back at it would loop forever without a
// depth limit. The format permits the reference; nothing stops a file from
// containing one.
func TestPlistDepthLimit(t *testing.T) {
	// An array whose single element is itself: object 0 is the array, and its
	// one reference is object 0.
	body := []byte("bplist00")
	body = append(body, 0xa1, 0x00) // array, count 1, ref to object 0
	offsetTable := len(body)
	body = append(body, 0x08) // object 0 lives at offset 8
	trailer := make([]byte, 32)
	trailer[6] = 1 // offset int size
	trailer[7] = 1 // object ref size
	trailer[15] = 1
	trailer[23] = 0
	trailer[31] = byte(offsetTable)
	body = append(body, trailer...)

	if _, err := parsePlist(body); err == nil {
		t.Error("a self-referential array decoded without complaint")
	}
}

// The object type that a fixture written for one program will not have but a
// real preferences file does.
//
// This was found by live verification, not by a unit test: every test here
// passed while the machine's own .GlobalPreferences.plist failed to parse on a
// sixteen-byte integer, which took AppleInterfaceStyle down with it and
// revived F1 on the real terminal. The fixture is a property list produced by
// macOS's own plutil, containing one of every object type an ordinary
// preferences file carries.
func TestPlistReadsEveryOrdinaryObjectType(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "f1", "GlobalPreferences-wide-int.plist"))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[byte]bool{}
	for _, b := range data[8 : len(data)-32] {
		seen[b>>4] = true
	}
	if !seen[0x1] {
		t.Fatal("fixture no longer contains an integer object")
	}

	v, err := parsePlist(data)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	d, ok := plistDict(v)
	if !ok {
		t.Fatal("not a dictionary")
	}
	// The key the whole gate depends on has to survive the objects around it.
	if style, _ := d["AppleInterfaceStyle"].(string); style != "Dark" {
		t.Errorf("AppleInterfaceStyle = %#v, want \"Dark\"", d["AppleInterfaceStyle"])
	}
	if n, ok := d["SomeHugeCounter"].(int64); !ok {
		t.Errorf("SomeHugeCounter = %#v, want an integer (this is the 16-byte form)", d["SomeHugeCounter"])
	} else {
		t.Logf("16-byte integer decoded as %d", n)
	}
	if f, _ := plistFloat(d["Scale"]); f != 1.5 {
		t.Errorf("Scale = %#v, want 1.5", d["Scale"])
	}
	if enabled, _ := d["Enabled"].(bool); !enabled {
		t.Errorf("Enabled = %#v, want true", d["Enabled"])
	}
	if _, ok := d["ALookupTable"].(string); !ok {
		t.Errorf("ALookupTable = %#v, want the data object as bytes", d["ALookupTable"])
	}
	if langs, ok := d["AppleLanguages"].([]plistValue); !ok || len(langs) != 1 {
		t.Errorf("AppleLanguages = %#v, want a one-element array", d["AppleLanguages"])
	}
}
