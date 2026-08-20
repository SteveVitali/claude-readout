package main

import (
	"os/exec"
	"strings"
	"testing"
)

// No runtime network access in the shipped binary. Ever (§4, §5.1, §14). The
// README makes this promise to users, so it is enforced rather than asserted.
//
// Two rules, because they catch different mistakes:
//
//   - None of this program's own packages may import anything network-capable.
//     That is the rule an accidental "just fetch the latest version" would
//     break.
//   - No package anywhere in the graph may be a network *client*. `net`
//     itself does appear transitively — spf13/pflag offers IP-address flag
//     types, and cobra's help rendering pulls in text/template, which imports
//     net/url for path handling. Neither performs I/O, and both come from a
//     dependency the design explicitly allows. A transport would be a
//     different matter.
func TestNoNetworkAccess(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not available")
	}
	out, err := exec.Command("go", "list", "-deps", "-f",
		"{{.ImportPath}}\t{{join .Imports \" \"}}", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}

	clients := []string{"net/http", "net/rpc", "net/smtp", "crypto/tls", "net/http/httputil"}
	networkCapable := append([]string{"net", "net/url", "net/netip"}, clients...)

	const ourPrefix = "github.com/SteveVitali/claude-readout/"
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pkg, imports, _ := strings.Cut(line, "\t")

		for _, client := range clients {
			if pkg == client {
				t.Errorf("%s is linked into the binary; the shipped binary makes no network calls", pkg)
			}
		}
		if !strings.HasPrefix(pkg, ourPrefix) {
			continue
		}
		for _, imp := range strings.Fields(imports) {
			for _, banned := range networkCapable {
				if imp == banned {
					t.Errorf("%s imports %s; no package of ours may touch the network", pkg, imp)
				}
			}
		}
	}
}
