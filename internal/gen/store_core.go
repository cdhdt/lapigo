package gen

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/cdhdt/lapigo/internal/ddl"
	"github.com/cdhdt/lapigo/internal/ir"
)

// The store's core concern: the files every store carries -- store.go, sql.go,
// write.go and one <entity>_store.go per entity (step 7 plan, A.2, task 1).
//
//   - store.go (always): DB, the interface a store runs its statements
//     against, ErrNotFound and the statement timeout.
//   - sql.go (some entity lists, creates or updates): sqlBuilder, the one
//     place a statement whose text depends on the request is assembled.
//   - write.go (some entity writes): the sentinels a write can fail with and
//     mapWriteError, which turns a driver error into one of them.
//   - <entity>_store.go (every entity): the store type, its connection and
//     hooks accessors, the row scanner and Get.
//
// Spec §6.2 and §6.8, and the step 7 plan's B.2, B.7 to B.9 and B.11, are the
// decisions this concern carries out.

// pgconnImport is pgx's low-level package, named wherever generated code looks
// into a driver error for its SQLSTATE (mapWriteError). Same module as pgx
// itself, so it is inside spec §2.3's allowance.
const pgconnImport = "github.com/jackc/pgx/v5/pgconn"

var storeCoreConcern = storeConcern{
	Name:       "core",
	PlanFixed:  planStoreCoreFixed,
	PlanEntity: planStoreCoreEntity,
	Declared:   storeCoreDeclared,
	Pending:    nil,
}

// hooksImportPath is the import path of the target project's generated hooks
// package, the one counterpart of modelImportPath: a store names its hook
// interface, and mapWriteError recognises hooks.Error.
func hooksImportPath(modulePath string) string {
	return modulePath + "/" + genRoot + "/" + packageHooks
}

// sqlIdent spells name as a SQL identifier in generated statement text: the
// way the migration spelled it, double-quoted, so a table or column called
// `order` is the same relation in a statement as in the DDL (spec §13,
// 2026-08-22). Every identifier the store writes into SQL comes from the IR
// and goes through here; nothing a request carries ever does (CLAUDE.md,
// "Rules for generated code").
func sqlIdent(name string) string { return ddl.QuoteIdent(name) }

// goRawString renders s as a Go raw string literal. The store's SQL is
// emitted raw, one statement to a line the way a person would write it, rather
// than as an interpreted literal full of \" escapes.
//
// A raw literal has no escape for a backtick, so one in s would end it and
// let whatever followed into the file as code. Identifiers cannot contain one
// (the parser's grammar); this refuses it anyway, the same defence in depth
// jsonTag applies to a struct tag, so that widening the grammar stops
// generation instead of corrupting a file.
func goRawString(s string) (string, error) {
	if strings.ContainsRune(s, '`') {
		return "", errors.New("gen: SQL text contains a backtick, which cannot appear in a raw string literal")
	}
	return "`" + s + "`", nil
}

// selectColumns returns e's column list as statement text: every field, in
// declaration order, quoted. It is the single list the SELECT of Get and List
// and the RETURNING of Create, Update and Delete are built from, and the
// order scan<E> reads them in -- the two cannot drift because both come from
// e.Fields.
func selectColumns(e *ir.Entity) string {
	cols := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		cols[i] = sqlIdent(f.Column)
	}
	return strings.Join(cols, ", ")
}

// storeImportsFor returns the union of base and the imports each of fields'
// types needs, sorted and without duplicates, or nil when there are none.
// The formatter will not add or remove an import (spec §5.2), so a store
// file's set is exactly what this says it is, and the compile tier is what
// catches a wrong one.
func storeImportsFor(fields []*ir.Field, base ...string) ([]string, error) {
	seen := make(map[string]bool, len(base))
	for _, p := range base {
		seen[p] = true
	}
	for _, f := range fields {
		paths, err := importsForFieldType(f.Type)
		if err != nil {
			return nil, fmt.Errorf("gen: field %q: %w", f.Name.Value, err)
		}
		for _, p := range paths {
			seen[p] = true
		}
	}
	if len(seen) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	// Sorted before it leaves the function: derived from a map (spec §5.3).
	sort.Strings(out)
	return out, nil
}

