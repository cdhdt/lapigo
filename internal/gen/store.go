package gen

import (
	"fmt"

	"github.com/cdhdt/lapigo/internal/ir"
)

// This file is the store package's registry (step 7 of the build order,
// issue #28). It exists so that the package can be written by several people
// at once.
//
// The generated store is split into files by concern -- core, list, create,
// update, delete -- and the generator follows the same split: one Go file,
// one template, one test file and one set of goldens per concern. What a
// concern contributes to the shared machinery -- the files it plans, the
// declarations it will emit, the ones it has not emitted yet -- is a
// storeConcern value, and this file is the only place that adds them up.
// plan.go calls planStoreFiles and names.go calls storeDeclarations and
// storePendingDeclarations; neither of them changes again when a concern's
// templates are written. Adding a template therefore touches that concern's
// own files and nothing shared (the golden files of other concerns are
// rewritten byte for byte, not changed).
//
// Every file of the package is planned from the start, at its final path,
// with a stub template that renders the header and the package clause and
// nothing else. A concern fills its stubs in; it never moves a path.

// storeConcern is what one concern of the store package contributes.
type storeConcern struct {
	// Name names the concern in an error message. It is not a path element:
	// the core concern's per-entity file ends in "_store.go", the others in
	// "_<Name>.go" (storeEntityFilePath is given the suffix by each concern).
	Name string
	// PlanFixed returns the concern's schema-wide files, or nil.
	PlanFixed func(s *ir.Schema, modulePath string) ([]OutputFile, error)
	// PlanEntity returns the concern's file for e, or nil when e's endpoints
	// do not call for one.
	PlanEntity func(e *ir.Entity, modulePath string) ([]OutputFile, error)
	// Declared returns the top-level declarations the concern's templates
	// emit for s, keyed as declarationSet keys them ("ArticleStore.Get").
	Declared func(s *ir.Schema) []string
	// Pending returns the declarations spec §5.6 predicts for the concern
	// whose template does not emit them yet. A declaration moves from here
	// to Declared in the commit that writes its template, and the test that
	// a pending name is absent from the output is what forces that.
	Pending func(s *ir.Schema) []string
}

// storeConcerns is every concern of the store package, in plan order. Core
// comes first because the others build on what it declares.
var storeConcerns = []storeConcern{
	storeCoreConcern,
	storeListConcern,
	storeCreateConcern,
	storeUpdateConcern,
	storeDeleteConcern,
}

// storeFixedFilePath is the path of one of the store package's fixed files.
// A fixed file's name carries no underscore, which is what keeps it from ever
// equalling a per-entity file (storeEntityFilePath): those always end in
// "_<concern>.go".
func storeFixedFilePath(name string) string {
	return genRoot + "/" + packageStore + "/" + name + ".go"
}

// storeEntityFilePath is the path of e's file for concern.
//
// "<entity>_<concern>.go" and not "<entity>.go", which is how model and hooks
// name theirs. go/build reads the last "_" segment of a file name as a
// GOOS, a GOARCH or "test": `note_windows.go` is silently left out of a Linux
// build and `item_test.go` is compiled as a test. The last segment here is
// always a concern ("store", "list", "create", "update", "delete"), none of
// which is a platform name, and it contains no underscore, so the mapping from
// (entity, concern) to a path is injective whatever the entity is called --
// "a_list" with concern "store" is "a_list_store.go", "a" with concern "list"
// is "a_list.go".
func storeEntityFilePath(e *ir.Entity, concern string) string {
	return genRoot + "/" + packageStore + "/" + e.Name + "_" + concern + ".go"
}

// planStoreFiles returns every file of the store package for s, in plan
// order: the cursor codec, then each concern's fixed files in concern order,
// then, entity by entity in schema order, each concern's per-entity files.
//
// A schema with no entity plans nothing: the package's "always" files exist
// to serve an entity, and an empty project's tree is the one
// internal/validate's fixed-name table describes.
func planStoreFiles(s *ir.Schema, modulePath string) ([]OutputFile, error) {
	if len(s.Entities) == 0 {
		return nil, nil
	}

	files, err := planStoreCursorFiles(s, modulePath)
	if err != nil {
		return nil, err
	}
	for _, c := range storeConcerns {
		if c.PlanFixed == nil {
			continue
		}
		fixed, err := c.PlanFixed(s, modulePath)
		if err != nil {
			return nil, fmt.Errorf("store %s: %w", c.Name, err)
		}
		files = append(files, fixed...)
	}
	for _, e := range s.Entities {
		for _, c := range storeConcerns {
			if c.PlanEntity == nil {
				continue
			}
			perEntity, err := c.PlanEntity(e, modulePath)
			if err != nil {
				return nil, fmt.Errorf("store %s: %w", c.Name, err)
			}
			files = append(files, perEntity...)
		}
	}
	return files, nil
}

