// Package e2e drives the shipped binary through one whole install lifecycle.
//
// Every other suite in this repository tests a stage: internal/render exercises
// the pipeline through a harness that injects stubbed git and renewal readers,
// internal/setup drives `init` through an injected setup.Deps, internal/caps
// measures fixture fonts rather than the machine's. That is what makes those
// tests fast and deterministic, and it is also what leaves one path uncovered —
// the composed one, where a real process reads a real settings.json, writes a
// real config, caches what it measured, and is then run again by the command
// string it just installed.
//
// The seams between commands only exist in that path. `init` measures the font
// and caches a tier; `render` reads that cache on a machine with no terminal
// attached and has to agree with it. `init` writes a settings.json command
// string; Claude Code — not this program — is what runs it, so the string has
// to be executable as written. Nothing but a subprocess can check either.
//
// These tests build the binary and run it in a temporary HOME. They are the
// slowest in the suite, and they are the only ones that would notice if two
// correct halves stopped fitting together.
package e2e
