package validate

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/source"
)

// TestValidateSortKeyEligibility_UnknownFieldType is the regression test for
// the defensive default branch in validateSortKeyEligibility: a FieldType
// outside the closed enumeration internal/ir defines. internal/parse never
// produces one from real input (every `type:` keyword it accepts maps to a
// known ir.FieldType, see parse/field.go's fieldTypeKeywords), so this case
// is unreachable through the parse.Parse -> Validate path every golden
// fixture in this package uses -- exercised here directly, the same way
// internal/ir's own
// TestField_IsSortEligible_UnknownTypeHasNoDefaultBranch exercises
// IsSortEligible's matching default case, so a future FieldType added to
// the enum without a branch here cannot silently fall through to "eligible".
func TestValidateSortKeyEligibility_UnknownFieldType(t *testing.T) {
	e := &ir.Entity{Name: "widget"}
	f := &ir.Field{
		Name: source.NewAt("mystery", source.Pos{Line: 3, Column: 5}, source.Pos{Line: 3, Column: 12}),
		Type: ir.FieldType(99),
	}
	k := ir.SortKey{Field: f, Span: source.NewSpan(source.Pos{Line: 3, Column: 5}, source.Pos{Line: 3, Column: 12})}

	var diags diag.Diagnostics
	validateSortKeyEligibility(e, k, "lapigo.yaml", &diags)

	if len(diags) != 1 {
		t.Fatalf("len(diags) = %d, want 1: %+v", len(diags), diags)
	}
	got := diags[0]
	want := diag.Diagnostic{
		Severity:  diag.Error,
		File:      "lapigo.yaml",
		Pos:       source.Pos{Line: 3, Column: 5},
		EndColumn: 12,
		Message:   `sort key "mystery" may not be used: field type FieldType(99) is not a known FieldType, so its sort eligibility cannot be determined`,
		Hint:      "remove `mystery` from `sort`",
	}
	if got != want {
		t.Errorf("validateSortKeyEligibility diagnostic =\n%+v\nwant:\n%+v", got, want)
	}
}

// TestValidateSynthesizedSortKey_BelongsToWithoutTargetKey pins the fallback of
// the belongsTo wording (issue #103): a relation whose target has no primary
// key cannot come out of internal/parse (the belongsTo's type is resolved from
// that key), so the golden fixtures cannot reach it. Built by hand, it must
// still produce the generic diagnostic and not dereference a nil key.
func TestValidateSynthesizedSortKey_BelongsToWithoutTargetKey(t *testing.T) {
	name := source.NewAt("a", source.Pos{Line: 8, Column: 7}, source.Pos{Line: 8, Column: 8})
	f := &ir.Field{Name: name, Type: ir.FieldTypeFloat, Column: "a_id", PK: true}
	e := &ir.Entity{
		Name:      "b",
		PK:        f,
		Endpoints: []ir.Endpoint{{Kind: ir.EndpointList}},
		Sort:      ir.SortSpec{Desc: true, Keys: []ir.SortKey{{Field: f}}},
		Relations: []ir.Relation{{Name: "a", Column: "a_id", Target: &ir.Entity{Name: "a", Relations: []ir.Relation{{Column: "x"}}}}},
	}

	var diags diag.Diagnostics
	validateSortKeyEligibility(e, e.Sort.Keys[0], "lapigo.yaml", &diags)

	want := diag.Diagnostic{
		Severity:  diag.Error,
		File:      "lapigo.yaml",
		Pos:       source.Pos{Line: 8, Column: 7},
		EndColumn: 8,
		Message:   `primary key "a" has type "float", which may not be a sort key`,
		Hint: "float values include NaN and Infinity, which a JSON-encoded cursor cannot carry (spec §3.3 rule 4); " +
			"with no `sort:` written, `list` pages by the primary key, `-a` (spec §3.3)\n" +
			"give `a` a sortable type, declare an explicit `sort:` that ends in another unique field, or list `endpoints:` without `list`",
	}
	if len(diags) != 1 || diags[0] != want {
		t.Errorf("diagnostics =\n%+v\nwant exactly:\n%+v", diags, want)
	}
}
