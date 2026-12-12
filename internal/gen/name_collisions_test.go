package gen

import (
	"fmt"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/parse"
	"github.com/cdhdt/lapigo/internal/source"
	"github.com/cdhdt/lapigo/internal/validate"
)

// TestDerivedNames_EqualWhatTheTemplatesRender is the link spec §5.6 requires
// between what internal/validate says the generator derives from a schema
// (the identifiers and files it compares against each other and against the
// fixed set) and what the templates actually emit: for every fixture of the
// matrix, each package's schema-derived package-level declarations and
// per-entity files, as validate.DerivedNames computes them, must equal the
// rendered output's, minus the package's fixed names, in both directions.
//
// It is what makes "the same conditions as the templates" (issues #70, #75) a
// checked fact rather than a promise: an input type or a hooks type that a
// template starts emitting under a different condition, or a file written
// under another name, fails here rather than becoming a collision the
// validator cannot see. The hooks files being a subset of model's -- the
// premise of validate's single case-insensitive comparison, made on model's --
// is asserted at the end.
func TestDerivedNames_EqualWhatTheTemplatesRender(t *testing.T) {
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			schema := loadFixture(t, name)
			files, err := Generate(schema, testModulePath)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			rendered := declarationsIn(t, files)

			filesOf := map[string][]string{}
			for _, pkg := range []string{packageModel, packageHooks} {
				wantIdents, wantFiles, ok := validate.DerivedNames(pkg, schema)
				if !ok {
					t.Fatalf("validate.DerivedNames has no accessor for %s", pkg)
				}
				fixedIdents, fixedFiles := validate.FixedDeclarations(pkg)
				// The fixed set for this schema: the identifiers every
				// schema gets and the ones this schema's own members make
				// the templates declare (model/validate.go's jsonb helpers).
				// Taken from the validator's table, not from the rendered
				// output, so one a template declares and the table does not
				// predict stays in gotIdents and fails the comparison below.
				fixedIdents = append(fixedIdents, validate.ConditionalFixedIdents(pkg, schema)...)

				gotIdents := withoutNames(fixedIdentsIn(rendered[pkg]), fixedIdents)
				gotFiles := withoutNames(fixedFilesIn(files, pkg), fixedFiles)
				assertStringSetsEqual(t, pkg+": schema-derived identifiers", gotIdents, wantIdents)
				assertStringSetsEqual(t, pkg+": schema-derived files", gotFiles, wantFiles)
				filesOf[pkg] = gotFiles
			}

			modelFiles := map[string]bool{}
			for _, f := range filesOf[packageModel] {
				modelFiles[f] = true
			}
			for _, f := range filesOf[packageHooks] {
				if !modelFiles[f] {
					t.Errorf("hooks writes %s, which model does not: validate compares file names on model's alone", f)
				}
			}
		})
	}
}

