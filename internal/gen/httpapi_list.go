package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The httpapi list concern: one <entity>_list.go per entity that declares
// `list`, serveList<Entity> (step 8 plan, A.2, task 6). It has no fixed file.
//
// Task 0 plans the file, a stub, at its final path, and states the name it will
// declare; task 6 writes the handler and registers its route.

var httpapiListConcern = httpapiConcern{
	Name:       "list",
	PlanEntity: planHTTPAPIListEntity,
	Declared:   httpapiListDeclared,
	Pending:    httpapiListPending,
}

// planHTTPAPIListEntity plans <entity>_list.go for an entity that declares
// `list`.
func planHTTPAPIListEntity(e *ir.Entity, _ string) ([]OutputFile, error) {
	return httpapiEntityEndpointFile(e, (*ir.Entity).HasList, "list"), nil
}

// httpapiListDeclared is what the list concern's template emits for s: nothing
// yet.
func httpapiListDeclared(*ir.Schema) []string { return nil }

// httpapiListPending is what spec §5.6 predicts for the list concern and no
// template emits yet: serveList<Entity> for each entity that declares `list`.
func httpapiListPending(s *ir.Schema) []string {
	return httpapiHandlerNames(s, ir.EndpointList, (*ir.Entity).HasList)
}
