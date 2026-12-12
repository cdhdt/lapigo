package validate

import (
	"fmt"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
)

// validatePrimaryKey reports the rule that an entity declaring `create` must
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
func validatePrimaryKey(e *ir.Entity, file string, diags *diag.Diagnostics) {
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