// withoutNames returns names minus drop, sorted.
func withoutNames(names, drop []string) []string {
	skip := make(map[string]bool, len(drop))
	for _, d := range drop {
		skip[d] = true
	}
	var out []string
	for _, n := range names {
		if !skip[n] {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// rejectedNameCase is one schema the validator rejects for a name, with the
// proof that the rejection is warranted: the generator, run on the schema
// anyway, produces code `go build` refuses or the Go toolchain silently
// drops.
type rejectedNameCase struct {
	name string
	yaml string
	// diagnostics are the validator's messages, exactly, in order.
	diagnostics []string
	// generateError, when set, is the exact error Generate itself returns:
	// the generator refuses the schema before anything is built.
	generateError string
	// pkg is the one generated package the collision breaks, the only one
	// go build is run on: "model", "hooks" or "store". Building the whole
	// module would make the expected errors depend on every other generated
	// package, and the compiler stops at 10 errors per package without
	// -gcflags=-e, so a store that gains an operation would change the list.
	pkg string
	// blames are the identifiers and file names that go build -gcflags=-e on
	// that package must blame, sorted: each is a name this test's schema makes
	// the generator emit, and the set of them is what the build errors, taken
	// together, mention. The wording of an error is the Go release's, not
	// lapigo's, and is deliberately not pinned (issue #99): what the test
	// holds is that the build fails, that every error it reports names one of
	// these, and that every one of these is named by some error.
	blames []string
}

// buildErrorLine matches an error line of go build's output, with or without
// the tab it indents a secondary line with: a compiler's, prefixed by a file
// position, or the go command's own, prefixed by the package it is about. The
// capture is the message, whose wording belongs to the Go release.
var buildErrorLine = regexp.MustCompile(`(?m)^(?:\t?\S+\.go:\d+:\d+|package \S+): (.*)$`)

// buildBlame reads go build's output without depending on how a Go release
// words its errors. Of each error line (buildErrorLine) it asks which of names
// -- identifiers or file names, each matched as a whole word -- the message
// mentions. It returns the sorted, deduplicated names some message mentions,
// and the messages that mention none of them, in order: an error lapigo's
// schema does not explain.
func buildBlame(out string, names []string) (blamed, unattributed []string) {
	words := make(map[string]*regexp.Regexp, len(names))
	for _, n := range names {
		words[n] = regexp.MustCompile(`(?:^|[^\pL\pN_])` + regexp.QuoteMeta(n) + `(?:[^\pL\pN_]|$)`)
	}
	seen := map[string]bool{}
	for _, m := range buildErrorLine.FindAllStringSubmatch(out, -1) {
		mentioned := false
		for _, n := range names {
			if words[n].MatchString(m[1]) {
				mentioned = true
				seen[n] = true
			}
		}
		if !mentioned {
			unattributed = append(unattributed, m[1])
		}
	}
	for n := range seen {
		blamed = append(blamed, n)
	}
	sort.Strings(blamed)
	return blamed, unattributed
}

// toolchainGo is the go command of the toolchain that built this test binary,
// build.Default.GOROOT/bin/go, and not the first `go` on PATH: the compiler
// whose errors a test reads must be the one the test was built with. `go test`
// happens to put its own toolchain first on PATH; a test binary run directly,
// or under a PATH shim, does not.
func toolchainGo(t *testing.T) string {
	t.Helper()
	root := build.Default.GOROOT
	if root == "" {
		t.Skip("the toolchain that built this test cannot be located: build.Default.GOROOT is empty")
	}
	bin := filepath.Join(root, "bin", "go")
	if _, err := os.Stat(bin); err != nil {
		t.Skipf("no go command in the toolchain that built this test: %v", err)
	}
	return bin
}

// TestRejectedNames_AreRealBuildFailures is the reproduction half of issues
// #70, #73 and #75: each schema below validates clean on the code before this
// change, and the code Generate writes for it does not build -- or builds
// without the entity's declarations, which the packages that use them then
// fail on. Each is asserted twice: the validator now rejects it, with exactly
// this message, and the generator, run on it regardless, yields a build whose
// every error names the identifiers or files the case lists, and which names
// all of them. The second half is what keeps a rejection from outliving its
// reason: if Go (or the generator) ever makes one of these buildable, the test
// fails and the rule can be dropped instead of refusing a legal schema.
//
// What it does not assert is the compiler's wording ("redeclared in this
// block", "is not a type", "case-insensitive file name collision", ...): that
// text belongs to the Go release, and a release rewording it is not a reason
// for lapigo's CI to go red (issue #99). The build is run with the go command
// of the toolchain that built the test (toolchainGo), so that the compiler
// judged is the one the test was built with.
func TestRejectedNames_AreRealBuildFailures(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping under -short: it shells out to `go build`")
	}
	goCmd := toolchainGo(t)

	// An OS and an architecture that are not the one the test runs on, so
	// that the constrained file is really left out of this build.
	otherOS, otherOSWord := "plan9", "Plan9"
	if runtime.GOOS == "plan9" {
		otherOS, otherOSWord = "js", "Js"
	}
	otherArch, otherArchWord := "s390x", "S390x"
	if runtime.GOARCH == "s390x" {
		otherArch, otherArchWord = "riscv64", "Riscv64"
	}

	entity := func(name string) string {
		return "  " + name + ":\n    fields:\n      id: { type: uuid, pk: true }\n"
	}
	cases := []rejectedNameCase{
		{
			name: "input type against entity (#75)",
			yaml: "entities:\n" + entity("article") + entity("article_create_input"),
			diagnostics: []string{
				`create input type "article.create" and entity "article_create_input" both produce Go identifier "ArticleCreateInput"`,
			},
			pkg:    "model",
			blames: []string{"ArticleCreateInput"},
		},
		{
			name: "input type against enum constant (#75)",
			yaml: "entities:\n  article:\n    fields:\n      id: { type: uuid, pk: true }\n      create: { type: enum, values: [input] }\n",
			diagnostics: []string{
				`create input type "article.create" and enum value "article.create.input" both produce Go identifier "ArticleCreateInput"`,
			},
			pkg:    "model",
			blames: []string{"ArticleCreateInput"},
		},
		{
			name: "entities whose files differ only in case (#75)",
			yaml: "entities:\n" + entity("abc") + entity("aBc"),
			diagnostics: []string{
				`entity "abc" is written to file "abc.go", which differs only in case from file "aBc.go" of entity "aBc" in the generated model package`,
			},
			pkg: "model",
			// The store package writes the same collision on aBc_create.go and
			// abc_create.go; model's is the one the entity's own file makes.
			// Sorted: the upper-case B comes first.
			blames: []string{"aBc.go", "abc.go"},
		},
		{
			name: "entity written to the hooks package's fixed file (#70)",
			yaml: "entities:\n" + entity("error"),
			diagnostics: []string{
				`entity "error" is written to file "error.go", which collides with the fixed file "error.go" of the generated hooks package`,
			},
			generateError: `gen: two output files claim the path "internal/gen/hooks/error.go"`,
		},
		{
			name: "no-op hooks type against hooks interface (#70)",
			yaml: "entities:\n" + entity("article") + entity("noop_article"),
			diagnostics: []string{
				`no-op hooks type "article" and hooks interface "noop_article" both produce Go identifier "NoopArticleHooks"`,
			},
			pkg:    "hooks",
			blames: []string{"NoopArticleHooks"},
		},
		{
			name: "entity file named _test (#73)",
			yaml: "entities:\n" + entity("load_test"),
			diagnostics: []string{
				`entity "load_test" is written to file "load_test.go", which the Go toolchain compiles only as a test file`,
			},
			// The entity has create, so its hooks file is skipped too, and the
			// store package, which names the three types and, in its Create
			// file, the input type too, fails on each.
			pkg:    "store",
			blames: []string{"LoadTest", "LoadTestCreateInput", "LoadTestHooks", "NoopLoadTestHooks"},
		},
		{
			name: "entity file named _<GOOS> (#73)",
			yaml: "entities:\n" + entity("event_"+otherOS),
			diagnostics: []string{
				fmt.Sprintf(`entity "event_%s" is written to file "event_%s.go", which the Go toolchain builds only for GOOS %q`, otherOS, otherOS, otherOS),
			},
			pkg: "store",
			blames: []string{
				"Event" + otherOSWord,
				"Event" + otherOSWord + "CreateInput",
				"Event" + otherOSWord + "Hooks",
				"NoopEvent" + otherOSWord + "Hooks",
			},
		},
		{
			name: "entity file named _<GOARCH> (#73)",
			yaml: "entities:\n" + entity("job_"+otherArch),
			diagnostics: []string{
				fmt.Sprintf(`entity "job_%s" is written to file "job_%s.go", which the Go toolchain builds only for GOARCH %q`, otherArch, otherArch, otherArch),
			},
			pkg: "store",
			blames: []string{
				"Job" + otherArchWord,
				"Job" + otherArchWord + "CreateInput",
				"Job" + otherArchWord + "Hooks",
				"NoopJob" + otherArchWord + "Hooks",
			},
		},
		{
			name: "entity file beginning with an underscore (#73)",
			yaml: "entities:\n" + entity("_hidden"),
			diagnostics: []string{
				`entity "_hidden" is written to file "_hidden.go", which the Go toolchain ignores`,
			},
			pkg:    "store",
			blames: []string{"Hidden"},
		},
	}

	dir := t.TempDir()
	writeTempModule(t, dir)

	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := source.File{Name: "lapigo.yaml", Src: []byte(c.yaml)}
			schema, parseDiags := parse.Parse(f)
			if len(parseDiags) != 0 {
				t.Fatalf("the schema must parse cleanly; got:\n%s", parseDiags.Render(f))
			}
			var gotDiags []string
			for _, d := range validate.Validate(schema, f.Name) {
				gotDiags = append(gotDiags, d.Message)
			}
			if !reflect.DeepEqual(gotDiags, c.diagnostics) {
				t.Errorf("validator messages =\n%q\nwant:\n%q", gotDiags, c.diagnostics)
			}

			// The generator does not validate; run it anyway.
			if err := schema.Freeze(); err != nil {
				t.Fatalf("Freeze: %v", err)
			}
			sub := fmt.Sprintf("case%d", i)
			files, err := Generate(schema, compileModule+"/"+sub)
			if c.generateError != "" {
				if err == nil || err.Error() != c.generateError {
					t.Fatalf("Generate error = %v, want %q", err, c.generateError)
				}
				return
			}
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			for p, src := range files {
				dst := filepath.Join(dir, sub, filepath.FromSlash(p))
				if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(dst, src, 0o644); err != nil {
					t.Fatal(err)
				}
			}

			// -e lifts the compiler's limit of 10 errors, so the output is
			// every error of the package and not the first ten of them.
			cmd := exec.Command(goCmd, "build", "-gcflags=-e", "./"+sub+"/internal/gen/"+c.pkg)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off")
			out, err := cmd.CombinedOutput()
			if err == nil {
				t.Fatalf("the generated code builds, so the rule rejects a legal schema:\n%s", out)
			}
			blamed, unattributed := buildBlame(string(out), c.blames)
			if len(unattributed) != 0 {
				t.Errorf("the build reports errors that name none of %q:\n%q\nfull output:\n%s", c.blames, unattributed, out)
			}
			if !reflect.DeepEqual(blamed, c.blames) {
				t.Errorf("the build errors name %q, want exactly %q\nfull output:\n%s", blamed, c.blames, out)
			}
		})
	}
}

// parseUnvalidated parses and freezes src without running the validator: for
// a test whose subject is what the generator does with a name the validator
// refuses.
func parseUnvalidated(t *testing.T, src string) *ir.Schema {
	t.Helper()
	f := source.File{Name: "lapigo.yaml", Src: []byte(src)}
	schema, parseDiags := parse.Parse(f)
	if len(parseDiags) != 0 {
		t.Fatalf("the inline schema must parse cleanly; got:\n%s", parseDiags.Render(f))
	}
	if err := schema.Freeze(); err != nil {
		t.Fatalf("the inline schema must freeze: %v", err)
	}
	return schema
}
