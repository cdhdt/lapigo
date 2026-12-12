package validate

import (
	"fmt"
	"strings"
)

// This file is spec §5.6's file-name rule for the Go toolchain: a per-entity
// file the generator names `<entity>.go` (the model and hooks packages) must
// be one the toolchain builds, on every platform, as an ordinary source file.
// Three families of names are not (issue #73, measured against go/build):
//
//   - a name ending in `_test` is a test file, which `go build` leaves out;
//   - a name ending in a GOOS or a GOARCH word (`_linux`, `_amd64`, or the
//     pair `_windows_arm64`) is a build constraint, so the file exists on one
//     platform only;
//   - a name beginning with `_` (or `.`, which the identifier grammar cannot
//     spell) is skipped outright.
//
// In each case the entity's declarations silently vanish from the build and
// the error comes from the packages that use them (`undefined: model.LoadTest`),
// far from the schema line that caused it. "Reject, never mangle" (spec §5.6):
// the entity is refused at its own name rather than the file being renamed,
// which would make the output path a function of a platform list that Go
// extends from release to release.

// knownGOOS and knownGOARCH are the platform words go/build reads as a file
// name's build constraint: its internal/syslist KnownOS and KnownArch, the
// lists "of past, present, and future known" values it keeps for exactly this
// purpose and promises never to shrink. They are copied here because the
// package that owns them is internal to the standard library and its
// exported counterpart (go/build's `Context.MatchFile`) answers for a whole
// file name, not for a word.
//
// The copy is linked to the toolchain by two tests, not by this comment:
// TestKnownPlatformWords_EqualTheToolchainsLists parses syslist.go from the
// GOROOT of the toolchain that built the test (verified to be it, see
// internal/testtoolchain) and requires equality in both directions, and
// TestGoToolchainFileIssue_AgreesWithGoBuild asks go/build itself, on a
// corpus of file names, whether each is built. A Go release that adds a
// platform word therefore fails the first until this list follows.
var (
	knownGOOS = []string{
		"aix", "android", "darwin", "dragonfly", "freebsd", "hurd", "illumos",
		"ios", "js", "linux", "nacl", "netbsd", "openbsd", "plan9", "solaris",
		"wasip1", "windows", "zos",
	}
	knownGOARCH = []string{
		"386", "amd64", "amd64p32", "arm", "armbe", "arm64", "arm64be",
		"loong64", "mips", "mipsle", "mips64", "mips64le", "mips64p32",
		"mips64p32le", "ppc", "ppc64", "ppc64le", "riscv", "riscv64", "s390",
		"s390x", "sparc", "sparc64", "wasm",
	}
)

var (
	knownGOOSSet   = stringSet(knownGOOS)
	knownGOARCHSet = stringSet(knownGOARCH)
)

// stringSet returns the members of words as a set. Only ever tested for
// membership, never ranged, so map iteration order cannot reach a diagnostic.
func stringSet(words []string) map[string]bool {
	m := make(map[string]bool, len(words))
	for _, w := range words {
		m[w] = true
	}
	return m
}

// toolchainFileIssue is why the Go toolchain does not build a file as an
// ordinary source file: what happens to it, and the rename that avoids it.
type toolchainFileIssue struct {
	// What completes "which the Go toolchain ", e.g. "ignores".
	effect string
	// Hint is the fix, as the diagnostic's hint line.
	hint string
}

// goToolchainFileIssue reports why a generated file called base (a base name,
// "load_test.go") is not built as an ordinary source file by `go build` on
// every platform, or nil when it is.
//
// It mirrors go/build's own order: a name beginning with `_` or `.` is
// skipped before anything else is read; then everything before the name's
// first underscore is ignored (so `windows_arm64.go` is constrained to arm64
// alone, not to windows and arm64: the first segment is the entity's own
// stem, not a platform word); then a final `test` segment makes a test file,
// and a final GOARCH, optionally preceded by a GOOS, or a final GOOS makes a
// constraint.
func goToolchainFileIssue(base string) *toolchainFileIssue {
	name := strings.TrimSuffix(base, ".go")
	if strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
		return &toolchainFileIssue{
			effect: "ignores",
			hint:   `rename it so its name does not begin with an underscore: the Go toolchain skips every file whose name begins with "_" (spec §5.6)`,
		}
	}
	i := strings.Index(name, "_")
	if i < 0 {
		return nil
	}
	words := strings.Split(name[i:], "_") // words[0] is "", the stem's remainder
	last := words[len(words)-1]
	if last == "test" {
		return &toolchainFileIssue{
			effect: "compiles only as a test file",
			hint:   "rename it so its name does not end in _test: the Go toolchain leaves a file ending in _test.go out of the build (spec §5.6)",
		}
	}
	const platformHint = "rename it so its name does not end in a GOOS or GOARCH name: " +
		"the Go toolchain reads such a suffix as a build constraint and leaves the file out of every other build (spec §5.6)"
	if knownGOARCHSet[last] {
		if n := len(words); n >= 3 && knownGOOSSet[words[n-2]] {
			return &toolchainFileIssue{
				effect: fmt.Sprintf("builds only for GOOS %q and GOARCH %q", words[n-2], last),
				hint:   platformHint,
			}
		}
		return &toolchainFileIssue{effect: fmt.Sprintf("builds only for GOARCH %q", last), hint: platformHint}
	}
	if knownGOOSSet[last] {
		return &toolchainFileIssue{effect: fmt.Sprintf("builds only for GOOS %q", last), hint: platformHint}
	}
	return nil
}
