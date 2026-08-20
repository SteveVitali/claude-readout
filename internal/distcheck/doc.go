// Package distcheck has no code. It exists for the tests next to this file,
// which keep the four distribution artefacts — .goreleaser.yaml, install.sh,
// Formula/claude-readout.rb and the CI workflows — telling the same story.
//
// They are ordinary Go tests rather than shell so that they run on all three
// operating systems in CI, and without goreleaser installed. The checks that
// need a real build live in scripts/release-check.sh instead.
package distcheck
