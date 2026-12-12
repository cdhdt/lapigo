package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The httpapi delete concern: one <entity>_delete.go per entity that declares
// `delete`, serveDelete<Entity> (step 8 plan, A.2, task 10). It has no fixed
// file.
//
// Task 0 plans the file, a stub, at its final path, and states the name it will
// declare; task 10 writes the handler and registers its route.

var httpapiDeleteConcern = httpapiConcern{
	Name:       "delete",
	PlanEntity: planHTTPAPIDeleteEntity,
	Declared:   httpapiDeleteDeclared,
	Pending:    httpapiDeletePending,
}

// planHTTPAPIDeleteEntity plans <entity>_delete.go for an entity that declares
// `delete`.
func planHTTPAPIDeleteEntity(e *ir.Entity, _ string) ([]OutputFile, error) {
	return httpapiEntityEndpointFile(e, (*ir.Entity).HasDelete, "delete"), nil
}

// httpapiDeleteDeclared is what the delete concern's template emits for s:
// nothing yet.
func httpapiDeleteDeclared(*ir.Schema) []string { return nil }

// httpapiDeletePending is what spec §5.6 predicts for the delete concern and no
// template emits yet: serveDelete<Entity> for each entity that declares
// `delete`.
func httpapiDeletePending(s *ir.Schema) []string {
	return httpapiHandlerNames(s, ir.EndpointDelete, (*ir.Entity).HasDelete)
}
