package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The store's delete concern: one <entity>_delete.go per entity that declares
// `delete` (step 7 plan, A.2, task 7). It has no fixed file.
//
// Its template is a stub (templates/store_delete.tmpl).

var storeDeleteConcern = storeConcern{
	Name:       "delete",
	PlanEntity: planStoreDeleteEntity,
	Declared:   func(*ir.Schema) []string { return nil },
	Pending:    storeDeletePending,
}

// planStoreDeleteEntity plans <entity>_delete.go for an entity that declares
// `delete`.
func planStoreDeleteEntity(e *ir.Entity, _ string) ([]OutputFile, error) {
	if !e.HasDelete() {
		return nil, nil
	}
	return []OutputFile{storeStubFile(storeEntityFilePath(e, "delete"), "store/entity_delete.go", e)}, nil
}

// storeDeletePending is what spec §5.6, as completed by the step 7 plan (B.3),
// predicts for the delete concern and no template emits yet.
func storeDeletePending(s *ir.Schema) []string {
	var out []string
	for _, e := range s.Entities {
		if e.HasDelete() {
			storeType, _, _ := storeTypeIdents(e.GoName)
			out = append(out, storeType+".Delete")
		}
	}
	return out
}
