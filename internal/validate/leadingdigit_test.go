package validate

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/source"
)

const wantLeadingDigitHint = "a Go identifier cannot begin with a digit, and the Go name drops every underscore; " +
	"rename it so that its first character after any underscores is a letter (spec §5.6)"

// TestValidateLeadingDigits_PackageDecls is spec §5.6's leading-digit rule on
// the three kinds of top-level declaration an enum entity produces -- the
// entity struct, the enum type, the enum constant -- and on the restraint
// that keeps one bad name from being reported once per declaration built on
// it.
//
// It is a hand-built IR because only the entity case is reachable through
// parse.Parse (testdata/leading_digit_entity*.yaml): an enum type is
// entityGoName + fieldGoName and a constant is that + valueGoName, so either
// begins with a digit only when something before it already does, and that
// something is reported on its own. These two cases are the rule's guard for
// the day a derivation changes, the same way
// TestValidateEntityStructNames_KeepsFirstPriorAcrossThreeWayCollision
// reaches a state parse.Parse never builds.
func TestValidateLeadingDigits_PackageDecls(t *testing.T) {
	status := func(enumGoType, valueGoName string) *ir.Field {
		return &ir.Field{
			Name:       source.NewAt("status", source.Pos{Line: 4, Column: 7}, source.Pos{Line: 4, Column: 13}),
			GoName:     "Status",
			Type:       ir.FieldTypeEnum,
			EnumGoType: enumGoType,
			EnumValues: []ir.EnumValue{
				{Name: source.NewAt("draft", source.Pos{Line: 4, Column: 40}, source.Pos{Line: 4, Column: 45}), GoName: valueGoName},
			},
		}
	}
	entity := func(goName string, f *ir.Field) *ir.Entity {
		return &ir.Entity{
			Name:     "article",
			GoName:   goName,
			NameSpan: source.Span{Start: source.Pos{Line: 2, Column: 3}, End: source.Pos{Line: 2, Column: 10}},
			Fields:   []*ir.Field{f},
		}
	}

	tests := []struct {
		name string
		e    *ir.Entity
		want diag.Diagnostics
	}{
		{
			// The entity, and nothing built on it: the enum type and the
			// constant begin with a digit only because the entity does.
			name: "entity gives one diagnostic, not one per declaration built on it",
			e:    entity("1x", status("1xStatus", "Draft")),
			want: diag.Diagnostics{{
				Severity:  diag.Error,
				File:      "lapigo.yaml",
				Pos:       source.Pos{Line: 2, Column: 3},
				EndColumn: 10,
				Message:   `entity "article" has Go name "1x", which begins with a digit`,
				Hint:      wantLeadingDigitHint,
			}},
		},
		{
			name: "enum type gives one diagnostic, not one per constant",
			e:    entity("Article", status("1xStatus", "Draft")),
			want: diag.Diagnostics{{
				Severity:  diag.Error,
				File:      "lapigo.yaml",
				Pos:       source.Pos{Line: 4, Column: 7},
				EndColumn: 13,
				Message:   `enum type "article.status" has Go name "1xStatus", which begins with a digit`,
				Hint:      wantLeadingDigitHint,
			}},
		},
		{
			name: "enum constant",
			e:    entity("Article", status("", "1x")),
			want: diag.Diagnostics{{
				Severity:  diag.Error,
				File:      "lapigo.yaml",
				Pos:       source.Pos{Line: 4, Column: 40},
				EndColumn: 45,
				Message:   `enum value "article.status.draft" has Go name "1x", which begins with a digit`,
				Hint:      wantLeadingDigitHint,
			}},
		},
		{
			// The counterpart: a value whose own Go name begins with a digit
			// is fine behind a type name that does not.
			name: "enum value beginning with a digit behind a letter",
			e:    entity("Article", status("ArticleStatus", "1x")),
			want: nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var diags diag.Diagnostics
			validateLeadingDigits(tc.e, "lapigo.yaml", &diags)
			assertLeadingDigitDiags(t, diags, tc.want)
		})
	}
}

// assertLeadingDigitDiags compares got with want element by element, struct
// against struct: every field of a diagnostic -- severity, file, position,
// end column, message, hint -- is part of the contract.
func assertLeadingDigitDiags(t *testing.T, got, want diag.Diagnostics) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("len(diags) = %d, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("diags[%d] =\n%+v\nwant:\n%+v", i, got[i], want[i])
		}
	}
}
