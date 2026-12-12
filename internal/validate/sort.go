package validate

import (
	"fmt"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
)

// validateSort applies spec §3.3 rules 2-5 to e's declared sort. Rule 1
// ("one direction for the whole spec") is internal/parse's job and already
// enforced before this package ever runs: ir.SortSpec has exactly one Desc
// field for the whole spec, so by the time an *ir.Schema exists there is no
// per-key direction left for a later validator to even compare (see
// internal/parse/sort.go's buildSortSpec doc comment, which spells out why
// that check cannot be deferred here).
func validateSort(e *ir.Entity, file string, diags *diag.Diagnostics) {
	keys := e.Sort.Keys
	for i, k := range keys {
		validateSortKeyEligibility(e, k, file, diags)
		if i == len(keys)-1 {
			validateSortKeyUniqueness(e, k, file, diags)
		}
		validateSortKeyMutability(e, k, file, diags)
	}
}

// validateSortKeyEligibility reports spec §3.3 rules 3 and 4 for one sort
// key: no sort key may be nullable, decimal, float or json. The eligibility
// decision itself is *ir.Field.IsSortEligible -- not reimplemented here.
// This function only turns a non-empty reason into a positioned diagnostic
// whose wording and hint are tailored to which rule fired, checked in the
// same order IsSortEligible itself checks them (nullability before type), so
// the branch taken here always matches the reason IsSortEligible actually
// returned.
//
// A key lapigo synthesized -- the `[-<pk>]` an entity gets when it omits
// `sort:` (spec §3.3) -- has no span: nothing was written for a diagnostic to
// blame, and one with no line and no caret, whose hint says to "remove the key
// from `sort`", tells the author to delete something they never wrote (issue
// #85). That case is validateSynthesizedSortKey's.
func validateSortKeyEligibility(e *ir.Entity, k ir.SortKey, file string, diags *diag.Diagnostics) {
	f := k.Field
	if f.IsSortEligible() == "" {
		return
	}
	if !k.Span.Start.IsValid() {
		validateSynthesizedSortKey(e, k, file, diags)
		return
	}
	d := diag.Diagnostic{Severity: diag.Error, File: file, Pos: k.Span.Start, EndColumn: k.Span.End.Column}
	switch {
	case f.Nullable:
		d.Message = fmt.Sprintf("sort key %q must not be nullable", f.Name.Value)
		d.Hint = fmt.Sprintf("mark `%s` `required: true`, or remove it from `sort` (spec §3.3 rule 3)", f.Name.Value)
	case f.Type == ir.FieldTypeDecimal, f.Type == ir.FieldTypeFloat:
		d.Message = fmt.Sprintf("sort key %q has type %q, which may not be a sort key", f.Name.Value, f.Type.String())
		d.Hint = fmt.Sprintf("%s; remove `%s` from `sort` (spec §3.3 rule 4)", unsortableTypeReason(f.Type), f.Name.Value)
	case f.Type == ir.FieldTypeJSON:
		d.Message = fmt.Sprintf("sort key %q has type %q, which may not be a sort key", f.Name.Value, f.Type.String())
		d.Hint = fmt.Sprintf("%s (spec §3.4); remove `%s` from `sort`", unsortableTypeReason(f.Type), f.Name.Value)
	default:
		// IsSortEligible found some other reason. Every FieldType this
		// package's callers can actually produce is covered by one of the
		// cases above (internal/parse never resolves an out-of-range
		// FieldType), so this branch cannot be reached from a real schema
		// -- it exists so a non-empty reason is never silently dropped on
		// the floor if that ever stops being true (see
		// ir.Field.IsSortEligible's own default case and its test,
		// TestField_IsSortEligible_UnknownTypeHasNoDefaultBranch, for the
		// defect this defends against on the ir side).
		d.Message = fmt.Sprintf("sort key %q may not be used: %s", f.Name.Value, f.IsSortEligible())
		d.Hint = fmt.Sprintf("remove `%s` from `sort`", f.Name.Value)
	}
	diags.Add(d)
}

