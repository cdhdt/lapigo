package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The store's list concern: list.go and one <entity>_list.go per entity that
// declares `list` (step 7 plan, A.2, task 4). The cursor codec is not here:
// it is planned by planStoreCursorFiles.
//
// Its templates are stubs (templates/store_list.tmpl).

var storeListConcern = storeConcern{
	Name:       "list",
	PlanFixed:  planStoreListFixed,
	PlanEntity: planStoreListEntity,
	Declared:   func(*ir.Schema) []string { return nil },
	Pending:    storeListPending,
}

// planStoreListFixed plans list.go when some entity declares `list`.
func planStoreListFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	if !anyEntity(s, (*ir.Entity).HasList) {
		return nil, nil
	}
	return []OutputFile{storeStubFile(storeFixedFilePath("list"), "store/list.go", nil)}, nil
}

// planStoreListEntity plans <entity>_list.go for an entity that declares
// `list`.
func planStoreListEntity(e *ir.Entity, _ string) ([]OutputFile, error) {
	if !e.HasList() {
		return nil, nil
	}
	return []OutputFile{storeStubFile(storeEntityFilePath(e, "list"), "store/entity_list.go", e)}, nil
}

// storeListPending is what spec §5.6, as completed by the step 7 plan (B.3),
// predicts for the list concern and no template emits yet.
func storeListPending(s *ir.Schema) []string {
	var out []string
	if anyEntity(s, (*ir.Entity).HasList) {
		out = append(out, "DefaultLimit", "MaxLimit", "ErrInvalidQuery")
	}
	for _, e := range s.Entities {
		if !e.HasList() {
			continue
		}
		storeType, _, listQuery := storeTypeIdents(e.GoName)
		out = append(out, listQuery, storeType+".List")
	}
	return out
}
