package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The store's core concern: the files every store carries -- store.go, sql.go,
// write.go and one <entity>_store.go per entity (step 7 plan, A.2, task 1).
//
// Its templates are stubs (templates/store_core.tmpl): the plan below is
// final, the bodies are not.

var storeCoreConcern = storeConcern{
	Name:       "core",
	PlanFixed:  planStoreCoreFixed,
	PlanEntity: planStoreCoreEntity,
	Declared:   func(*ir.Schema) []string { return nil },
	Pending:    storeCorePending,
}

// planStoreCoreFixed plans store.go, always; sql.go, when some entity builds a
// statement at run time (list, create or update); and write.go, when some
// entity writes.
func planStoreCoreFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	files := []OutputFile{storeStubFile(storeFixedFilePath("store"), "store/store.go", nil)}
	if anyEntity(s, func(e *ir.Entity) bool { return e.HasList() || e.HasCreate() || e.HasUpdate() }) {
		files = append(files, storeStubFile(storeFixedFilePath("sql"), "store/sql.go", nil))
	}
	if anyEntity(s, hasAnyWrite) {
		files = append(files, storeStubFile(storeFixedFilePath("write"), "store/write.go", nil))
	}
	return files, nil
}

// planStoreCoreEntity plans <entity>_store.go, for every entity.
func planStoreCoreEntity(e *ir.Entity, _ string) ([]OutputFile, error) {
	return []OutputFile{storeStubFile(storeEntityFilePath(e, "store"), "store/entity_store.go", e)}, nil
}

// storeCorePending is what spec §5.6, as completed by the step 7 plan (B.3),
// predicts for the core concern and no template emits yet.
//
// scan<E> is conditional on the entity having an endpoint: §5.6 says
// "always", which for `endpoints: []` is a declaration nothing calls.
func storeCorePending(s *ir.Schema) []string {
	if len(s.Entities) == 0 {
		return nil
	}

	out := []string{"DB", "ErrNotFound", "queryTimeout"}
	if anyEntity(s, func(e *ir.Entity) bool { return e.HasList() || e.HasCreate() || e.HasUpdate() }) {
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
