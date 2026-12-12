package validate

import (
	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
)

// This file is the store package's share of spec §5.6: the row it has in the
// fixed-name table (storeFixedRow) and the identifiers the generator derives
// from each entity (storePackageDecls), so that the store is compared the way
// model and hooks are.
//
// Every fixed name of the store is conditional. The store renders nothing for a
// schema with no entity, which is the schema internal/gen's
// TestFixedNames_MatchWhatAnEmptySchemaRenders renders to read a row's
// unconditional names off the templates, and each concern's fixed file is
// emitted only when some entity needs it (store.go, then sql.go, write.go,
// list.go, cursor.go and uuid.go). A schema-derived name is a collision with a
// fixed one only when the generator declares that one, so each carries the
// condition it is declared under -- the "Only when" column of spec §5.6's
// table -- stated here from the ir predicates the generator's own conditions
// are written from. internal/gen's TestStoreFixedNames_EqualWhatTheTemplatesRender
// holds each to the output, over the fixture matrix and over every subset of
// the five endpoints, in both directions.

// storeFixedRow is the store's row of fixedPackages.
//
// The names are the ones the five concerns declare outside an entity (step 7
// plan, B.3), restated from internal/gen's cursor.go (cursorFixedNames,
// cursorUUIDName, cursorTimeName), store_core.go, store_list.go and
// store_create.go; the methods of sqlBuilder are not here, as no method is
// (fixedPackage's doc comment).
var storeFixedRow = fixedPackage{
	name: "store",
	conditional: []conditionalName{
		// store.go, always when there is an entity.
		{"DB", anyEntity},
		{"ErrNotFound", anyEntity},
		{"queryTimeout", anyEntity},
		// sql.go, when some entity builds a statement at run time.
		{"sqlBuilder", someEntity(builtsStatements)},
		// write.go, when some entity writes.
		{"ErrConflict", someEntity((*ir.Entity).HasWrite)},
		{"ErrInvalidValue", someEntity((*ir.Entity).HasWrite)},
		{"ErrVersionConflict", someEntity((*ir.Entity).HasWrite)},
		{"mapWriteError", someEntity((*ir.Entity).HasWrite)},
		// list.go, when some entity lists.
		{"DefaultLimit", someEntity((*ir.Entity).HasList)},
		{"ErrInvalidQuery", someEntity((*ir.Entity).HasList)},
		{"MaxLimit", someEntity((*ir.Entity).HasList)},
		// uuid.go, when some entity creates.
		{"newUUID", someEntity((*ir.Entity).HasCreate)},
		// cursor.go, when some entity lists (spec §7.4)...
		{"ErrInvalidCursor", someEntity((*ir.Entity).HasList)},
		{"cursorEnvelope", someEntity((*ir.Entity).HasList)},
		{"cursorFormatVersion", someEntity((*ir.Entity).HasList)},
		{"decodeCursorKeys", someEntity((*ir.Entity).HasList)},
		{"encodeCursor", someEntity((*ir.Entity).HasList)},
		// ... and its strict wire types, when a listing entity sorts on a uuid,
		// or on a timestamp or a date.
		{"cursorTime", someListingSortKey(isTimeKey)},
		{"cursorUUID", someListingSortKey(isUUIDKey)},
	},
	conditionalFiles: []conditionalName{
		{"store.go", anyEntity},
		{"sql.go", someEntity(builtsStatements)},
		{"write.go", someEntity((*ir.Entity).HasWrite)},
		{"list.go", someEntity((*ir.Entity).HasList)},
		{"uuid.go", someEntity((*ir.Entity).HasCreate)},
		{"cursor.go", someEntity((*ir.Entity).HasList)},
	},
}

// anyEntity is the condition of what the store declares for any schema that has
// an entity.
func anyEntity(schema *ir.Schema) bool { return len(schema.Entities) > 0 }

// someEntity returns the condition "some entity of the schema satisfies has".
func someEntity(has func(*ir.Entity) bool) func(*ir.Schema) bool {
	return func(schema *ir.Schema) bool {
		for _, e := range schema.Entities {
			if has(e) {
				return true
			}
		}
		return false
	}
}

// builtsStatements reports whether e makes the store assemble a statement at
// run time: list its filters, create its column list, update its SET list.
// internal/gen's needsSQLBuilder.
func builtsStatements(e *ir.Entity) bool { return e.HasList() || e.HasCreate() || e.HasUpdate() }