// storeGoType is f's Go type as package store writes it. Field.GoType answers
// for package model, where an enum's generated type is a bare name; the store
// is another package, so that same type is model.<Name> there. Every other
// type a field can have is a builtin or comes from an import the field's type
// already brings (importsForFieldType), and reads the same in both packages.
func storeGoType(f *ir.Field) string {
	if f.Type != ir.FieldTypeEnum {
		return f.GoType()
	}
	if f.Nullable {
		return "*model." + f.EnumGoType
	}
	return "model." + f.EnumGoType
}

// needsSQLBuilder reports whether e builds a statement at run time, i.e.
// whether sql.go has a caller: list assembles its filters, create its
// column list and update its SET list (plan B.4).
func needsSQLBuilder(e *ir.Entity) bool { return e.HasList() || e.HasCreate() || e.HasUpdate() }

// planStoreCoreFixed plans store.go, always; sql.go, when some entity builds a
// statement at run time (list, create or update); and write.go, when some
// entity writes.
func planStoreCoreFixed(s *ir.Schema, modulePath string) ([]OutputFile, error) {
	fixed := func(name string, imports []string) OutputFile {
		return OutputFile{
			Path:     storeFixedFilePath(name),
			Package:  packageStore,
			Imports:  imports,
			Template: "store/" + name + ".go",
			Data:     fileData{Package: packageStore, Imports: imports},
		}
	}

	files := []OutputFile{fixed("store", []string{"context", "errors", pgxImport, "time"})}
	if anyEntity(s, needsSQLBuilder) {
		files = append(files, fixed("sql", []string{"strconv", "strings"}))
	}
	if anyEntity(s, hasAnyWrite) {
		imports := []string{"errors", hooksImportPath(modulePath), "fmt", pgconnImport, "strings"}
		sort.Strings(imports)
		files = append(files, fixed("write", imports))
	}
	return files, nil
}

// storeScanTimeFix is one time column scan<E> normalises to UTC (plan B.11).
type storeScanTimeFix struct {
	GoName   string
	Nullable bool
}

// storeCoreEntityData is what templates/store_core.tmpl's entity_store.go
// renders. Every decision is made here, in Go (spec §5.1): the template
// substitutes names and loops over lists that are already in declaration
// order.
type storeCoreEntityData struct {
	fileData

	// GoName is the entity's Go name, EntityName the name as written (it is
	// what an error message and a comment call the entity).
	GoName     string
	EntityName string
	StoreType  string
	ScanFunc   string

	// HasHooks is true when the entity writes: the store then carries a Hooks
	// field and the accessor that falls back to the no-op implementation.
	HasHooks bool
	// HasScan is true when the entity has an endpoint, i.e. a row to scan.
	HasScan bool
	// HasGet is true when the entity declares `get`.
	HasGet bool

	// NilDBMessage is the Go string literal of the error conn returns for a
	// store with no DB.
	NilDBMessage string

	// ScanTargets are the model field names scan<E> reads into, in
	// selectColumns' order.
	ScanTargets []string
	// TimeFixes are the timestamp and date fields scan<E> converts to UTC.
	TimeFixes []storeScanTimeFix

	// PKType is Get's id parameter type; GetSQL its statement, already a raw
	// string literal; GetErrFormat the Go string literal of its error format.
	// GetArg is the expression Get binds as the key: `id`, or `id.UTC()` when
	// the key is a timestamp or a date (plan B.11).
	PKType       string
	GetSQL       string
	GetErrFormat string
	GetArg       string
}

