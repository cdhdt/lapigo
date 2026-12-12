package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The httpapi body concern: body.go, the reading of a request body -- media
// type, the 1 MiB bound, UTF-8, one JSON object with exact keys (step 8 plan,
// A.2, task 3). It has no per-entity file.
//
// body.go exists when some entity declares create or update, the two endpoints
// that read a body; a get and a delete read none (plan B.13). Task 0 plans it,
// a stub, at its final path.

var httpapiBodyConcern = httpapiConcern{
	Name:      "body",
	PlanFixed: planHTTPAPIBodyFixed,
	Declared:  httpapiBodyDeclared,
	Pending:   httpapiBodyPending,
}

// readsBody reports whether e has an endpoint that reads a request body.
func readsBody(e *ir.Entity) bool { return e.HasCreate() || e.HasUpdate() }

// planHTTPAPIBodyFixed plans body.go when some entity creates or updates.
func planHTTPAPIBodyFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	if !anyEntityHTTP(s, readsBody) {
		return nil, nil
	}
	return []OutputFile{httpapiStubFile(httpapiFixedFilePath("body"), "httpapi/body.go", nil, nil)}, nil
}

// httpapiBodyDeclared is what the body concern's template emits for s: nothing
// yet.
func httpapiBodyDeclared(*ir.Schema) []string { return nil }

// httpapiBodyPending is what spec §5.6 predicts for the body concern and no
// template emits yet (plan A.3): the three names follow the file.
func httpapiBodyPending(s *ir.Schema) []string {
	if !anyEntityHTTP(s, readsBody) {
		return nil
	}
	return []string{"maxBodyBytes", "unknownField", "readJSONObject"}
}
