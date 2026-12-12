package parse

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/source"
)

// TestBuildDefault_QuotedKeywordIsText pins spec §13 (2026-12-12, issue #84):
// `now` and `uuid` are keywords only when written bare. Quoted, in either
// style, they are the text they spell, so an enum may have a member named
// `now` and use it as its default, and a text field may default to "uuid".
// Each bare form is the control: it must still be the keyword.
func TestBuildDefault_QuotedKeywordIsText(t *testing.T) {
	tests := []struct {
		name  string
		field string
		kind  ir.DefaultKind
		lit   string
	}{
		{"bare now", `{ type: timestamp, default: now }`, ir.DefaultNow, ""},
		{"bare uuid", `{ type: uuid, default: uuid }`, ir.DefaultUUID, ""},
		{"double-quoted now", `{ type: text, default: "now" }`, ir.DefaultLiteral, "now"},
		{"single-quoted now", `{ type: text, default: 'now' }`, ir.DefaultLiteral, "now"},
		{"double-quoted uuid", `{ type: text, default: "uuid" }`, ir.DefaultLiteral, "uuid"},
		{"single-quoted uuid", `{ type: text, default: 'uuid' }`, ir.DefaultLiteral, "uuid"},
		{"enum member now", `{ type: enum, values: [now, later], default: 'now' }`, ir.DefaultLiteral, "now"},
		{"double-quoted null is the text", `{ type: text, default: "null" }`, ir.DefaultLiteral, "null"},
		{"single-quoted tilde is the text", `{ type: text, default: '~' }`, ir.DefaultLiteral, "~"},
		{"quoted keyword with a blank is text too", `{ type: text, default: "now " }`, ir.DefaultLiteral, "now "},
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
		})
	}
}

// TestBuildDefault_QuotedKeywordSpanIncludesTheQuotes: the literal carries the
// text, but the span is still the written value, quotes included (issue #68's
// rule, unchanged by #84).
func TestBuildDefault_QuotedKeywordSpanIncludesTheQuotes(t *testing.T) {
	schema := parseOK(t, "entities:\n  article:\n    fields:\n      id: { type: uuid, pk: true }\n      x: { type: text, default: 'now' }\n")
	got := schema.Entities[0].Fields[1].Default
	want := source.Span{Start: source.Pos{Line: 5, Column: 33}, End: source.Pos{Line: 5, Column: 38}}
	if got.Span != want {
		t.Errorf("Default.Span = %+v, want %+v", got.Span, want)
	}
}

