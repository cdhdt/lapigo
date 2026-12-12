package parse

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/source"
)

// TestBuildDefault_NumbersAreReadAsWritten pins spec §3.1.1's "a number or a
// boolean is read as written": the literal is the source text of an unquoted
// scalar, not the value YAML resolves it to. It is what makes `0x10`, `+5`
// and `1_000` refusable as integers at all -- read as values they would
// arrive as 16, 5 and 1000 and validate clean -- and the corpus in
// internal/validate cannot see it, because it quotes every literal so that
// the scalar is a string.
//
// `007` is the control: YAML reads it as the number 7, and the literal keeps
// the zeros, which is what Postgres is handed.
func TestBuildDefault_NumbersAreReadAsWritten(t *testing.T) {
	tests := []struct {
		written string
		want    string
	}{
		{"0x10", "0x10"},
		{"0X1f", "0X1f"},
		{"0o17", "0o17"},
		{"0b101", "0b101"},
		{"+5", "+5"},
		{"-5", "-5"},
		{"1_000", "1_000"},
		{"007", "007"},
		{"-007", "-007"},
		{"5", "5"},
		{"1.50", "1.50"},
		{"1e3", "1e3"},
		{"-1.5E+3", "-1.5E+3"},
		{".5", ".5"},
		{"5.", "5."},
		{"true", "true"},
		{"True", "True"},
		{"FALSE", "FALSE"},
		// YAML 1.2 does not read these as booleans, so they are strings and
		// are read as their value, which is also what was written.
		{"yes", "yes"},
		{"on", "on"},
		// Not a number in any reading: the same text back.
		{"1.2.3", "1.2.3"},
		{"12abc", "12abc"},
	}
	for _, tc := range tests {
		t.Run(tc.written, func(t *testing.T) {
			schema := parseOK(t, "entities:\n  article:\n    fields:\n      id: { type: uuid, pk: true }\n      x: { type: text, default: "+tc.written+" }\n")
			got := schema.Entities[0].Fields[1].Default
			if got == nil {
				t.Fatal("Default = nil")
			}
			if got.Kind != ir.DefaultLiteral || got.Literal != tc.want {
				t.Errorf("Default = {%v %q}, want {%v %q}", got.Kind, got.Literal, ir.DefaultLiteral, tc.want)
			}
		})
	}
}

// TestBuildDefault_InfinityAndNaNAreTheTextWritten: `.inf` and `.nan` are
// YAML's own spellings of the two non-finite floats, and a bare one on a text
// field is a text default of exactly those characters, in the case they were
// written. Read as a value it would be a float's string form (`+Inf`, `NaN`),
// which is not what the user wrote and not what Postgres stores for it.
func TestBuildDefault_InfinityAndNaNAreTheTextWritten(t *testing.T) {
	tests := []string{".inf", ".Inf", ".INF", "+.inf", "-.inf", "-.Inf", ".nan", ".NaN", ".NAN"}
	for _, written := range tests {
		t.Run(written, func(t *testing.T) {
			schema := parseOK(t, "entities:\n  article:\n    fields:\n      id: { type: uuid, pk: true }\n      x: { type: text, default: "+written+" }\n")
			got := schema.Entities[0].Fields[1].Default
			if got == nil {
				t.Fatal("Default = nil")
			}
			if got.Kind != ir.DefaultLiteral || got.Literal != written {
				t.Errorf("Default = {%v %q}, want {%v %q}", got.Kind, got.Literal, ir.DefaultLiteral, written)
			}
		})
	}
}

// TestBuildDefault_KeywordsAreCaseSensitive: `now` and `uuid` are keywords in
// exactly that spelling (spec §3.1.1). Another case is a literal like any
// other -- bare or quoted -- so `Now` on a text field is the text `Now`, and
// on a timestamp the validator rejects it as a literal that is not a
// timestamp, rather than the parser guessing the user meant the keyword.
func TestBuildDefault_KeywordsAreCaseSensitive(t *testing.T) {
	tests := []struct {
		written string
		kind    ir.DefaultKind
		lit     string
	}{
		{"now", ir.DefaultNow, ""},
		{"uuid", ir.DefaultUUID, ""},
		{"Now", ir.DefaultLiteral, "Now"},
		{"NOW", ir.DefaultLiteral, "NOW"},
		{"nOw", ir.DefaultLiteral, "nOw"},
		{"UUID", ir.DefaultLiteral, "UUID"},
		{"Uuid", ir.DefaultLiteral, "Uuid"},
		{`"Now"`, ir.DefaultLiteral, "Now"},
		{`'UUID'`, ir.DefaultLiteral, "UUID"},
	}
	for _, tc := range tests {
		t.Run(tc.written, func(t *testing.T) {
			schema := parseOK(t, "entities:\n  article:\n    fields:\n      id: { type: uuid, pk: true }\n      x: { type: text, default: "+tc.written+" }\n")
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

// TestBuildDefault_SpanOfAnUnquotedNumber: the caret of a diagnostic on a
// number blames the characters written, whatever the literal reads back as.
func TestBuildDefault_SpanOfAnUnquotedNumber(t *testing.T) {
	schema := parseOK(t, "entities:\n  article:\n    fields:\n      id: { type: uuid, pk: true }\n      x: { type: int, default: 1_000 }\n")
	got := schema.Entities[0].Fields[1].Default
	want := source.Span{Start: source.Pos{Line: 5, Column: 32}, End: source.Pos{Line: 5, Column: 37}}
	if got.Span != want {
		t.Errorf("Default.Span = %+v, want %+v", got.Span, want)
	}
}
