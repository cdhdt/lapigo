package gen

import (
	"go/build"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestBuildBlame pins the helper TestRejectedNames_AreRealBuildFailures judges
// `go build` output with, because the helper is what keeps that test from
// depending on the Go release: it must name the identifiers and files an
// output blames whatever the wording around them is, and it must refuse an
// output that blames anything else. The outputs are literal samples (the Go
// 1.26 wording, then a reworded copy of each), so a regression of the helper
// fails here rather than only on a toolchain whose text differs.
func TestBuildBlame(t *testing.T) {
	cases := []struct {
		name         string
		out          string
		names        []string
		blamed       []string
		unattributed []string
	}{
		{
			name: "compiler errors: redeclaration, secondary line with its tab",
			out: "# example.com/m/case0/internal/gen/model\n" +
				"case0/internal/gen/model/article_create_input.go:15:6: ArticleCreateInput redeclared in this block\n" +
				"\tcase0/internal/gen/model/article.go:30:6: other declaration of ArticleCreateInput\n",
			names:  []string{"ArticleCreateInput"},
			blamed: []string{"ArticleCreateInput"},
		},
		{
			name: "same errors, reworded: the blame is the same",
			out: "# example.com/m/case0/internal/gen/model\n" +
				"case0/internal/gen/model/article_create_input.go:15:6: ArticleCreateInput is already declared\n" +
				"\tcase0/internal/gen/model/article.go:30:6: the first declaration of ArticleCreateInput\n",
			names:  []string{"ArticleCreateInput"},
			blamed: []string{"ArticleCreateInput"},
		},
		{
			name: "go command error naming two files, quoted",
			out: "# example.com/m/case2/internal/gen/model\n" +
				"package example.com/m/case2/internal/gen/model: case-insensitive file name collision: \"aBc.go\" and \"abc.go\"\n",
			names:  []string{"aBc.go", "abc.go"},
			blamed: []string{"aBc.go", "abc.go"},
		},
		{
			name: "an identifier is not blamed for a longer one it is a prefix or suffix of",
			out: "case4/store/load_test.go:9:9: undefined: hooks.NoopLoadTestHooks\n" +
				"case4/store/load_test.go:10:9: undefined: model.LoadTestCreateInput\n",
			names:  []string{"LoadTest", "LoadTestHooks", "NoopLoadTestHooks", "LoadTestCreateInput"},
			blamed: []string{"LoadTestCreateInput", "NoopLoadTestHooks"},
		},
		{
			name: "an error that names none of the expected identifiers is unattributed",
			out: "case1/model/article.go:40:6: ArticleCreateInput redeclared in this block\n" +
				"case1/model/article.go:53:11: Surprise (constant) is not a type\n" +
				"package example.com/m: import cycle not allowed\n",
			names:        []string{"ArticleCreateInput"},
			blamed:       []string{"ArticleCreateInput"},
			unattributed: []string{"Surprise (constant) is not a type", "import cycle not allowed"},
		},
		{
			name:   "no error line at all blames nothing",
			out:    "# example.com/m/case0/internal/gen/model\n",
			names:  []string{"ArticleCreateInput"},
			blamed: nil,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			blamed, unattributed := buildBlame(c.out, c.names)
			if !reflect.DeepEqual(blamed, c.blamed) {
				t.Errorf("blamed = %q, want %q", blamed, c.blamed)
			}
			if !reflect.DeepEqual(unattributed, c.unattributed) {
				t.Errorf("unattributed = %q, want %q", unattributed, c.unattributed)
			}
		})
	}
}

// TestToolchainGo_IsTheOneThatBuiltTheTest pins which `go` the tests that
// shell out to the compiler use: the binary of build.Default.GOROOT, which is
// the toolchain linked into this test binary, and not whatever `go` is first
// on PATH (`go test` puts its own toolchain first, but a test binary run
// directly, or a PATH shim, does not). The path is compared to a literal built
// from the same GOROOT, and the file must exist and be a regular executable.
func TestToolchainGo_IsTheOneThatBuiltTheTest(t *testing.T) {
	if build.Default.GOROOT == "" {
		t.Fatal("build.Default.GOROOT is empty: the toolchain that built this test cannot be located")
	}
	got := toolchainGo(t)
	want := filepath.Join(build.Default.GOROOT, "bin", "go")
	if got != want {
		t.Errorf("toolchainGo = %q, want %q", got, want)
	}
	info, err := os.Stat(got)
	if err != nil {
		t.Fatalf("the toolchain's go binary: %v", err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("%s is not an executable regular file: mode %v", got, info.Mode())
	}
}
