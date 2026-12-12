package gen

import (
	"fmt"
	"strings"

	"github.com/cdhdt/lapigo/internal/ir"
)

// The store's delete concern: one <entity>_delete.go per entity that declares
// `delete` (step 7 plan, A.2, task 7). It has no fixed file.
//
// Delete is `DELETE ... RETURNING` run in a transaction, so that BeforeDelete
// and AfterDelete are in it and the row they hand to AfterDelete is the one
// the statement removed (spec §6.3). An entity with a `version:` field takes
// the caller's If-Match as a predicate of the statement; no row is then a
// version conflict, and no row without a predicate is not-found (plan B.6).

var storeDeleteConcern = storeConcern{
	Name:       "delete",
	PlanEntity: planStoreDeleteEntity,
	Declared:   storeDeleteDeclared,
	Pending:    storeDeletePending,
}

// storeDeleteEntityData is what templates/store_delete.tmpl's
// entity_delete.go renders. Every decision is made here, in Go (spec §5.1):
// the template substitutes names, statements and quoted literals.
type storeDeleteEntityData struct {
	fileData

	// GoName is the entity's Go name; StoreType and ScanFunc are the names
	// <entity>_store.go declares.
	GoName    string
	StoreType string
	ScanFunc  string

	// PKType is the type of Delete's id parameter, as package store writes it.
	// NormalizeKey is true for a timestamp or a date key, which Delete
	// converts to UTC once, before anything uses it (plan B.11): BeforeDelete
	// and the statements are then given the one key, and the hook reads the
	// row that is deleted.
	PKType       string
	NormalizeKey bool

	// HasVersion is true when the entity has a `version:` field, in which case
	// Delete takes an ifMatch parameter of type *VersionType (nil meaning
	// `If-Match: *`) and has a second statement, VersionedSQL, with the
	// predicate. SQL and VersionedSQL are raw string literals.
	HasVersion   bool
	VersionType  string
	SQL          string
	VersionedSQL string

	// ErrFormat is the Go string literal of the format every error of the
	// method is wrapped with ("article delete: %w"); LogMessage that of the
	// log record of a panicking AfterDeleteCommitted and EntityLiteral that of
	// the entity's name, its one attribute.
	ErrFormat     string
	LogMessage    string
	EntityLiteral string

	// Copies are the members of the model that the copy handed to
	// AfterDeleteCommitted must rebuild, in declaration order: each shares
	// memory with the row Delete returns unless it is copied. It is the list
	// Create and Update use (committedCopies).
	Copies []storeCreateCopy
}

// planStoreDeleteEntity plans <entity>_delete.go for an entity that declares
// `delete`.
func planStoreDeleteEntity(e *ir.Entity, modulePath string) ([]OutputFile, error) {
	if !e.HasDelete() {
		return nil, nil
	}

	// The key's own import: pgtype for a uuid, time for a date. The hooks
	// package is not named here -- the hooks are reached through
	// s.hooksOrNoop() -- and nothing but the key's type brings a field-type
	// import (the statement text is a string, and the version is an int). The
	// copy the committed hook is given is Create's (committedCopies): a
	// decimal member names math/big, a json one slices.
	copies := committedCopies(e)
	base := []string{"context", "errors", "fmt", "log/slog", pgxImport, modelImportPath(modulePath)}
	for _, c := range copies {
		if c.Numeric {
			base = append(base, "math/big")
		}
		if c.JSON {
			base = append(base, "slices")
		}
	}
	imports, err := storeImportsFor([]*ir.Field{e.PK}, base...)
	if err != nil {
		return nil, fmt.Errorf("gen: entity %q delete: %w", e.Name, err)
	}

	data := storeDeleteEntityData{
		fileData: fileData{Package: packageStore, Imports: imports, Entity: e},
		GoName:   e.GoName,
		PKType:   storeGoType(e.PK),
		// The entity's name is a format-string operand, so a percent sign in
		// it would be read as a verb. The identifier grammar has none;
		// doubling it keeps that from being the only thing that says so.
		ErrFormat:     goString(strings.ReplaceAll(e.Name, "%", "%%") + " delete: %w"),
		LogMessage:    goString("after delete committed hook panicked"),
		EntityLiteral: goString(e.Name),
		Copies:        copies,
	}
	data.StoreType, data.ScanFunc, _ = storeTypeIdents(e.GoName)
	// Every time.Time the store binds is bound in UTC (plan B.11, spec §7.5 as
	// amended), the key included: pgx encodes a date from the zone of the
	// value it is given. The key is converted once, at the top, and not where
	// each statement binds it: BeforeDelete is handed the key too, and a hook
	// that looks the row up with the caller's own value would read another
	// calendar day than the one the statement deletes.
	data.NormalizeKey = e.PK.Type == ir.FieldTypeTimestamp || e.PK.Type == ir.FieldTypeDate

	head := "DELETE FROM " + sqlIdent(e.Table)
	where := " WHERE " + sqlIdent(e.PK.Column) + " = $1"
	returning := " RETURNING " + selectColumns(e)
	if data.SQL, err = goRawString(head + where + returning); err != nil {
		return nil, fmt.Errorf("entity %q delete: %w", e.Name, err)
	}
	if e.Version != nil {
		data.HasVersion = true
		data.VersionType = e.Version.ValueGoType()
		predicate := " AND " + sqlIdent(e.Version.Column) + " = $2"
		if data.VersionedSQL, err = goRawString(head + where + predicate + returning); err != nil {
			return nil, fmt.Errorf("entity %q delete: %w", e.Name, err)
		}
	}

	return []OutputFile{{
		Path:     storeEntityFilePath(e, "delete"),
		Package:  packageStore,
		Imports:  imports,
		Template: "store/entity_delete.go",
		Data:     data,
	}}, nil
}

// storeDeleteDeclared is what the delete concern's template emits for s (spec
// §5.6 as completed by the step 7 plan, B.3): the Delete method of each entity
// that declares `delete`. `version:` changes its signature, not the set.
func storeDeleteDeclared(s *ir.Schema) []string {
	var out []string
	for _, e := range s.Entities {
		if e.HasDelete() {
			storeType, _, _ := storeTypeIdents(e.GoName)
			out = append(out, storeType+".Delete")
		}
	}
	return out
}

// storeDeletePending is what spec §5.6 predicts for the delete concern and no
// template emits yet: nothing, now that Delete is written.
func storeDeletePending(*ir.Schema) []string { return nil }