// storeStubFile is the OutputFile of a store file whose template is still a
// stub: the header and the package clause, no import, no declaration. e is nil
// for a fixed file.
//
// It is the one constructor the stubs share. A concern that gives a file a
// body stops calling it for that file and builds the OutputFile itself, with
// the file's real imports and its own data type.
func storeStubFile(path, template string, e *ir.Entity) OutputFile {
	return OutputFile{
		Path:     path,
		Package:  packageStore,
		Imports:  nil,
		Template: template,
		Data:     fileData{Package: packageStore, Entity: e},
	}
}

// storeDeclarations returns the store package's declarations that the
// templates emit for s: the cursor codec's, then each concern's. Unsorted;
// declarationSet sorts and deduplicates.
func storeDeclarations(s *ir.Schema) []string {
	out := storeCursorDeclarations(s)
	for _, c := range storeConcerns {
		if c.Declared != nil {
			out = append(out, c.Declared(s)...)
		}
	}
	return out
}

// storePendingDeclarations returns the store package's declarations that spec
// §5.6 predicts and no template emits yet, concern by concern. Unsorted.
func storePendingDeclarations(s *ir.Schema) []string {
	var out []string
	for _, c := range storeConcerns {
		if c.Pending != nil {
			out = append(out, c.Pending(s)...)
		}
	}
	return out
}

// storeCursorDeclarations returns the cursor codec's declarations for s,
// which templates/store_cursor.tmpl renders (spec §7.4): per entity that
// declares `list`, its fingerprint constant, its wire and decoded cursor
// types, and its encoder and decoder; plus the fixed envelope, encoder and
// decoder they are built on.
//
// The fixed names are included only when at least one entity lists, because
// the file itself is emitted only then (planStoreCursorFiles's doc comment
// says why it is not emitted unconditionally the way model/optional.go is).
// Predicting them unconditionally would fail direction 2 of the equality test
// on a schema that never paginates -- no_list is exactly that fixture.
func storeCursorDeclarations(s *ir.Schema) []string {
	var store []string
	hasUUIDKey, hasTimeKey := false, false
	for _, e := range s.Entities {
		if !e.HasList() {
			continue
		}
		for _, k := range e.Sort.Keys {
			hasUUIDKey = hasUUIDKey || k.Field.Type == ir.FieldTypeUUID
			hasTimeKey = hasTimeKey || k.Field.Type == ir.FieldTypeTimestamp || k.Field.Type == ir.FieldTypeDate
		}
		// Spelled out in full rather than read from cursorIdents: this is
		// the table the rendered output is compared AGAINST, and a table
		// that asked the generator for its own names would agree with it
		// whatever it emitted.
		g := e.GoName
		store = append(store,
			"fingerprint"+g+"Cursor",
			"keys"+g+"Cursor",
			"decoded"+g+"Cursor",
			"encode"+g+"Cursor",
			"decode"+g+"Cursor",
		)
	}
	if len(store) == 0 {
		return nil
	}

	// The fixed names come from cursorFixedNames, the list the structural
	// collision tests read as well: a name added to the template and not to
	// that list fails the equality test, and a name added to the list and not
	// to the template fails it too.
	store = append(store, cursorFixedNames...)
	// The strict uuid and time wire types exist only when some listing
	// entity sorts on one (cursorUUIDName, cursorTimeName), and with them
	// their two methods each.
	if hasUUIDKey {
		store = append(store,
			cursorUUIDName,
			cursorUUIDName+".MarshalJSON",
			cursorUUIDName+".UnmarshalJSON",
		)
	}
	if hasTimeKey {
		store = append(store,
			cursorTimeName,
			cursorTimeName+".MarshalJSON",
			cursorTimeName+".UnmarshalJSON",
		)
	}
	return store
}

// anyEntity reports whether some entity of s satisfies has.
func anyEntity(s *ir.Schema, has func(*ir.Entity) bool) bool {
	for _, e := range s.Entities {
		if has(e) {
			return true
		}
	}
	return false
}

// hasAnyEndpoint reports whether e declares at least one endpoint, i.e.
// whether anything scans a row of it.
func hasAnyEndpoint(e *ir.Entity) bool {
	return e.HasList() || e.HasGet() || e.HasCreate() || e.HasUpdate() || e.HasDelete()
}

// hasAnyWrite reports whether e declares create, update or delete.
func hasAnyWrite(e *ir.Entity) bool {
	return e.HasCreate() || e.HasUpdate() || e.HasDelete()
}
