package validate

import (
	"fmt"
	"strings"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
)

// reservedQueryParamHint is the reserved-names clause shared by every
// diagnostic validateFilterReservedNames renders, built once from
// ir.ReservedQueryParams so wording stays in sync when that list grows
// (spec §6.9.4 promises it will, once step 8 lands the rest of the query
// contract) instead of being retyped here.
var reservedQueryParamHint = func() string {
	quoted := make([]string, len(ir.ReservedQueryParams))
	for i, name := range ir.ReservedQueryParams {
		quoted[i] = "`" + name + "`"
	}
	return strings.Join(quoted, " and ")
}()

// validateFilters reports spec §3.4: json fields are neither sortable nor
// filterable. Sort-key eligibility for json is already covered by
// validateSortKeyEligibility, through Field.IsSortEligible; this is the
// filter half of the same rule -- IsSortEligible does not apply to Filters
// at all (it is a sort-key question, per its own doc comment: "It does not
// check uniqueness: that constraint applies to the last key of a SortSpec,
// not to every field the spec touches"), so this check is written directly
// against Field.Type rather than through it.
//
// The diagnostic is positioned at Filter.Span -- the `filters:` list entry
// itself, not the filtered field's `fields:` declaration. An earlier
// revision had no span on ir.Filter at all and pointed here at the field's
// own Name instead, which is a real position but the wrong line whenever
// `filters:` sits apart from `fields:` in the file (spec §2.2's own account
// of why this was worth fixing).
//
// A field can fail both this check and validateFilterReservedNames' at once
// only if a json field were also named "limit"/"after", which would still
// report two diagnostics on the same `filters:` entry -- json's own case
// does not `continue` past the reserved-name check for that reason; each
// check is independent and reports whatever it finds.
func validateFilters(e *ir.Entity, file string, diags *diag.Diagnostics) {
	for _, filt := range e.Filters {
		f := filt.Field
		if f.Type != ir.FieldTypeJSON {
			continue
		}
		diags.Add(diag.Diagnostic{
			Severity:  diag.Error,
			File:      file,
			Pos:       filt.Span.Start,
			EndColumn: filt.Span.End.Column,
			Message:   fmt.Sprintf("field %q has type \"json\" and may not be used as a filter", f.Name.Value),
			Hint:      fmt.Sprintf("json fields are neither sortable nor filterable (spec §3.4); remove `%s` from `filters`", f.Name.Value),
		})
	}
}

// ListQueryMember is one member of an entity's generated <E>ListQuery that the
// query has of its own, whatever the schema filters on, and what it is for.
type ListQueryMember struct {
	// Name is the Go identifier of the struct member.
	Name string
	// Role says what the member is, in the words of the diagnostic and of
	// internal/gen's own refusal: "the page size".
	Role string
}

// listQueryFixedMembers is what the store's list template declares on every
// <E>ListQuery besides one pointer per filter (templates/store_list.tmpl). A
// filter is a member named after its field's Go name, so a filter whose Go
// name is one of these would declare the member twice.
//
// It is a table here, not read off the template, because this package cannot
// see the templates; the link is a test, as for every other fixed set of §5.6:
// internal/gen's TestListQueryFixedMembers_EqualWhatTheTemplateRenders renders
// the fixture matrix, reads the members of every <E>ListQuery that is not a
// filter back out of the output, and fails when this table and that output
// differ in either direction, and
// TestGenerate_RefusesAFilterNamedAfterAListQueryMember holds Generate's own
// (position-less) refusal to the same table.
var listQueryFixedMembers = []ListQueryMember{
	{Name: "Limit", Role: "the page size"},
	{Name: "After", Role: "the page cursor"},
}

// ListQueryFixedMembers returns a copy of the members every <E>ListQuery has of
// its own, in declaration order. Exported for internal/gen's tests, which hold
// the table to the template and to Generate.
func ListQueryFixedMembers() []ListQueryMember {
	return append([]ListQueryMember(nil), listQueryFixedMembers...)
}

