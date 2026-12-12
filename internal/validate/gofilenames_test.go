package validate

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/source"
	"github.com/cdhdt/lapigo/internal/testtoolchain"
)

// TestGoToolchainFileIssue pins the exact wording of every kind of answer,
// and the two quirks of go/build's reading that a naive suffix match gets
// wrong: everything before a name's first underscore is ignored (so
// `windows_arm64` is constrained by its architecture alone) and a platform
// word that is the whole name, with no underscore, is just a name.
func TestGoToolchainFileIssue(t *testing.T) {
	const platformHint = "rename it so its name does not end in a GOOS or GOARCH name: " +
		"the Go toolchain reads such a suffix as a build constraint and leaves the file out of every other build (spec §5.6)"
	const testHint = "rename it so its name does not end in _test: the Go toolchain leaves a file ending in _test.go out of the build (spec §5.6)"
	const underscoreHint = `rename it so its name does not begin with an underscore: the Go toolchain skips every file whose name begins with "_" (spec §5.6)`

	tests := []struct {
		file string
		want *toolchainFileIssue
	}{
		{"article.go", nil},
		{"user_profile.go", nil},
		{"load_tests.go", nil},
		// Only a final word `test` makes a test file: a word that merely ends
		// in it (`contest`, `latest`) is an ordinary name (issue #102).
		{"speed_contest.go", nil},
		{"a_latest.go", nil},
		{"test.go", nil},
		{"linux.go", nil},
		{"amd64.go", nil},
		{"linux_box.go", nil},
		{"unix_box_unix.go", nil},
		{"trailing_.go", nil},
		{"load_test.go", &toolchainFileIssue{"compiles only as a test file", testHint}},
		{"a_b_test.go", &toolchainFileIssue{"compiles only as a test file", testHint}},
		{"event_linux.go", &toolchainFileIssue{`builds only for GOOS "linux"`, platformHint}},
		{"job_amd64.go", &toolchainFileIssue{`builds only for GOARCH "amd64"`, platformHint}},
		{"report_windows_arm64.go", &toolchainFileIssue{`builds only for GOOS "windows" and GOARCH "arm64"`, platformHint}},
		// The first segment is the stem, not a platform word.
		{"windows_arm64.go", &toolchainFileIssue{`builds only for GOARCH "arm64"`, platformHint}},
		{"linux_windows.go", &toolchainFileIssue{`builds only for GOOS "windows"`, platformHint}},
		// A GOARCH after a name that is not a GOOS constrains the GOARCH alone.
		{"a_box_amd64.go", &toolchainFileIssue{`builds only for GOARCH "amd64"`, platformHint}},
		{"_hidden.go", &toolchainFileIssue{"ignores", underscoreHint}},
		{"_x_test.go", &toolchainFileIssue{"ignores", underscoreHint}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			got := goToolchainFileIssue(tt.file)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("goToolchainFileIssue(%q) = %+v, want %+v", tt.file, got, tt.want)
			}
		})
	}
}

// TestValidateEntityFileNames_ThreeWayCaseCollisionKeepsFirstPrior is the
// "KeepsFirstPrior" regression (names_test.go) for file names: three entities
// whose files differ only in case must each name the first as the one they
// collide with, not the previous one. Hand-built: the identifier grammar and
// goName make `abc`, `aBc` and `abC` three different entities, and a
// fixture would pin the same thing, but only this test says why the second
// diagnostic's "prior" is not the first's culprit.
func TestValidateEntityFileNames_ThreeWayCaseCollisionKeepsFirstPrior(t *testing.T) {
	schema := entitySchema("aBc", "ABc")
	for i, name := range []string{"abC", "abc"} {
		extra := entitySchema(name, "X"+name).Entities[0]
		extra.NameSpan = source.Span{
			Start: source.Pos{Line: 5 + 3*i, Column: 3},
			End:   source.Pos{Line: 5 + 3*i, Column: 3 + len(name)},
		}
		schema.Entities = append(schema.Entities, extra)
	}

	var diags diag.Diagnostics
	validateEntityFileNames(schema, "lapigo.yaml", &diags)

	const hint = "rename one of them so their file names differ by more than case: " +
		"the Go toolchain refuses two files whose names differ only in case, on every filesystem (spec §5.6)"
	want := diag.Diagnostics{
		{
			Severity: diag.Error, File: "lapigo.yaml",
			Pos: source.Pos{Line: 5, Column: 3}, EndColumn: 6,
			Message: `entity "abC" is written to file "abC.go", which differs only in case from file "aBc.go" of entity "aBc" in the generated model package`,
			Hint:    hint,
		},
		{
			Severity: diag.Error, File: "lapigo.yaml",
			Pos: source.Pos{Line: 8, Column: 3}, EndColumn: 6,
			Message: `entity "abc" is written to file "abc.go", which differs only in case from file "aBc.go" of entity "aBc" in the generated model package`,
			Hint:    hint,
		},
	}
	if !reflect.DeepEqual(diags, want) {
		t.Errorf("diagnostics =\n%+v\nwant:\n%+v", diags, want)
	}
}

