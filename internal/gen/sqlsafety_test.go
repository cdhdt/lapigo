package gen

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/sqlsafety"
)

// TestGenerate_NoSQLInterpolation is spec §11's third acceptance criterion --
// "no generated SQL contains an interpolated identifier or value" -- run
// mechanically over every .go file Generate renders for the golden corpus
// (issue #33).
//
// It runs over goldenCases, the same fixture set TestGenerate_Golden and
// TestGenerate_OutputCompiles use, rather than a fixture of its own: build
// order step 7 (issue #28) is what adds the first template that renders a
// query string, and a store package it adds falls under this test the
// moment Generate returns it, with no second mechanism to remember to wire
// up.
//
// The store assembles its statements at run time with the generated
// sqlBuilder, whose lit method writes its argument into the statement text
// verbatim (plan step 7, B.4). Besides the keyword-keyed rules for
// fmt.Sprintf and concatenation, sqlsafety therefore carries the rule
// "builder-lit-non-literal": every argument of every lit call in the
// generated store must be a string literal. The test counts the lit calls it
// checked for the fixtures that exercise the builder, because a clean result
// over zero calls is what a renamed method would produce; see
// internal/sqlsafety's package doc for exactly what the underlying check
// does and does not catch (it is a syntactic net, not a proof for arbitrary
// Go).
func TestGenerate_NoSQLInterpolation(t *testing.T) {
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			files, err := Generate(loadFixture(t, name), testModulePath)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}

			checked := 0
			builderLits := 0
			for path, src := range files {
				if !strings.HasSuffix(path, ".go") {
					continue
				}
				checked++

				findings, err := sqlsafety.CheckSource(path, src)
				if err != nil {
					t.Fatalf("sqlsafety.CheckSource(%s): %v", path, err)
				}
				for _, f := range findings {
					t.Errorf("%s: interpolated SQL: %s", f, f.Snippet)
				}

				n, err := sqlsafety.CountBuilderLits(path, src)
				if err != nil {
					t.Fatalf("sqlsafety.CountBuilderLits(%s): %v", path, err)
				}
				builderLits += n
			}

			// full and store_shapes list, create and update, so the builder is
			// exercised on every path that assembles text at run time; zero
			// calls there means the rule looked at nothing.
			if (name == "full" || name == "store_shapes") && builderLits == 0 {
				t.Errorf("fixture %s: no sqlBuilder.lit call was checked: the generated builder was renamed "+
					"or the rule's selector no longer matches it", name)
			}

			// A test that silently checks zero files is worse than no test:
			// a glob or extension typo would pass every run. Generate is
			// documented to return internal/gen-rooted Go files only (see
			// gen.go), so this must be nonzero for every fixture the golden
			// corpus carries.
			if checked == 0 {
				t.Fatalf("no .go files were checked for fixture %s: Generate's output or this test's "+
					"file filter is broken", name)
			}
		})
	}
}

// TestGenerate_NoSQLInterpolation_RefusesNonLiteralBuilderFragment shows the
// builder rule refusing real generated output: one fragment of the task list
// file is replaced by a variable, the shape a regression in the template
// would take, and the check must report exactly that call and nothing else.
// A guard nobody has watched refuse is a belief, not a guard.
func TestGenerate_NoSQLInterpolation_RefusesNonLiteralBuilderFragment(t *testing.T) {
	files, err := Generate(loadFixture(t, "store_shapes"), testModulePath)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	const path = "internal/gen/store/task_list.go"
	src, ok := files[path]
	if !ok {
		t.Fatalf("Generate did not produce %s", path)
	}

	const fragment = "b.lit(`\"state\" = `)"
	if n := strings.Count(string(src), fragment); n != 1 {
		t.Fatalf("%s holds %d occurrences of %s, want 1: the mutation below targets the wrong text", path, n, fragment)
	}
	mutated := strings.Replace(string(src), fragment, "b.lit(q.Column)", 1)

	findings, err := sqlsafety.CheckSource(path, []byte(mutated))
	if err != nil {
		t.Fatalf("sqlsafety.CheckSource: %v", err)
	}
	line := 1 + strings.Count(mutated[:strings.Index(mutated, "b.lit(q.Column)")], "\n")
	want := fmt.Sprintf("internal/gen/store/task_list.go:%d:3: builder-lit-non-literal: b.lit(q.Column)", line)
	if len(findings) != 1 {
		t.Fatalf("findings = %+v, want exactly one", findings)
	}
	if got := findings[0].String(); got != want {
		t.Errorf("finding = %q\nwant      %q", got, want)
	}

	// The unmutated output is clean, so the finding above is the mutation's.
	clean, err := sqlsafety.CheckSource(path, src)
	if err != nil {
		t.Fatalf("sqlsafety.CheckSource: %v", err)
	}
	if len(clean) != 0 {
		t.Errorf("unmutated %s has findings %+v, want none", path, clean)
	}
}
