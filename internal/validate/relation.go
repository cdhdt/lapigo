package validate

import (
	"fmt"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
)

// validateRelations reports the semantic rules that need the whole entity's
// resolved relations: `on_delete: set_null` on a non-nullable relation, which
// needs the DDL the emitter will produce from it, and a target whose primary
// key is an enum.
//
// The second is a decision of spec §13 (2026-12-12, issue #114). A foreign key
// takes its type from the target's key, and an enum's Go type is declared once,
// in package model, for the field that owns the values -- the foreign key would
// need the validation, the cursor member and the Optional of a type it does not
// declare, in every package that names it. Phase 1 rejects the combination
// rather than generate a half of it; an enum primary key itself stays legal.
// A relation whose target's key is itself a belongsTo onto an enum key is
// caught the same way: the resolved key's Type is the enum.
//
// The DDL emits the FK clause the schema asked for -- a NOT NULL column with
// ON DELETE SET NULL is accepted by Postgres at migration time and then fails
// on every delete of a referenced row ("null value in column ... violates
// not-null constraint"), surfacing as a 500 from generated code the schema
// itself made unsatisfiable. That is exactly the class of latent runtime bug
// this package exists to make unexpressible, so the combination is rejected
// at generation time, at the relation's own declaration.
//
// The diagnostic blames Relation.NameSpan -- the `fields:` entry that declares
// the relation -- because ir.Relation carries no span for the `on_delete:`
// value itself (spec §2.2's IR has NameSpan and TargetSpan only), and the
// declaration is where a reader fixes either side of the contradiction.
func validateRelations(e *ir.Entity, file string, diags *diag.Diagnostics) {
	for _, rel := range e.Relations {
		if rel.Target != nil && rel.Target.PK != nil && rel.Target.PK.Type == ir.FieldTypeEnum {
			diags.Add(diag.Diagnostic{
				Severity:  diag.Error,
				File:      file,
				Pos:       rel.TargetSpan.Start,
				EndColumn: rel.TargetSpan.End.Column,
				Message: fmt.Sprintf("relation %q of entity %q targets %q, whose primary key %q is an enum",
					rel.Name, e.Name, rel.Target.Name, rel.Target.PK.Name.Value),
				Hint: fmt.Sprintf("phase 1 generates no foreign key to an enum primary key (issue #114, spec §13): "+
					"give %q a uuid, string, int or bigint primary key, or declare %q as a plain `type: enum` field with the same values",
					rel.Target.Name, rel.Name),
			})
		}
		if rel.OnDelete != "SET NULL" || rel.Nullable {
			continue
		}
		diags.Add(diag.Diagnostic{
			Severity:  diag.Error,
			File:      file,
			Pos:       rel.NameSpan.Start,
			EndColumn: rel.NameSpan.End.Column,
			Message:   fmt.Sprintf("relation %q of entity %q is not nullable but declares on_delete: set_null", rel.Name, e.Name),
			Hint: "ON DELETE SET NULL cannot null a NOT NULL column: the migration applies, then every delete " +
				"of a referenced row fails. Make the relation optional, or use on_delete: restrict or cascade",
		})
	}
}