// TestKnownPlatformWords_EqualTheToolchainsLists is the link between this
// package's copy of the platform words and the toolchain's own: it reads
// internal/syslist/syslist.go from the root testtoolchain.Root names, takes the
// keys of its KnownOS and KnownArch maps, and requires equality with
// knownGOOS and knownGOARCH. In both directions: a word missing here is a file
// name the validator would let through, a word only here would reject a legal
// entity.
//
// That root is the toolchain linked into this test binary, verified to be it
// (its VERSION is runtime.Version() minus the GOEXPERIMENT suffix a build with
// experiments carries), which is also the go/build that
// TestGoToolchainFileIssue_AgreesWithGoBuild consults: the two tests therefore
// speak of one toolchain. Neither the `go` found on PATH nor a bare
// build.Default.GOROOT is that toolchain in every setup: a test binary run
// directly or under a shim has another `go` first, runtime.GOROOT() prefers
// $GOROOT to the root it was linked with, and it answers "" under -trimpath
// (issue #99).
//
// It reads the source because nothing exported carries the lists
// (`go tool dist list` has the supported pairs, not the "past and future
// known" words go/build matches file names against). If that file is not
// there, the test fails rather than skips: a guard that cannot run is not a
// guard.
func TestKnownPlatformWords_EqualTheToolchainsLists(t *testing.T) {
	root, err := testtoolchain.Root()
	if err != nil {
		t.Fatalf("the toolchain that built this test cannot be located: %v", err)
	}
	path := filepath.Join(root, "src", "internal", "syslist", "syslist.go")
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		t.Fatalf("the toolchain's own list of platform words is unreadable: %v", err)
	}

	got := map[string][]string{}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
				continue
			}
			name := vs.Names[0].Name
			if name != "KnownOS" && name != "KnownArch" {
				continue
			}
			lit, ok := vs.Values[0].(*ast.CompositeLit)
			if !ok {
				t.Fatalf("%s in %s is not a composite literal", name, path)
			}
			for _, elt := range lit.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					t.Fatalf("%s in %s holds a non key-value element", name, path)
				}
				key, err := strconv.Unquote(kv.Key.(*ast.BasicLit).Value)
				if err != nil {
					t.Fatalf("%s key %v: %v", name, kv.Key, err)
				}
				got[name] = append(got[name], key)
			}
		}
	}

	for _, c := range []struct {
		list string
		ours []string
	}{{"KnownOS", knownGOOS}, {"KnownArch", knownGOARCH}} {
		theirs := append([]string(nil), got[c.list]...)
		ours := append([]string(nil), c.ours...)
		sort.Strings(theirs)
		sort.Strings(ours)
		if len(theirs) == 0 {
			t.Fatalf("found no %s in %s", c.list, path)
		}
		if !reflect.DeepEqual(ours, theirs) {
			t.Errorf("the validator's platform words differ from the toolchain's %s:\n ours:   %q\n theirs: %q", c.list, ours, theirs)
		}
	}
}

// TestGoToolchainFileIssue_AgreesWithGoBuild asks go/build itself, on this
// toolchain, which of a corpus of file names it builds, and requires
// goToolchainFileIssue to say "an issue" for exactly the others. The corpus is
// every name of up to three `_`-joined words drawn from words that matter
// (platform words, test, a plain word, an empty word for a leading or a
// trailing underscore), so each branch of the function and each boundary
// between them is met by many names.
//
// A context with GOOS and GOARCH no platform has makes every platform-
// constrained file "excluded", and `_test.go` files land in TestGoFiles, so
// "built as an ordinary source file" is exactly membership of GoFiles.
func TestGoToolchainFileIssue_AgreesWithGoBuild(t *testing.T) {
	words := []string{"", "a", "test", "tests", "contest", "linux", "windows", "amd64", "arm64", "arm", "wasm", "unix", "js", "x86"}
	var names []string
	var gen func(parts []string)
	gen = func(parts []string) {
		if n := strings.Join(parts, "_"); n != "" {
			names = append(names, n)
		}
		if len(parts) == 3 {
			return
		}
		for _, w := range words {
			gen(append(parts[:len(parts):len(parts)], w))
		}
	}
	gen(nil)

	// Every name is an identifier-grammar one (letters, digits, underscores;
	// the grammar admits a leading underscore, so those are in).
	dir := t.TempDir()
	var files []string
	for _, n := range names {
		files = append(files, n+".go")
		if err := os.WriteFile(filepath.Join(dir, n+".go"), []byte("package p\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	ctxt := build.Default
	ctxt.GOOS, ctxt.GOARCH = "nowhere", "nowhere"
	ctxt.CgoEnabled = false
	pkg, err := ctxt.ImportDir(dir, 0)
	if err != nil {
		t.Fatalf("go/build could not read the corpus: %v", err)
	}
	built := map[string]bool{}
	for _, f := range pkg.GoFiles {
		built[f] = true
	}

	var disagree []string
	for _, f := range files {
		issue := goToolchainFileIssue(f) != nil
		if issue == built[f] {
			disagree = append(disagree, fmt.Sprintf("%s: go/build builds it = %v, goToolchainFileIssue reports an issue = %v", f, built[f], issue))
		}
	}
	if len(disagree) != 0 {
		t.Errorf("goToolchainFileIssue disagrees with go/build on %d of %d file names:\n%s",
			len(disagree), len(files), strings.Join(disagree[:min(len(disagree), 20)], "\n"))
	}
	if len(built) < 20 || len(built) == len(files) {
		t.Errorf("the corpus is not discriminating: go/build builds %d of %d names", len(built), len(files))
	}
}