// unsortableTypeReason says why a field of type t may not be a sort key (spec
// §3.3 rule 4, §3.4), in the words the written-key and the synthesized-key
// diagnostics share. It carries no citation and no advice: each caller adds
// the ones that fit what the author actually wrote.
func unsortableTypeReason(t ir.FieldType) string {
	switch t {
	case ir.FieldTypeDecimal:
		return "decimal values are not safely comparable through a JSON-encoded cursor"
	case ir.FieldTypeFloat:
		return "float values include NaN and Infinity, which a JSON-encoded cursor cannot carry"
	case ir.FieldTypeJSON:
		return "json fields are neither sortable nor filterable"
	default:
		return t.String() + " values may not be sort keys"
	}
}

// validateSynthesizedSortKey reports a synthesized `[-<pk>]` whose primary key
// is not a legal sort key (spec §3.3 rule 4; issue #85). The diagnostic blames
// the primary key's own declaration, the only thing the author wrote that
// causes it, and its hint names the three real fixes: a sortable key type, an
// explicit `sort:` ending in another unique field, or no `list` endpoint.
// The key is quoted with its `-` unconditionally: a synthesized sort is
// always descending (internal/parse sets SortSpec.Desc with it), so there is
// no ascending form to name.
//
// When the primary key is a belongsTo it has no type to give: its Type is the
// target's, so the diagnostic names the primary key that type comes from
// (entity and field, through a chain of belongsTo keys) instead (issue #103).
//
// An entity without `list` is not checked at all: nothing is paginated, so no
// cursor is ever built from the key, and rejecting the schema would refuse a
// valid read-by-id API for a rule that does not apply to it. The sort stays in
// the IR (the DDL's index derives from it, spec §7.2); only its eligibility is
// not enforced.
//
// Only the type cases of IsSortEligible can reach here: a primary key is never
// nullable (internal/parse sets `Nullable = !required && !pk`), and the
// default of unsortableTypeReason is the same unreachable guard
// validateSortKeyEligibility has.
func validateSynthesizedSortKey(e *ir.Entity, k ir.SortKey, file string, diags *diag.Diagnostics) {
	if !e.HasList() {
		return
	}
	f := k.Field
	citation := "(spec §3.3 rule 4)"
	if f.Type == ir.FieldTypeJSON {
		citation = "(spec §3.4)"
	}
	message := fmt.Sprintf("primary key %q has type %q, which may not be a sort key", f.Name.Value, f.Type.String())
	fix := fmt.Sprintf("give `%s` a sortable type", f.Name.Value)
	if rel := relationOf(e, f); rel != nil {
		// A belongsTo primary key has no type of its own: internal/parse
		// resolved f.Type from the target's key (issue #103). Telling the
		// author to retype `f` would send them to a field with no `type:` to
		// change, so blame the key the type comes from.
		if src, srcEntity := rootPrimaryKey(rel); src != nil {
			message = fmt.Sprintf("primary key %q is a belongsTo; its type %q comes from primary key %q of entity %q and may not be a sort key",
				f.Name.Value, f.Type.String(), src.Name.Value, srcEntity.Name)
			fix = fmt.Sprintf("a belongsTo has no type to give: give the primary key `%s` of entity `%s` a sortable type",
				src.Name.Value, srcEntity.Name)
		}
	}
	diags.Add(diag.Diagnostic{
		Severity:  diag.Error,
		File:      file,
		Pos:       f.Name.Pos,
		EndColumn: f.Name.End.Column,
		Message:   message,
		Hint: fmt.Sprintf(
			"%s %s; with no `sort:` written, `list` pages by the primary key, `-%s` (spec §3.3)\n"+
				"%s, declare an explicit `sort:` that ends in another unique field, or list `endpoints:` without `list`",
			unsortableTypeReason(f.Type), citation, f.Name.Value, fix),
	})
}

