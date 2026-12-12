// Package testtoolchain locates the Go toolchain that compiled the running
// test binary, for the tests that read that toolchain's sources or run its
// compiler (issue #99). It is imported by _test.go files only: nothing the
// generator ships depends on it.
//
// The toolchain a test must speak of is the one linked into its binary,
// because that is the go/build the test consults, the compiler it was built
// with, and the release whose wording and platform lists CI runs against. The
// `go` first on PATH is not necessarily that toolchain (`go test` puts its own
// first, but a binary run directly or under a shim does not), and neither is
// whatever build.Default.GOROOT says:
//
//   - runtime.GOROOT() reads the GOROOT environment variable before the root
//     recorded at link time, so a binary run with GOROOT set to another tree
//     reports that tree;
//   - a binary built with -trimpath records no root at all, so it reports ""
//     unless GOROOT is set.
//
// Root therefore does not trust a root it was handed: it requires the first
// line of $root/VERSION to equal runtime.Version(), the release that was
// compiled into the binary, and fails when it does not.
package testtoolchain

import (
	"bytes"
	"errors"
	"fmt"
	"go/build"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Root returns the root directory of the Go toolchain that built the running
// test binary, verified against runtime.Version(). It starts from
// build.Default.GOROOT and, when that is empty (a -trimpath build), asks the
// `go` on PATH for `go env GOROOT`; either way the root must be the release
// the binary was compiled by, or Root returns an error rather than a root that
// would make the test speak of another toolchain.
func Root() (string, error) {
	return resolve(build.Default.GOROOT, runtime.Version(), goEnvGOROOT)
}

// Go returns the path of the go command of the toolchain Root names. The file
// must exist and be an executable regular file.
func Go() (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	name := "go"
	if runtime.GOOS == "windows" {
		name = "go.exe"
	}
	bin := filepath.Join(root, "bin", name)
	info, err := os.Stat(bin)
	if err != nil {
		return "", fmt.Errorf("the go command of the toolchain at %q: %w", root, err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf("%q is not an executable regular file (mode %v)", bin, info.Mode())
	}
	return bin, nil
}

// resolve is Root with its three inputs given: the root the binary reports,
// the release compiled into it, and how to ask `go env GOROOT`.
func resolve(buildRoot, version string, goEnv func() (string, error)) (string, error) {
	root := buildRoot
	if root == "" {
		var err error
		root, err = goEnv()
		if err != nil {
			return "", fmt.Errorf(`build.Default.GOROOT is empty (a binary built with -trimpath records no GOROOT) and "go env GOROOT" failed: %w`, err)
		}
		if root == "" {
			return "", errors.New(`build.Default.GOROOT is empty (a binary built with -trimpath records no GOROOT) and "go env GOROOT" answered nothing`)
		}
	}
	data, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("the toolchain at %q has no VERSION file, so it cannot be told to be %s which built this test binary", root, version)
	}
	if err != nil {
		return "", fmt.Errorf("the toolchain at %q: %w", root, err)
	}
	if got := versionLine(data); got != version {
		return "", fmt.Errorf("the toolchain at %q is %s, not %s which built this test binary (GOROOT set to another tree?)", root, got, version)
	}
	return root, nil
}

// versionLine is the first line of a VERSION file ("go1.26.11"), the one
// runtime.Version() is compared to; the file's second line is a build time.
func versionLine(data []byte) string {
	line, _, _ := bytes.Cut(data, []byte("\n"))
	return strings.TrimSpace(string(line))
}

// goEnvGOROOT asks the `go` on PATH where its GOROOT is. GOTOOLCHAIN=local
// keeps it from switching to another release on the strength of a go.mod: the
// answer is checked against the compiled-in release anyway, and a switch would
// only turn that check into a confusing failure.
func goEnvGOROOT() (string, error) {
	cmd := exec.Command("go", "env", "GOROOT")
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
