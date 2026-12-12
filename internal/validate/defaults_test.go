package validate

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/parse"
	"github.com/cdhdt/lapigo/internal/source"
)

// defaultSchema is the one-field schema every default test is written
// against: the field "c" carries decl and `default: <written>`, and sits on
// line 5 after an `id` key, so the column a diagnostic must blame is a
// function of the two strings alone.
func defaultSchema(decl, written string) (src string, wantStart, wantEnd int) {
	prefix := "      c: { " + decl + ", default: "
	src = "entities:\n  thing:\n    fields:\n      id: { type: uuid, pk: true }\n" + prefix + written + " }\n"
	wantStart = utf8.RuneCountInString(prefix) + 1
	wantEnd = wantStart + utf8.RuneCountInString(written)
	return src, wantStart, wantEnd
}

// writtenLiteral renders lit as the double-quoted YAML scalar the corpus
// tests write it as: JSON string syntax is a subset of YAML's, and it keeps
// the scalar a string whatever it looks like (`5`, `true`, `2026-12-12`).
func writtenLiteral(t *testing.T, lit string) string {
	t.Helper()
	// The lexer behind internal/parse loses the hex digits of a \uXXXX escape
	// in its token's Origin, so a span measured from it comes out short; a
	// NUL written as YAML's \0 escape keeps its width, and these tests are
	// about where a diagnostic points. Each piece between NULs is marshalled
	// on its own so that a literal backslash-u in the text (a JSON default
	// that spells \u0000) is never mistaken for one.
	pieces := strings.Split(lit, "\x00")
	for i, p := range pieces {
		b, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		pieces[i] = string(b[1 : len(b)-1])
	}
	return `"` + strings.Join(pieces, `\0`) + `"`
}

// parseFrozen parses src, failing the test unless it parses cleanly: every
// default test is about Validate, never about Parse.
func parseFrozen(t *testing.T, src string) (*ir.Schema, source.File) {
	t.Helper()
	f := source.File{Name: "lapigo.yaml", Src: []byte(src)}
	schema, parseDiags := parse.Parse(f)
	if len(parseDiags) != 0 {
		t.Fatalf("the schema must parse cleanly (the test is about Validate); got:\n%s\nschema:\n%s", parseDiags.Render(f), src)
	}
	return schema, f
}

// checkVerdict holds Validate to want on src: no diagnostic at all when want
// is true; exactly one Error, blaming exactly [wantStart, wantEnd) on line 5,
// when it is false. It returns the diagnostics for the caller's own use.
func checkVerdict(t *testing.T, src string, want bool, wantStart, wantEnd int) diag.Diagnostics {
	t.Helper()
	schema, f := parseFrozen(t, src)
	diags := Validate(schema, f.Name)
	if want {
		if len(diags) != 0 {
			t.Fatalf("Validate reported diagnostics for a default it must accept:\n%s", diags.Render(f))
		}
		return diags
	}
	if len(diags) != 1 {
		t.Fatalf("Validate reported %d diagnostics, want exactly 1:\n%s", len(diags), diags.Render(f))
	}
	d := diags[0]
	if d.Severity != diag.Error {
		t.Errorf("Severity = %v, want Error", d.Severity)
	}
	if d.Pos != (source.Pos{Line: 5, Column: wantStart}) || d.EndColumn != wantEnd {
		t.Errorf("diagnostic spans %d:%d-%d, want 5:%d-%d (the written default value)\n%s",
			d.Pos.Line, d.Pos.Column, d.EndColumn, wantStart, wantEnd, diags.Render(f))
	}
	return diags
}

// TestValidateDefaults_Corpus pins Validate's verdict on every row of
// defaultCorpus and keywordCorpus. It needs no database; the verdicts are
// held against Postgres by TestValidateDefaults_AgainstPostgres.
func TestValidateDefaults_Corpus(t *testing.T) {
	for _, c := range defaultCorpus {
		name := fmt.Sprintf("%s/%.40q", c.decl, c.lit)
		t.Run(name, func(t *testing.T) {
			written := writtenLiteral(t, c.lit)
			src, start, end := defaultSchema(c.decl, written)
			checkVerdict(t, src, c.ok, start, end)
		})
	}
	for _, c := range keywordCorpus {
		t.Run(fmt.Sprintf("%s/default %s", c.decl, c.keyword), func(t *testing.T) {
			src, start, end := defaultSchema(c.decl, c.keyword)
			checkVerdict(t, src, c.ok, start, end)
		})
	}
}

// TestValidateDefaults_CorpusRowsAreConsistent keeps the corpus's own
// bookkeeping honest: a row cannot be both accepted and flagged stricter than
// Postgres.
func TestValidateDefaults_CorpusRowsAreConsistent(t *testing.T) {
	for _, c := range defaultCorpus {
		if c.ok && c.stricter != "" {
			t.Errorf("%s %.40q: ok and stricter are mutually exclusive", c.decl, c.lit)
		}
	}
	for _, c := range keywordCorpus {
		if c.ok && c.stricter != "" {
			t.Errorf("%s default: %s: ok and stricter are mutually exclusive", c.decl, c.keyword)
		}
	}
}
