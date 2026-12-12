package validate

import (
	"fmt"
	"strings"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
)

// validatePrimaryKey reports the two rules a primary key is held to by the
// endpoints its entity declares: `create` needs a key the generator can mint
// (validateCreateKey), and `get`, `update` and `delete` need one a URL path can
// carry (validateAddressableKey). They are independent, and so is the sort
// rule of sort.go: a key that breaks several is reported once for each, at the
// same span, each with the fix that is its own.
func validatePrimaryKey(e *ir.Entity, file string, diags *diag.Diagnostics) {
	validateCreateKey(e, file, diags)
	validateAddressableKey(e, file, diags)
}

// validateCreateKey reports the rule that an entity declaring `create` must
// have a plain `uuid` primary key (spec §3.2, §6.5).
//
// Spec §6.5 keeps the primary key out of CreateInput because §3.2 has the
// generator mint it client-side -- but §3.2 mints only uuids, and the DDL
// emits neither IDENTITY nor DEFAULT for any other key type. A bigint or
// string key therefore validated clean and then failed every create with
// SQLSTATE 23502 (a 500); a belongsTo key received a random uuid that
// references no row and failed every create with 23503 (a 409). A schema that
// is valid must not generate an endpoint that fails on every request, so the
// combination is rejected here, at the primary key's own declaration.
//
// Entities that do not list `create` are exempt: nothing has to mint their
// key. Identity keys and client-supplied keys are deferred to phase 1.5
// (issue #76), which is what lifts this restriction.
//
// A belongsTo key is told apart from a plain uuid field by the relation that
// shares its column: internal/parse resolves a belongsTo field's Type to the
// target's primary key type, so a belongsTo onto a uuid key has Type uuid and
// the type alone cannot distinguish it.
func validateCreateKey(e *ir.Entity, file string, diags *diag.Diagnostics) {
	if !e.HasCreate() || e.PK == nil {
		return
	}
	pk := e.PK
	d := diag.Diagnostic{
		Severity:  diag.Error,
		File:      file,
		Pos:       pk.Name.Pos,
		EndColumn: pk.Name.End.Column,
	}
	rel := relationOf(e, pk)
	switch {
	case rel != nil:
		d.Message = fmt.Sprintf("primary key %q of entity %q must be a plain uuid field, not a belongsTo, because %q declares `create`",
			pk.Name.Value, e.Name, e.Name)
		d.Hint = fmt.Sprintf("phase 1 mints a random uuid for the key of a created row, which would reference no row of %q (spec §3.2); "+
			"use a plain `type: uuid` key, or list `endpoints:` without `create` (client-supplied keys are tracked in #76)",
			rel.Target.Name)
	case pk.Type != ir.FieldTypeUUID:
		d.Message = fmt.Sprintf("primary key %q of entity %q must be of type uuid, because %q declares `create`",
			pk.Name.Value, e.Name, e.Name)
		d.Hint = "phase 1 mints primary keys client-side, and only for uuid (spec §3.2); use `type: uuid`, " +
			"or list `endpoints:` without `create` (identity and client-supplied keys are tracked in #76)"
	default:
		return
	}
	diags.Add(d)
}

// validateAddressableKey reports that a primary key of type `json` cannot be
// the key of an entity that declares `get`, `update` or `delete` (spec §6.9.1).
//
// Those three endpoints name the row by the primary key in the URL path
// (`/articles/{id}`), and §6.9.4 gives a json value no form outside a request
// body: it is not filterable, and a path segment has no spelling for it. The
// schema validated clean and Generate could not emit the handler (spec §13,
// 2026-12-12; issue #29); "reject, never interpret" (§5.6) says the author is
// told here, at the key, rather than the generator picking a spelling.
//
// `list` and `create` are not part of this rule. `create` is rejected for a
// json key by the uuid rule above; `list` is rejected for it by the sort rule
// only when `sort:` is omitted, because the parser then synthesizes `[-<pk>]`
// (spec §3.3, §3.4). With an explicit `sort:` that ends in another unique
// field, a json key with `list` alone is valid (pk_json_list_explicit_sort_ok).
// The three rules are independent, and each is reported when it applies:
// pk_json_list_get, pk_json_list_get_default_sort and pk_json_create_get pin
// that neither `list` nor `create` switches this one off.
//
// A belongsTo primary key has no type of its own (internal/parse resolves it
// from the target's, so its Type is json when the root key is), so the
// diagnostic names the key the type comes from, as validateSynthesizedSortKey
// does (issue #103), and tells the author to retype that one.
//
// The hint names exactly the endpoints the entity declares, so that "list
// `endpoints:` without them" is a complete instruction rather than a lookup.
func validateAddressableKey(e *ir.Entity, file string, diags *diag.Diagnostics) {
	if e.PK == nil || e.PK.Type != ir.FieldTypeJSON {
		return
	}
	var declared []string
	if e.HasGet() {
		declared = append(declared, "`get`")
	}
	if e.HasUpdate() {
		declared = append(declared, "`update`")
	}
	if e.HasDelete() {
		declared = append(declared, "`delete`")
	}
	if len(declared) == 0 {
		return
	}
	pk := e.PK
	message := fmt.Sprintf("primary key %q of entity %q has type %q, which no URL path can carry",
		pk.Name.Value, e.Name, pk.Type.String())
	fix := fmt.Sprintf("give `%s` a scalar type", pk.Name.Value)
	if rel := relationOf(e, pk); rel != nil {
		if src, srcEntity := rootPrimaryKey(rel); src != nil {
			message = fmt.Sprintf("primary key %q of entity %q is a belongsTo; its type %q comes from primary key %q of entity %q, which no URL path can carry",
				pk.Name.Value, e.Name, pk.Type.String(), src.Name.Value, srcEntity.Name)
			fix = fmt.Sprintf("a belongsTo has no type to give: give the primary key `%s` of entity `%s` a scalar type",
				src.Name.Value, srcEntity.Name)
		}
	}
	diags.Add(diag.Diagnostic{
		Severity:  diag.Error,
		File:      file,
		Pos:       pk.Name.Pos,
		EndColumn: pk.Name.End.Column,
		Message:   message,
		Hint: "a primary key travels in the path of `get`, `update` and `delete` (spec §6.9.1), and a json value has no form there (spec §6.9.4)\n" +
			fix + ", or list `endpoints:` without " + joinAnd(declared),
	})
}

// joinAnd renders a non-empty list the way prose does: "a", "a and b",
// "a, b and c".
func joinAnd(items []string) string {
	if len(items) == 1 {
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// relationOf returns the belongsTo relation whose foreign-key column is f's,
// or nil when f is not a relation field.
func relationOf(e *ir.Entity, f *ir.Field) *ir.Relation {
	for i := range e.Relations {
		if e.Relations[i].Column == f.Column {
			return &e.Relations[i]
		}
	}
	return nil
}