// validateFilterListQueryMembers reports issue #115: a filter of an entity that
// lists is a member of its <E>ListQuery named after the field's Go name
// (`limit_`, `Limit` and `lImit` are all `Limit`), and Limit and After are the
// members the query already has. Without this, only Generate refused it, late
// and without a position.
//
// An entity with no `list` has no ListQuery and nothing to collide in: its
// filters are legal whatever they are called. A filter whose wire name is
// already reserved for pagination (validateFilterReservedNames) is not
// reported a second time: `limit` is Limit, and the one rename that fixes the
// wire name fixes the member too.
//
// Like validateFilterReservedNames, the diagnostic blames Filter.Span, the
// `filters:` entry.
func validateFilterListQueryMembers(e *ir.Entity, file string, diags *diag.Diagnostics) {
	if !e.HasList() {
		return
	}
	query := e.GoName + "ListQuery"
	for _, filt := range e.Filters {
		f := filt.Field
		if ir.IsReservedQueryParam(f.Column) {
			continue
		}
		for _, m := range listQueryFixedMembers {
			if f.GoName != m.Name {
				continue
			}
			diags.Add(diag.Diagnostic{
				Severity:  diag.Error,
				File:      file,
				Pos:       filt.Span.Start,
				EndColumn: filt.Span.End.Column,
				Message:   fmt.Sprintf("filter %q would be member %q of list query type %q, which is %s", f.Name.Value, m.Name, query, m.Role),
				Hint: fmt.Sprintf("%s's own members are %s; rename the field so its Go name is neither, or remove `%s` from `filters` (spec §5.6)",
					query, listQueryMemberWords(), f.Name.Value),
			})
		}
	}
}

// listQueryMemberWords renders listQueryFixedMembers for a hint: "Limit (the
// page size) and After (the page cursor)".
func listQueryMemberWords() string {
	words := make([]string, len(listQueryFixedMembers))
	for i, m := range listQueryFixedMembers {
		words[i] = fmt.Sprintf("%s (%s)", m.Name, m.Role)
	}
	return strings.Join(words, " and ")
}

// validateFilterReservedNames reports spec §6.9.4: a filter whose wire name
// -- Field.Column, per §6.9.2's "one vocabulary, used everywhere a field is
// named on the wire" -- is "limit" or "after" would be shadowed by
// pagination, which reserves both as query-parameter names. §5.6's posture
// is reject, never mangle, so this is a validator error, not a silent
// rename.
//
// The check runs against f.Column, never f.Name.Value: a scalar field's
// Column equals its declared name (internal/parse/field.go), so the two
// coincide there, but a `belongsTo` field's Column is its name plus "_id"
// (internal/parse/relation.go's `Column: name.Value + "_id"`) -- a relation
// named "limit" or "after" yields "limit_id"/"after_id" and is fine. Using
// f.Name.Value here would reject that legal schema.
//
// Like validateFilters above, the diagnostic blames Filter.Span -- the
// `filters:` list entry -- not the field's own `fields:` declaration.
func validateFilterReservedNames(e *ir.Entity, file string, diags *diag.Diagnostics) {
	for _, filt := range e.Filters {
		f := filt.Field
		if !ir.IsReservedQueryParam(f.Column) {
			continue
		}
		diags.Add(diag.Diagnostic{
			Severity:  diag.Error,
			File:      file,
			Pos:       filt.Span.Start,
			EndColumn: filt.Span.End.Column,
			Message:   fmt.Sprintf("filter %q has wire name %q, which is reserved for pagination", f.Name.Value, f.Column),
			Hint:      fmt.Sprintf("%s are reserved query-parameter names for pagination (spec §6.9.4); remove `%s` from `filters`", reservedQueryParamHint, f.Name.Value),
		})
	}
}
