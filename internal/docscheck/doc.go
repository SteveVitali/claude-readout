// Package docscheck has no code. It exists for the tests next to this file,
// which keep the documentation and the program telling the same story.
//
// Documentation rots differently from code: nothing fails when a README
// promises a flag that was renamed, or claims a font supports a tier it does
// not. So the claims that *can* be checked mechanically are — every command
// and flag the docs name against the real CLI, every relative link against the
// filesystem, the capability tables against the code they describe, and the
// configuration sample against the parser that has to read it.
//
// They are ordinary Go tests, next to the rest of the suite, so a doc claim
// breaks the build on the same run as a code change that invalidated it.
// The two things they cannot check — whether a sentence is true, and whether
// it is worth reading — are what review is for.
package docscheck