// rootPrimaryKey follows a belongsTo primary key to the plain field whose
// type it carries and returns that field with the entity declaring it. A
// primary key may itself be a belongsTo onto another entity's belongsTo key
// (internal/parse resolves the chain, and rejects a cycle of them), so one hop
// is not always the end: the field an author can actually retype is the last.
// It returns nil when a target has no primary key, which a schema that got
// this far does not have (the belongsTo's type could not have been resolved).
func rootPrimaryKey(rel *ir.Relation) (*ir.Field, *ir.Entity) {
	for {
		target := rel.Target
		if target == nil || target.PK == nil {
			return nil, nil
		}
		next := relationOf(target, target.PK)
		if next == nil {
			return target.PK, target
		}
		rel = next
	}
}

// validateSortKeyUniqueness reports spec §3.3 rule 2: the last sort key must
// resolve from `pk: true` or `unique: true`. Checked only for the last
// element of e.Sort.Keys -- the constraint exists for the tiebreaker a
// keyset scan needs, not for every key in the spec.
//
// This is the rule spec §4.1's worked example documents byte for byte;
// TestValidate_Golden/sort_key_not_unique reproduces it exactly.
func validateSortKeyUniqueness(e *ir.Entity, k ir.SortKey, file string, diags *diag.Diagnostics) {
	f := k.Field
	if f.PK || f.Unique {
		return
	}
	pos, end := k.Span.Start, k.Span.End
	sign := ""
	if e.Sort.Desc {
		sign = "-"
	}
	pkName := ""
	if e.PK != nil {
		pkName = e.PK.Column
	}
	diags.Add(diag.Diagnostic{
		Severity:  diag.Error,
		File:      file,
		Pos:       pos,
		EndColumn: end.Column,
		Message:   fmt.Sprintf("sort key %q is not unique", f.Name.Value),
		Hint: fmt.Sprintf(
			"the last sort key must be unique; add a second key such as `%s%s`,\nor mark `%s` unique",
			sign, pkName, f.Name.Value),
	})
}

// validateSortKeyMutability reports spec §3.3 rule 5: a mutable sort key is
// a warning, not an error -- a row whose sort value changes can move
// relative to a live cursor, which is inherent to keyset pagination, not a
// defect the schema author needs to fix before generating (diag.Diagnostics
// treats a Warning-only accumulator as usable: see diag.Diagnostics.Err's
// doc comment).
//
// A field is treated as non-mutable -- and so exempt from this warning --
// only when nothing the generated API can ever change about its value once
// the row exists: its own primary key (never part of CreateInput or
// UpdateInput, and never reassigned by a client), a `readonly:` field (never
// accepted from a request at all, spec §3.1), or an `immutable:` field
// (accepted on create, rejected on update, spec §3.1).
//
// A field carrying only `default:` is deliberately NOT exempt. `default:`
// means "supplied at insert when the request omits it" (spec §3.1/§6.5,
// decided in #16) -- it says nothing about UpdateInput, so a defaulted field
// such as `status: { default: draft }` is settable on every update like any
// other field. Its value can therefore change after the row is created,
// which is exactly what rule 5 exists to warn about: pair `default:` with
// `immutable: true` (as `created_at` typically is) or `readonly: true` if
// the field must never move once set, and the warning above disappears
// through that exemption instead of this one.
//
// PK and ReadOnly are added here (the task brief names only `immutable:
// true`) because both make a field client-immutable through the same §6.5
// input-projection mechanism as `immutable:`, and omitting them would warn
// on every plain `-id` tiebreaker -- the single most common last sort key
// in the whole format.
func validateSortKeyMutability(e *ir.Entity, k ir.SortKey, file string, diags *diag.Diagnostics) {
	f := k.Field
	if f.PK || f.ReadOnly || f.Immutable {
		return
	}
	pos, end := k.Span.Start, k.Span.End
	diags.Add(diag.Diagnostic{
		Severity:  diag.Warning,
		File:      file,
		Pos:       pos,
		EndColumn: end.Column,
		Message:   fmt.Sprintf("sort key %q may change after the row is created", f.Name.Value),
		Hint: fmt.Sprintf(
			"a row whose sort value changes can move relative to a live cursor; this is inherent to keyset "+
				"pagination and does not block generation. Mark `%s` `immutable: true` if its value must never "+
				"change once set (spec §3.3 rule 5)",
			f.Name.Value),
	})
}
