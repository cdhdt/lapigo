package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The httpapi query concern: query.go, the structure of the raw query string,
// the `limit` parameter and the bound on the `after` cursor (step 8 plan, A.2,
// task 4). It has no per-entity file.
//
// query.go exists when some entity has an endpoint at all: every endpoint reads
// its query, a list to take its parameters from it and the others to refuse any
// (spec §6.7). Task 0 plans it, a stub, at its final path.

var httpapiQueryConcern = httpapiConcern{
	Name:      "query",
	PlanFixed: planHTTPAPIQueryFixed,
	Declared:  httpapiQueryDeclared,
	Pending:   httpapiQueryPending,
}

// planHTTPAPIQueryFixed plans query.go when some entity has an endpoint.
func planHTTPAPIQueryFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	if !anyEntityHTTP(s, hasAnyEndpoint) {
		return nil, nil
	}
	return []OutputFile{httpapiStubFile(httpapiFixedFilePath("query"), "httpapi/query.go", nil, nil)}, nil
}

// httpapiQueryDeclared is what the query concern's template emits for s:
// nothing yet.
func httpapiQueryDeclared(*ir.Schema) []string { return nil }

// httpapiQueryPending is what spec §5.6 predicts for the query concern and no
// template emits yet (plan A.3): the structure parser and badQuery follow the
// file, requireNoQuery follows an entity that has get, create, update or
// delete, and the three pagination names follow an entity that lists.
func httpapiQueryPending(s *ir.Schema) []string {
	if !anyEntityHTTP(s, hasAnyEndpoint) {
		return nil
	}
	out := []string{"parseQuery", "badQuery"}
	if anyEntityHTTP(s, func(e *ir.Entity) bool { return e.HasGet() || hasAnyWrite(e) }) {
		out = append(out, "requireNoQuery")
	}
	if anyEntityHTTP(s, (*ir.Entity).HasList) {
		out = append(out, "parseLimit", "maxCursorLength", "checkCursor")
	}
	return out
}
