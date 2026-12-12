package parse

import (
	"errors"
	"reflect"
	"testing"

	yaml "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/parser"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/source"
)

// TestParse_TagDiagnosticSpansAreRunes pins what the golden fixtures cannot
// say about tagDiagnostic's reading of the source: a verbatim tag in a flow
// mapping is cut by goccy at its first comma, so its extent comes from the
// source line, and that line is indexed in runes -- a multi-byte character
// inside the tag, or a CRLF line ending, must not move either end.
func TestParse_TagDiagnosticSpansAreRunes(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want diag.Diagnostic
	}{
		{
			name: "a multi-byte character inside the verbatim tag",
			src:  "entities:\n  article:\n    fields:\n      id: { type: uuid, pk: true }\n      x: { type: string, default: !<tag:é,2002:str> abc }\n",
			want: diag.Diagnostic{
				Severity:  diag.Error,
				File:      "lapigo.yaml",
				Pos:       source.Pos{Line: 5, Column: 35},
				EndColumn: 52,
				Message:   "`default` must not carry a tag (`!<tag:é,2002:str>`)",
				Hint:      "remove the tag; the field's `type:` decides how the value is read",
			},
		},
		{
			name: "CRLF line endings",
			src:  "entities:\r\n  article:\r\n    fields:\r\n      id: { type: uuid, pk: true }\r\n      x: { type: string, default: !<tag:yaml.org,2002:str> abc }\r\n",
			want: diag.Diagnostic{
				Severity:  diag.Error,
				File:      "lapigo.yaml",
				Pos:       source.Pos{Line: 5, Column: 35},
				EndColumn: 59,
				Message:   "`default` must not carry a tag (`!<tag:yaml.org,2002:str>`)",
				Hint:      "remove the tag; the field's `type:` decides how the value is read",
			},
		},
		{
			// A verbatim tag whose `>` is missing is still a tag lapigo
			// refuses; the span falls back to the token goccy produced.
			name: "an unterminated verbatim tag",
			src:  "entities:\n  article:\n    fields:\n      id: { type: uuid, pk: true }\n      x: { type: string, default: !<tag:yaml.org,2002 }\n",
			want: diag.Diagnostic{
				Severity:  diag.Error,
				File:      "lapigo.yaml",
				Pos:       source.Pos{Line: 5, Column: 35},
				EndColumn: 49,
				Message:   "`default` must not carry a tag (`!<tag:yaml.org`)",
				Hint:      "remove the tag; the field's `type:` decides how the value is read",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			schema, diags := Parse(source.File{Name: "lapigo.yaml", Src: []byte(tc.src)})
			if schema != nil {
				t.Errorf("schema = non-nil, want nil")
			}
			if !reflect.DeepEqual(diags, diag.Diagnostics{tc.want}) {
				t.Errorf("diagnostics mismatch.\n got: %+v\nwant: %+v", diags, diag.Diagnostics{tc.want})
			}
		})
	}
}

// TestParse_SyntaxErrorAwayFromATagKeepsItsOwnDiagnostic guards the other
// side of tagDiagnostic: it recognises the token that follows a tag, not a
// tag somewhere earlier in the file. A syntax error after a tag that goccy
// consumed (`!!str x` is a tagged scalar) is reported as the syntax error it
// is, by syntaxErrorDiagnostic and nothing else.
func TestParse_SyntaxErrorAwayFromATagKeepsItsOwnDiagnostic(t *testing.T) {
	src := []byte("entities:\n  article: !!str x\n  other: [c\n")
	_, err := parser.ParseBytes(src, parser.ParseComments)
	var synErr *yaml.SyntaxError
	if !errors.As(err, &synErr) {
		t.Fatalf("expected a *yaml.SyntaxError, got %v", err)
	}
	want := diag.Diagnostics{syntaxErrorDiagnostic("lapigo.yaml", synErr)}

	schema, got := Parse(source.File{Name: "lapigo.yaml", Src: src})
	if schema != nil {
		t.Errorf("schema = non-nil, want nil")
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("diagnostics mismatch.\n got: %+v\nwant: %+v", got, want)
	}
	if got[0].Pos != (source.Pos{Line: 3, Column: 10}) {
		t.Errorf("syntax error Pos = %+v, want line 3 column 10", got[0].Pos)
	}
}
