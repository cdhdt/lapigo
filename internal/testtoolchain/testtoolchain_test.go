package testtoolchain

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// tree makes a directory that looks enough like a Go root for resolve: a
// VERSION file whose first line is version, followed by the build-time line the
// real file carries. A tree with no VERSION file is made with version "".
func tree(t *testing.T, version string) string {
	t.Helper()
	root := t.TempDir()
	if version != "" {
		if err := os.WriteFile(filepath.Join(root, "VERSION"), []byte(version+"\ntime 2026-11-02T20:36:21Z\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func goEnvReturns(root string) func() (string, error) {
	return func() (string, error) { return root, nil }
}

func goEnvMustNotRun(t *testing.T) func() (string, error) {
	return func() (string, error) {
		t.Error("go env GOROOT was run although the toolchain's own root was usable")
		return "", errors.New("must not run")
	}
}

// TestResolve pins how the root of the toolchain that built a test binary is
// found, and above all that the root found is verified to be that toolchain:
// runtime.GOROOT() answers from the GOROOT environment variable before the
// root linked in at build time, and answers "" for a binary built with
// -trimpath, so the bare answer is not evidence of anything (issue #99).
func TestResolve(t *testing.T) {
	good := tree(t, "go1.26.11")
	other := tree(t, "go1.27.4")
	bare := tree(t, "")

	cases := []struct {
		name      string
		version   string // runtime.Version() of the test binary; "go1.26.11" when empty
		buildRoot string
		goEnv     func() (string, error)
		want      string
		wantErr   string
	}{
		{
			name:      "the root the binary was built with is the toolchain: go env is not consulted",
			buildRoot: good,
			goEnv:     goEnvMustNotRun(t),
			want:      good,
		},
		{
			name:      "a root of another release is refused, and go env is not asked to second-guess it",
			buildRoot: other,
			goEnv:     goEnvMustNotRun(t),
			wantErr:   fmt.Sprintf("the toolchain at %q is go1.27.4, not go1.26.11 which built this test binary (GOROOT set to another tree?)", other),
		},
		{
			name:      "a root with no VERSION file is refused",
			buildRoot: bare,
			goEnv:     goEnvMustNotRun(t),
			wantErr:   fmt.Sprintf("the toolchain at %q has no VERSION file, so it cannot be told to be go1.26.11 which built this test binary", bare),
		},
		{
			name:      "an empty root (-trimpath) falls back to go env GOROOT, which is verified the same way",
			buildRoot: "",
			goEnv:     goEnvReturns(good),
			want:      good,
		},
		{
			name:      "an empty root and a go env of another release is refused",
			buildRoot: "",
			goEnv:     goEnvReturns(other),
			wantErr:   fmt.Sprintf("the toolchain at %q is go1.27.4, not go1.26.11 which built this test binary (GOROOT set to another tree?)", other),
		},
		{
			name:      "an empty root and a go env that fails is refused with its error",
			buildRoot: "",
			goEnv:     func() (string, error) { return "", errors.New(`exec: "go": executable file not found in $PATH`) },
			wantErr:   `build.Default.GOROOT is empty (a binary built with -trimpath records no GOROOT) and "go env GOROOT" failed: exec: "go": executable file not found in $PATH`,
		},
		{
			name:      "an empty root and a go env that answers nothing is refused",
			buildRoot: "",
			goEnv:     goEnvReturns(""),
			wantErr:   `build.Default.GOROOT is empty (a binary built with -trimpath records no GOROOT) and "go env GOROOT" answered nothing`,
		},
		{
			// GOEXPERIMENT=jsonv2 go test: the linker appends "-X:jsonv2" to
			// runtime.Version(), which VERSION never carries.
			name:      "a binary built with a GOEXPERIMENT is the toolchain whose release is its version without the suffix",
			version:   "go1.26.11-X:jsonv2",
			buildRoot: good,
			goEnv:     goEnvMustNotRun(t),
			want:      good,
		},
		{
			// The linker's separator is a space when the release already holds
			// a hyphen (go.dev/issue/75953).
			name:      "the suffix after a space is cut as well",
			version:   "go1.26.11 X:jsonv2,nogreenteagc",
			buildRoot: good,
			goEnv:     goEnvMustNotRun(t),
			want:      good,
		},
		{
			name:      "a GOEXPERIMENT does not excuse a root of another release, and the error names the release only",
			version:   "go1.26.11-X:jsonv2",
			buildRoot: other,
			goEnv:     goEnvMustNotRun(t),
			wantErr:   fmt.Sprintf("the toolchain at %q is go1.27.4, not go1.26.11 which built this test binary (GOROOT set to another tree?)", other),
		},
		{
			name:      "a suffixed binary with an empty root finds the toolchain through go env",
			version:   "go1.26.11-X:jsonv2",
			buildRoot: "",
			goEnv:     goEnvReturns(good),
			want:      good,
		},
		{
			name:      "a root with no VERSION file is refused with the release of a suffixed binary",
			version:   "go1.26.11-X:jsonv2",
			buildRoot: bare,
			goEnv:     goEnvMustNotRun(t),
			wantErr:   fmt.Sprintf("the toolchain at %q has no VERSION file, so it cannot be told to be go1.26.11 which built this test binary", bare),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			version := c.version
			if version == "" {
				version = "go1.26.11"
			}
			got, err := resolve(c.buildRoot, version, c.goEnv)
			if c.wantErr != "" {
				if err == nil {
					t.Fatalf("resolve = %q, want the error %q", got, c.wantErr)
				}
				if err.Error() != c.wantErr {
					t.Errorf("error =\n%q\nwant:\n%q", err.Error(), c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolve: %v", err)
			}
			if got != c.want {
				t.Errorf("resolve = %q, want %q", got, c.want)
			}
		})
	}
}

// TestVersionLine pins the one parse the check rests on: the first line of
// VERSION, without its newline, and nothing of the "time" line after it.
func TestVersionLine(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"go1.26.11\ntime 2026-11-02T20:36:21Z\n", "go1.26.11"},
		{"go1.27.4", "go1.27.4"},
		{"go1.26.11\r\ntime x\r\n", "go1.26.11"},
		{"", ""},
	} {
		if got := versionLine([]byte(c.in)); got != c.want {
			t.Errorf("versionLine(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestRelease pins how the release is read out of runtime.Version(): the
// linker appends the non-default GOEXPERIMENTs to it, with a hyphen, or with a
// space when the release already holds a hyphen (cmd/link/internal/ld/main.go),
// and nothing else is cut.
func TestRelease(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"go1.26.11", "go1.26.11"},
		{"go1.26.11-X:jsonv2", "go1.26.11"},
		{"go1.26.11-X:jsonv2,nogreenteagc", "go1.26.11"},
		{"go1.27rc1", "go1.27rc1"},
		{"go1.27-devel_abc123 X:jsonv2", "go1.27-devel_abc123"},
		{"go1.27-devel_abc123", "go1.27-devel_abc123"},
		{"devel go1.27-abc123 Mon Dec 1 10:00:00 2026 +0000", "devel go1.27-abc123 Mon Dec 1 10:00:00 2026 +0000"},
		{"", ""},
	} {
		if got := release(c.in); got != c.want {
			t.Errorf("release(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestGo_AnswersForTheToolchainLinkedIntoThisBinary asks the go command Go
// returns what release it is, and requires the answer to be the release this
// test binary was compiled by. That is the property the helper exists for, and
// it is read from the binary itself, not recomputed from the path.
func TestGo_AnswersForTheToolchainLinkedIntoThisBinary(t *testing.T) {
	goCmd, err := Go()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(goCmd, "env", "GOVERSION")
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s env GOVERSION: %v", goCmd, err)
	}
	if got, want := strings.TrimSpace(string(out)), release(runtime.Version()); got != want {
		t.Errorf("%s env GOVERSION = %q, want %q (the release that compiled this test)", goCmd, got, want)
	}
}

// TestProbe is not a test of its own: the subprocess test below runs it from a
// test binary it builds with other flags, and it reports what Root answers.
func TestProbe(t *testing.T) {
	if os.Getenv("LAPIGO_TESTTOOLCHAIN_PROBE") == "" {
		t.Skip("run by TestRoot_InBinariesBuiltAndRunDifferently")
	}
	if os.Getenv("LAPIGO_TESTTOOLCHAIN_PROBE") == "version" {
		fmt.Printf("PROBE version: %s\n", runtime.Version())
	}
	root, err := Root()
	if err != nil {
		fmt.Printf("PROBE error: %v\n", err)
		return
	}
	fmt.Printf("PROBE root: %s\n", root)
	goCmd, err := Go()
	if err != nil {
		fmt.Printf("PROBE go error: %v\n", err)
		return
	}
	fmt.Printf("PROBE go: %s\n", goCmd)
}

// TestRoot_InBinariesBuiltAndRunDifferently builds this package's test binary
// the two ways that make runtime.GOROOT() unreliable, runs it, and reads what
// Root says: with -trimpath, which records no GOROOT (Root must find the
// toolchain through go env), and with $GOROOT naming another tree (Root must
// refuse it). A Root that returned build.Default.GOROOT as it was fails both.
func TestRoot_InBinariesBuiltAndRunDifferently(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping under -short: it compiles a test binary")
	}
	goCmd, err := Go()
	if err != nil {
		t.Fatal(err)
	}
	root, err := Root()
	if err != nil {
		t.Fatal(err)
	}

	compile := func(t *testing.T, env []string, flags ...string) string {
		t.Helper()
		bin := filepath.Join(t.TempDir(), "probe.test")
		args := append([]string{"test", "-c", "-o", bin}, flags...)
		cmd := exec.Command(goCmd, append(args, ".")...)
		cmd.Env = append(append(os.Environ(), "GOTOOLCHAIN=local", "GOFLAGS="), env...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, out)
		}
		return bin
	}
	probe := func(t *testing.T, bin string, pathFirst string, env ...string) []string {
		t.Helper()
		cmd := exec.Command(bin, "-test.run=^TestProbe$", "-test.count=1")
		// The toolchain's bin first on PATH, as `go test` arranges for a test.
		// The environment is built, not inherited: a developer's shell may
		// export a GOROOT, which only the case that wants one should set.
		cmd.Env = []string{
			"LAPIGO_TESTTOOLCHAIN_PROBE=1",
			"GOTOOLCHAIN=local",
			"PATH=" + filepath.Dir(goCmd) + string(os.PathListSeparator) + os.Getenv("PATH"),
		}
		if pathFirst != "" {
			cmd.Env[2] = "PATH=" + pathFirst + string(os.PathListSeparator) + cmd.Env[2][len("PATH="):]
		}
		cmd.Env = append(cmd.Env, env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", bin, err, out)
		}
		var lines []string
		for _, l := range strings.Split(string(out), "\n") {
			if strings.HasPrefix(l, "PROBE ") {
				lines = append(lines, l)
			}
		}
		if len(lines) == 0 {
			t.Fatalf("no PROBE line in:\n%s", out)
		}
		return lines
	}

	t.Run("trimpath", func(t *testing.T) {
		got := probe(t, compile(t, nil, "-trimpath"), "")
		want := []string{"PROBE root: " + root, "PROBE go: " + filepath.Join(root, "bin", "go")}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("probe = %q, want %q", got, want)
		}
	})
	t.Run("a go of another release first on PATH", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("the shim is a shell script")
		}
		shims := t.TempDir()
		if err := os.WriteFile(filepath.Join(shims, "go"), []byte("#!/bin/sh\necho go version go0.0.1 shim/none\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		got := probe(t, compile(t, nil), shims)
		want := []string{"PROBE root: " + root, "PROBE go: " + filepath.Join(root, "bin", "go")}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("probe = %q, want %q", got, want)
		}
	})
	t.Run("a GOEXPERIMENT suffixes the version of the binary", func(t *testing.T) {
		// A test binary built with a non-default experiment reports
		// "go1.26.11-X:jsonv2" for itself while the toolchain's VERSION file
		// says "go1.26.11": the toolchain that built it must still be
		// recognised as that toolchain. Which setting of jsonv2 is the
		// non-default one depends on the release (off in Go 1.26, on in Go
		// 1.27), so both are built and the one the linker suffixes is the case.
		suffixed := 0
		for _, setting := range []string{"jsonv2", "nojsonv2"} {
			got := probe(t, compile(t, []string{"GOEXPERIMENT=" + setting}), "", "LAPIGO_TESTTOOLCHAIN_PROBE=version")
			if len(got) == 0 || !strings.HasPrefix(got[0], "PROBE version: ") {
				t.Fatalf("GOEXPERIMENT=%s: no version line in %q", setting, got)
			}
			if strings.Contains(got[0], "X:") {
				suffixed++
			}
			want := []string{"PROBE root: " + root, "PROBE go: " + filepath.Join(root, "bin", "go")}
			if !reflect.DeepEqual(got[1:], want) {
				t.Errorf("GOEXPERIMENT=%s (%s): probe = %q, want %q", setting, got[0], got[1:], want)
			}
		}
		if suffixed != 1 {
			t.Fatalf("%d of the two binaries reported a GOEXPERIMENT suffix, want exactly 1: this case guards nothing otherwise", suffixed)
		}
	})
	t.Run("GOROOT names another tree", func(t *testing.T) {
		other := tree(t, "go0.0.1")
		got := probe(t, compile(t, nil), "", "GOROOT="+other)
		want := []string{fmt.Sprintf("PROBE error: the toolchain at %q is go0.0.1, not %s which built this test binary (GOROOT set to another tree?)", other, release(runtime.Version()))}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("probe = %q, want %q", got, want)
		}
	})
}