// TestBuildDefault_RejectedForms renders, in full, the diagnostic for each
// `default:` form the parser refuses instead of interpreting (issue #84).
// The block scalar and tag forms that fit a whole fixture have one under
// testdata/; this table covers the rest, one line each.
func TestBuildDefault_RejectedForms(t *testing.T) {
	tests := []struct {
		name  string
		field string
		want  string
	}{
		{
			name:  "custom tag",
			field: `{ type: text, default: !custom abc }`,
			want: "lapigo.yaml:5:33: field `x` `default` must not carry a tag (`!custom`)\n" +
				"   5 |       x: { type: text, default: !custom abc }\n" +
				"     |                                 ^^^^^^^\n" +
				"   remove the tag; the field's `type:` decides how the value is read",
		},
		{
			name:  "tag on an integer",
			field: `{ type: int, default: !!int 5 }`,
			want: "lapigo.yaml:5:32: field `x` `default` must not carry a tag (`!!int`)\n" +
				"   5 |       x: { type: int, default: !!int 5 }\n" +
				"     |                                ^^^^^\n" +
				"   remove the tag; the field's `type:` decides how the value is read",
		},
		{
			name:  "tag on a quoted keyword",
			field: `{ type: text, default: !!str "now" }`,
			want: "lapigo.yaml:5:33: field `x` `default` must not carry a tag (`!!str`)\n" +
				"   5 |       x: { type: text, default: !!str \"now\" }\n" +
				"     |                                 ^^^^^\n" +
				"   remove the tag; the field's `type:` decides how the value is read",
		},
		{
			name:  "sequence",
			field: `{ type: text, default: [a] }`,
			want: "lapigo.yaml:5:33: field `x` `default` must be a scalar, found a sequence\n" +
				"   5 |       x: { type: text, default: [a] }\n" +
				"     |                                 ^",
		},
		{
			// Spec §3.1.1 and §13 say an alias is refused. On the base it was
			// read as the literal `*`; the refusal had no test of its own.
			name:  "alias",
			field: `{ type: text, default: *c }`,
			want: "lapigo.yaml:5:33: field `x` `default` must be a scalar, found an alias (not supported in a lapigo schema)\n" +
				"   5 |       x: { type: text, default: *c }\n" +
				"     |                                 ^^",
		},
		{
			// The three forms of issue #95, as written there: goccy failed on
			// each with "unexpected scalar value type", the caret on or past
			// the closing brace.
			name:  "a tag with no value",
			field: `{ type: string, default: !!str }`,
			want: "lapigo.yaml:5:35: `default` must not carry a tag (`!!str`)\n" +
				"   5 |       x: { type: string, default: !!str }\n" +
				"     |                                   ^^^^^\n" +
				"   remove the tag; the field's `type:` decides how the value is read",
		},
		{
			name:  "a null tag with no value",
			field: `{ type: string, default: !!null }`,
			want: "lapigo.yaml:5:35: `default` must not carry a tag (`!!null`)\n" +
				"   5 |       x: { type: string, default: !!null }\n" +
				"     |                                   ^^^^^^\n" +
				"   remove the tag; the field's `type:` decides how the value is read",
		},
		{
			name:  "a verbatim tag in a flow mapping",
			field: `{ type: string, default: !<tag:yaml.org,2002:str> abc }`,
			want: "lapigo.yaml:5:35: `default` must not carry a tag (`!<tag:yaml.org,2002:str>`)\n" +
				"   5 |       x: { type: string, default: !<tag:yaml.org,2002:str> abc }\n" +
				"     |                                   ^^^^^^^^^^^^^^^^^^^^^^^^\n" +
				"   remove the tag; the field's `type:` decides how the value is read",
		},
		{
			// A YAML null is not a value. Read as written it stored the text
			// `~` (or `null`) in every row that left the field out.
			name:  "null as a tilde",
			field: `{ type: text, default: ~ }`,
			want: "lapigo.yaml:5:33: field `x` `default` must not be null\n" +
				"   5 |       x: { type: text, default: ~ }\n" +
				"     |                                 ^\n" +
				"   remove `default:` if the field has no default; to default to the text `null`, quote it, e.g. `default: \"null\"` (on a `json` field that is the JSON null)",
		},
		{
			name:  "null spelled null on a bounded string",
			field: `{ type: string, max: 10, default: null }`,
			want: "lapigo.yaml:5:44: field `x` `default` must not be null\n" +
				"   5 |       x: { type: string, max: 10, default: null }\n" +
				"     |                                            ^^^^\n" +
				"   remove `default:` if the field has no default; to default to the text `null`, quote it, e.g. `default: \"null\"` (on a `json` field that is the JSON null)",
		},
		{
			name:  "null spelled Null",
			field: `{ type: text, default: Null }`,
			want: "lapigo.yaml:5:33: field `x` `default` must not be null\n" +
				"   5 |       x: { type: text, default: Null }\n" +
				"     |                                 ^^^^\n" +
				"   remove `default:` if the field has no default; to default to the text `null`, quote it, e.g. `default: \"null\"` (on a `json` field that is the JSON null)",
		},
		{
			name:  "null spelled NULL",
			field: `{ type: text, default: NULL }`,
			want: "lapigo.yaml:5:33: field `x` `default` must not be null\n" +
				"   5 |       x: { type: text, default: NULL }\n" +
				"     |                                 ^^^^\n" +
				"   remove `default:` if the field has no default; to default to the text `null`, quote it, e.g. `default: \"null\"` (on a `json` field that is the JSON null)",
		},
		{
			name:  "a default: with nothing after it",
			field: `{ type: text, default: }`,
			want: "lapigo.yaml:5:32: field `x` `default` must not be null\n" +
				"   5 |       x: { type: text, default: }\n" +
				"     |                                ^\n" +
				"   remove `default:` if the field has no default; to default to the text `null`, quote it, e.g. `default: \"null\"` (on a `json` field that is the JSON null)",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := source.File{Name: "lapigo.yaml", Src: []byte("entities:\n  article:\n    fields:\n      id: { type: uuid, pk: true }\n      x: " + tc.field + "\n")}
			schema, diags := Parse(f)
			if schema != nil {
				t.Errorf("schema = non-nil, want nil: the default was refused")
			}
			if got := diags.Render(f); got != tc.want {
				t.Errorf("rendered diagnostics mismatch.\n got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}
