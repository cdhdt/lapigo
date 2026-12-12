package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The store's update concern: one <entity>_update.go per entity that declares
// `update` (step 7 plan, A.2, task 6). It has no fixed file.
//
// Its template is a stub (templates/store_update.tmpl).

var storeUpdateConcern = storeConcern{
	Name:       "update",
	PlanEntity: planStoreUpdateEntity,
	Declared:   func(*ir.Schema) []string { return nil },
	Pending:    storeUpdatePending,
}

// planStoreUpdateEntity plans <entity>_update.go for an entity that declares
// `update`.
func planStoreUpdateEntity(e *ir.Entity, _ string) ([]OutputFile, error) {
	if !e.HasUpdate() {
		return nil, nil
	}
	return []OutputFile{storeStubFile(storeEntityFilePath(e, "update"), "store/entity_update.go", e)}, nil
}

// storeUpdatePending is what spec §5.6, as completed by the step 7 plan (B.3),
// predicts for the update concern and no template emits yet.
func storeUpdatePending(s *ir.Schema) []string {
	var out []string
	for _, e := range s.Entities {
		if e.HasUpdate() {
			storeType, _, _ := storeTypeIdents(e.GoName)
			out = append(out, storeType+".Update")
		}
	}
	return out
}
