package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The httpapi create concern: one <entity>_create.go per entity that declares
// `create`, serveCreate<Entity> (step 8 plan, A.2, task 8). It has no fixed
// file.
//
// Task 0 plans the file, a stub, at its final path, and states the name it will
// declare; task 8 writes the handler and registers its route.

var httpapiCreateConcern = httpapiConcern{
	Name:       "create",
	PlanEntity: planHTTPAPICreateEntity,
	Declared:   httpapiCreateDeclared,
	Pending:    httpapiCreatePending,
}

// planHTTPAPICreateEntity plans <entity>_create.go for an entity that declares
// `create`.
func planHTTPAPICreateEntity(e *ir.Entity, _ string) ([]OutputFile, error) {
	return httpapiEntityEndpointFile(e, (*ir.Entity).HasCreate, "create"), nil
}

// httpapiCreateDeclared is what the create concern's template emits for s:
// nothing yet.
func httpapiCreateDeclared(*ir.Schema) []string { return nil }

// httpapiCreatePending is what spec §5.6 predicts for the create concern and no
// template emits yet: serveCreate<Entity> for each entity that declares
// `create`.
func httpapiCreatePending(s *ir.Schema) []string {
	return httpapiHandlerNames(s, ir.EndpointCreate, (*ir.Entity).HasCreate)
}