// hasAnyEndpoint reports whether e declares at least one endpoint, that is,
// whether the store has a row of it to scan. internal/gen's hasAnyEndpoint.
func hasAnyEndpoint(e *ir.Entity) bool {
	return e.HasList() || e.HasGet() || e.HasCreate() || e.HasUpdate() || e.HasDelete()
}

// isUUIDKey and isTimeKey say which strict cursor wire type a sort key needs.
func isUUIDKey(k ir.SortKey) bool { return k.Field.Type == ir.FieldTypeUUID }
func isTimeKey(k ir.SortKey) bool {
	return k.Field.Type == ir.FieldTypeTimestamp || k.Field.Type == ir.FieldTypeDate
}

// someListingSortKey returns the condition "an entity that lists has a sort key
// satisfying has".
func someListingSortKey(has func(ir.SortKey) bool) func(*ir.Schema) bool {
	return func(schema *ir.Schema) bool {
		for _, e := range schema.Entities {
			if !e.HasList() {
				continue
			}
			for _, k := range e.Sort.Keys {
				if has(k) {
					return true
				}
			}
		}
		return false
	}
}

// storePackageDecls returns the store package's schema-derived package-level
// declarations, per entity in schema order (methods are not package-level and
// cannot collide with one): its store type `<E>Store`; `scan<E>` when it has an
// endpoint; `<E>ListQuery` and the cursor codec's five names when it lists.
//
// The forms are the generator's own. The cursor names are prefix + E + "Cursor"
// for five lower-case prefixes (internal/gen's cursorIdents), and every other
// name has a fixed affix on one side of E only, so the comparison here is the
// one reportDeclCollisions makes for model and hooks. For every identifier the
// schema grammar admits none of them can meet another entity's, nor a fixed
// name: a Go name is never empty, holds only ASCII letters and digits and never
// begins with a lower-case letter, so the leading lower-case run of a derived
// name is its prefix (scan or one of five), the trailing word its suffix, and E
// what is left between them. That argument is spec §5.6's, and
// internal/gen's TestStoreDerivedNames_NeverCollide runs it over every join of
// up to three hostile words; this comparison is what stands in the way if a
// form is ever added that breaks it, which that test is also positioned to
// catch before a schema does.
//
// internal/gen's TestDerivedNames_EqualWhatTheTemplatesRender holds the set to
// the rendered one, under the same conditions, in both directions.
//
// The store's per-entity files are not here: `<entity>_<concern>.go` always
// holds an underscore and every fixed file of the package does not, so no
// derived file can be a fixed one, and two derived files are one only for one
// (entity, concern) -- a concern holds no underscore -- which the model
// package's file comparison (validateEntityFileNames) already reports,
// case-insensitively, at the entity.
func storePackageDecls(schema *ir.Schema) []packageDecl {
	var decls []packageDecl
	for _, e := range schema.Entities {
		add := func(goName, kind string) {
			decls = append(decls, packageDecl{
				goName: goName, kind: kind, label: e.Name, builtOn: e.GoName,
				pos: e.NameSpan.Start, end: e.NameSpan.End,
			})
		}
		add(e.GoName+"Store", "store type")
		if hasAnyEndpoint(e) {
			add("scan"+e.GoName, "row scanner")
		}
		if e.HasList() {
			add(e.GoName+"ListQuery", "list query type")
			add("fingerprint"+e.GoName+"Cursor", "cursor fingerprint constant")
			add("keys"+e.GoName+"Cursor", "cursor keys type")
			add("decoded"+e.GoName+"Cursor", "decoded cursor type")
			add("encode"+e.GoName+"Cursor", "cursor encoder")
			add("decode"+e.GoName+"Cursor", "cursor decoder")
		}
	}
	return decls
}

// validateStoreNames reports the same collisions in the store package, which
// is a namespace of its own (storePackageDecls).
func validateStoreNames(schema *ir.Schema, file string, diags *diag.Diagnostics) {
	reportDeclCollisions(storePackageDecls(schema), storeCollisionHint, file, diags)
}

const storeCollisionHint = "rename one of them so their generated Go identifiers don't collide: " +
	"the store package declares <Entity>Store and scan<Entity> for every entity with an endpoint, " +
	"and <Entity>ListQuery and the cursor codec's names for every entity that lists (spec §5.6)"
