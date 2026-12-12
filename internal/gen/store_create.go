package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The store's create concern: uuid.go and one <entity>_create.go per entity
// that declares `create` (step 7 plan, A.2, task 5).
//
// Its templates are stubs (templates/store_create.tmpl).

var storeCreateConcern = storeConcern{
	Name:       "create",
	PlanFixed:  planStoreCreateFixed,
	PlanEntity: planStoreCreateEntity,
	Declared:   func(*ir.Schema) []string { return nil },
	Pending:    storeCreatePending,
}

// planStoreCreateFixed plans uuid.go when some entity declares `create`: the
// store mints uuid values in Go (spec §3.2), and only a create does.
func planStoreCreateFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	if !anyEntity(s, (*ir.Entity).HasCreate) {
		return nil, nil
	}
	return []OutputFile{storeStubFile(storeFixedFilePath("uuid"), "store/uuid.go", nil)}, nil
}

// planStoreCreateEntity plans <entity>_create.go for an entity that declares
// `create`.
func planStoreCreateEntity(e *ir.Entity, _ string) ([]OutputFile, error) {
	if !e.HasCreate() {
		return nil, nil
	}
	return []OutputFile{storeStubFile(storeEntityFilePath(e, "create"), "store/entity_create.go", e)}, nil
}

// storeCreatePending is what spec §5.6, as completed by the step 7 plan (B.3),
// predicts for the create concern and no template emits yet.
func storeCreatePending(s *ir.Schema) []string {
	var out []string
	if anyEntity(s, (*ir.Entity).HasCreate) {
		out = append(out, "newUUID")
	}
	for _, e := range s.Entities {
		if e.HasCreate() {
			storeType, _, _ := storeTypeIdents(e.GoName)
			out = append(out, storeType+".Create")
		}
	}
	return out
}
