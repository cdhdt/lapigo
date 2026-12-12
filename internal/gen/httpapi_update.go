package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The httpapi update concern: one <entity>_update.go per entity that declares
// `update`, serveUpdate<Entity> (step 8 plan, A.2, task 9). It has no fixed
// file.
//
// Task 0 plans the file, a stub, at its final path, and states the name it will
// declare; task 9 writes the handler and registers its route.

var httpapiUpdateConcern = httpapiConcern{
	Name:       "update",
	PlanEntity: planHTTPAPIUpdateEntity,
	Declared:   httpapiUpdateDeclared,
	Pending:    httpapiUpdatePending,
}

// planHTTPAPIUpdateEntity plans <entity>_update.go for an entity that declares
// `update`.
func planHTTPAPIUpdateEntity(e *ir.Entity, _ string) ([]OutputFile, error) {
	return httpapiEntityEndpointFile(e, (*ir.Entity).HasUpdate, "update"), nil
}

// httpapiUpdateDeclared is what the update concern's template emits for s:
// nothing yet.
func httpapiUpdateDeclared(*ir.Schema) []string { return nil }

// httpapiUpdatePending is what spec §5.6 predicts for the update concern and no
// template emits yet: serveUpdate<Entity> for each entity that declares
// `update`.
func httpapiUpdatePending(s *ir.Schema) []string {
	return httpapiHandlerNames(s, ir.EndpointUpdate, (*ir.Entity).HasUpdate)
}