// planStoreCoreEntity plans <entity>_store.go, for every entity.
func planStoreCoreEntity(e *ir.Entity, modulePath string) ([]OutputFile, error) {
	imports, err := storeCoreEntityImports(e, modulePath)
	if err != nil {
		return nil, err
	}

	data := storeCoreEntityData{
		fileData:   fileData{Package: packageStore, Imports: imports, Entity: e},
		GoName:     e.GoName,
		EntityName: e.Name,
		HasHooks:   hasAnyWrite(e),
		HasScan:    hasAnyEndpoint(e),
		HasGet:     e.HasGet(),
	}
	data.StoreType, data.ScanFunc, _ = storeTypeIdents(e.GoName)
	data.NilDBMessage = goString(e.Name + " store: nil DB")

	for _, f := range e.Fields {
		data.ScanTargets = append(data.ScanTargets, f.GoName)
		if f.Type == ir.FieldTypeTimestamp || f.Type == ir.FieldTypeDate {
			data.TimeFixes = append(data.TimeFixes, storeScanTimeFix{GoName: f.GoName, Nullable: f.Nullable})
		}
	}

	if e.HasGet() {
		sql, err := goRawString("SELECT " + selectColumns(e) +
			" FROM " + sqlIdent(e.Table) +
			" WHERE " + sqlIdent(e.PK.Column) + " = $1")
		if err != nil {
			return nil, fmt.Errorf("entity %q get: %w", e.Name, err)
		}
		data.PKType = storeGoType(e.PK)
		// Every time.Time the store binds is bound in UTC (plan B.11, spec
		// §7.5 as amended): pgx encodes a date from the zone of the value it
		// is given, so a key in the host's zone would name another calendar
		// day than the instant it stands for. A timestamp compares instants
		// and finds its row either way; it is converted all the same, so the
		// rule has no exception to remember.
		data.GetArg = "id"
		if e.PK.Type == ir.FieldTypeTimestamp || e.PK.Type == ir.FieldTypeDate {
			data.GetArg = "id.UTC()"
		}
		data.GetSQL = sql
		// The entity's name is a format-string operand here, so a percent sign
		// in it would be read as a verb. The identifier grammar has none;
		// doubling it keeps that from being the only thing that says so.
		data.GetErrFormat = goString(strings.ReplaceAll(e.Name, "%", "%%") + " get: %w")
	}

	return []OutputFile{{
		Path:     storeEntityFilePath(e, "store"),
		Package:  packageStore,
		Imports:  imports,
		Template: "store/entity_store.go",
		Data:     data,
	}}, nil
}

// storeCoreEntityImports is <entity>_store.go's import set. Each path is
// there for one declaration, and an entity that does not emit it must not
// carry the import: errors for conn, hooks for the Hooks field, pgx and model
// for the row scanner, and context, fmt and the key type's own import for
// Get.
func storeCoreEntityImports(e *ir.Entity, modulePath string) ([]string, error) {
	base := []string{"errors"}
	if hasAnyWrite(e) {
		base = append(base, hooksImportPath(modulePath))
	}
	if hasAnyEndpoint(e) {
		base = append(base, pgxImport, modelImportPath(modulePath))
	}
	var fields []*ir.Field
	if e.HasGet() {
		base = append(base, "context", "fmt")
		fields = []*ir.Field{e.PK}
	}
	imports, err := storeImportsFor(fields, base...)
	if err != nil {
		return nil, fmt.Errorf("gen: entity %q store: %w", e.Name, err)
	}
	return imports, nil
}

// storeCoreDeclared is what the core concern's templates emit for s (spec
// §5.6 as completed by the step 7 plan, B.3), keyed as declarationSet keys
// them.
//
// scan<E> is conditional on the entity having an endpoint: §5.6 says
// "always", which for `endpoints: []` is a declaration nothing calls.
func storeCoreDeclared(s *ir.Schema) []string {
	if len(s.Entities) == 0 {
		return nil
	}

	out := []string{"DB", "ErrNotFound", "queryTimeout"}
	if anyEntity(s, needsSQLBuilder) {
		out = append(out, "sqlBuilder", "sqlBuilder.lit", "sqlBuilder.bind", "sqlBuilder.query")
	}
	if anyEntity(s, hasAnyWrite) {
		out = append(out, "ErrConflict", "ErrVersionConflict", "ErrInvalidValue", "mapWriteError")
	}
	for _, e := range s.Entities {
		storeType, scan, _ := storeTypeIdents(e.GoName)
		out = append(out, storeType, storeType+".conn")
		if hasAnyEndpoint(e) {
			out = append(out, scan)
		}
		if hasAnyWrite(e) {
			out = append(out, storeType+".hooksOrNoop")
		}
		if e.HasGet() {
			out = append(out, storeType+".Get")
		}
	}
	return out
}
