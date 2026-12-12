package parse

import (
	"errors"
	"reflect"
	"testing"

	yaml "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/source"
)

// TestParse_FlowSequenceErrorWithoutAGluedTagKeepsItsOwnDiagnostic guards the
// third shape findTag reads (an unterminated `[`): it blames a tag only when
// one has swallowed a `]`. A sequence that is unterminated for its own
// reason, with or without a tag that has a value, is reported as the syntax
// error it is.
func TestParse_FlowSequenceErrorWithoutAGluedTagKeepsItsOwnDiagnostic(t *testing.T) {
	for _, tail := range []string{
		"      x: { type: enum, values: [a, b\n",
		"      x: { type: enum, values: [a, !!str b\n",
	} {
		src := []byte("entities:\n  article:\n    fields:\n      id: { type: uuid, pk: true }\n" + tail)
		_, err := parser.ParseBytes(src, parser.ParseComments)
		var synErr *yaml.SyntaxError
		if !errors.As(err, &synErr) {
			t.Fatalf("%q: expected a *yaml.SyntaxError, got %v", tail, err)
		}
		want := diag.Diagnostics{syntaxErrorDiagnostic("lapigo.yaml", synErr)}

		schema, got := Parse(source.File{Name: "lapigo.yaml", Src: src})
		if schema != nil {
			t.Errorf("%q: schema = non-nil, want nil", tail)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: diagnostics mismatch.\n got: %+v\nwant: %+v", tail, got, want)
		}
		if got[0].Pos != (source.Pos{Line: 5, Column: 32}) {
			t.Errorf("%q: syntax error Pos = %+v, want line 5 column 32 (the `[`)", tail, got[0].Pos)
		}
	}
}

// TestInvalidTag_RefusesWhatIsNotATagAtItsPosition pins the check invalidTag
// makes against the source: an Invalid token that starts with `!` but whose
// position does not land back on a `!` is not the shape it reads, and is
// left to goccy's own diagnostic.
func TestInvalidTag_RefusesWhatIsNotATagAtItsPosition(t *testing.T) {
	src := []byte("a: { b: !!str}\n")
	good := token.Invalid("e", " !!str}", &token.Position{Line: 1, Column: 14})
	got, ok := invalidTag(good, src)
	if !ok || got.start != (source.Pos{Line: 1, Column: 9}) || got.end != (source.Pos{Line: 1, Column: 14}) || got.text != "!!str" {
		t.Errorf("invalidTag(good) = %+v, %v; want a tag `!!str` from 1:9 to 1:14", got, ok)
	}

	for name, tk := range map[string]*token.Token{
		"a position two columns too far": token.Invalid("e", " !!str}", &token.Position{Line: 1, Column: 16}),
		"a line past the end":            token.Invalid("e", " !!str}", &token.Position{Line: 7, Column: 14}),
		"a column before the line":       token.Invalid("e", " !!str}", &token.Position{Line: 1, Column: 3}),
		"a token that is not a tag":      token.Invalid("e", " str}", &token.Position{Line: 1, Column: 14}),
		"a lone bang":                    token.Invalid("e", "!", &token.Position{Line: 1, Column: 9}),
		"no position":                    token.Invalid("e", " !!str}", nil),
	} {
		if got, ok := invalidTag(tk, src); ok {
			t.Errorf("%s: invalidTag = %+v, true; want it refused", name, got)
		}
	}
}
