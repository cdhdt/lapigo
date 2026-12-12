package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The httpapi get concern: one <entity>_get.go per entity that declares `get`,
// serveGet<Entity> (step 8 plan, A.2, task 7). It has no fixed file.
//
// Task 0 plans the file, a stub, at its final path, and states the name it will
// declare; task 7 writes the handler and registers its route.

var httpapiGetConcern = httpapiConcern{
	Name:       "get",
	PlanEntity: planHTTPAPIGetEntity,
	Declared:   httpapiGetDeclared,
	Pending:    httpapiGetPending,
}

// planHTTPAPIGetEntity plans <entity>_get.go for an entity that declares `get`.
func planHTTPAPIGetEntity(e *ir.Entity, _ string) ([]OutputFile, error) {
	return httpapiEntityEndpointFile(e, (*ir.Entity).HasGet, "get"), nil
}

// httpapiGetDeclared is what the get concern's template emits for s: nothing
// yet.
func httpapiGetDeclared(*ir.Schema) []string { return nil }

// httpapiGetPending is what spec §5.6 predicts for the get concern and no
// template emits yet: serveGet<Entity> for each entity that declares `get`.
func httpapiGetPending(s *ir.Schema) []string {
	return httpapiHandlerNames(s, ir.EndpointGet, (*ir.Entity).HasGet)
}
