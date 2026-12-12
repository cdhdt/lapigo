package parse

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/source"
)

// TestBuildDefault_SpanIsTheWrittenValue pins ir.DefaultValue.Span: the extent
// of the value after `default:`, so a diagnostic about a default blames the
// value and not the field it belongs to (issue #68). One case per way a
// default can be written: a bare scalar, a quoted one (whose span includes the
// quotes, so the caret is wider than the value it carries), and the two
// keywords, which are read from the same node.
func TestBuildDefault_SpanIsTheWrittenValue(t *testing.T) {
	tests := []struct {
		name  string
		field string // the whole `{ ... }` flow mapping of the field "x"
		want  source.Span
		kind  ir.DefaultKind
		lit   string
	}{
		{
			name:  "bare integer",
			field: "{ type: int, default: 42 }",
			want:  source.Span{Start: source.Pos{Line: 5, Column: 32}, End: source.Pos{Line: 5, Column: 34}},
			kind:  ir.DefaultLiteral, lit: "42",
		},
		{
			name:  "double-quoted string",
			field: `{ type: string, default: "ab c" }`,
			want:  source.Span{Start: source.Pos{Line: 5, Column: 35}, End: source.Pos{Line: 5, Column: 41}},
			kind:  ir.DefaultLiteral, lit: "ab c",
		},
		{
			name:  "now keyword",
			field: "{ type: timestamp, default: now }",
			want:  source.Span{Start: source.Pos{Line: 5, Column: 38}, End: source.Pos{Line: 5, Column: 41}},
			kind:  ir.DefaultNow,
		},
		{
			name:  "uuid keyword",
			field: "{ type: uuid, default: uuid }",
			want:  source.Span{Start: source.Pos{Line: 5, Column: 33}, End: source.Pos{Line: 5, Column: 37}},
			kind:  ir.DefaultUUID,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			schema := parseOK(t, "entities:\n  article:\n    fields:\n      id: { type: uuid, pk: true }\n      x: "+tc.field+"\n")
			got := schema.Entities[0].Fields[1].Default
			if got == nil {
				t.Fatal("Default = nil")
			}
			if got.Kind != tc.kind || got.Literal != tc.lit {
				t.Errorf("Default = {%v %q}, want {%v %q}", got.Kind, got.Literal, tc.kind, tc.lit)
			}
			if got.Span != tc.want {
				t.Errorf("Default.Span = %+v, want %+v", got.Span, tc.want)
			}
		})
	}
}
