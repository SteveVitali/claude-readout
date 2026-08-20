// Command claude-readout is a status line for Claude Code that renders
// correctly in the terminal it is actually running in.
package main

import "os"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}
