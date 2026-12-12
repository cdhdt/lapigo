package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The httpapi query concern: query.go, the structure of the raw query string,
// the `limit` parameter and the bound on the `after` cursor (step 8 plan, A.2,
// task 4; spec §6.8, §6.9.4, §7.4). It has no per-entity file.
//
// query.go exists when some entity has an endpoint at all: every endpoint reads
// its query, a list to take its parameters from it and the others to refuse any
// (spec §6.7). What it declares, and under which condition (plan A.3):
//
//   - parseQuery and badQuery: always. parseQuery reads the raw query with
//     url.ParseQuery and answers 400 for a name nobody declared, a repeated
//     one, an empty value, or a query that does not parse; badQuery is the 400
//     a handler answers with when it refuses the values.
//   - requireNoQuery: an entity has get, create, update or delete.
//   - parseLimit, maxCursorLength and checkCursor: an entity has list.
//
// The file imports net/http and net/url and nothing else, whatever the schema.
// parseLimit does not import the store for its bound: the bound is a literal
// the generator writes from the store's own constant (storeMaxLimit), and a
// driver compares the two (TestParseLimit_MatchesTheStore).

var httpapiQueryConcern = httpapiConcern{
	Name:      "query",
	PlanFixed: planHTTPAPIQueryFixed,
	Declared:  httpapiQueryDeclared,
	Pending:   httpapiQueryPending,
}

// queryData is what templates/httpapi_query.tmpl renders. The three fields
// decide which of the file's functions it carries; the template tests no
// schema (spec §5.1).
type queryData struct {
	fileData

	// MaxLimit is the largest page a list may ask for: the store's.
	MaxLimit int
	// HasRequireNoQuery: some entity has get, create, update or delete.
	HasRequireNoQuery bool
	// HasList: some entity has list.
	HasList bool
}

// planHTTPAPIQueryFixed plans query.go when some entity has an endpoint.
func planHTTPAPIQueryFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	if !anyEntityHTTP(s, hasAnyEndpoint) {
		return nil, nil
	}
	imports := []string{"net/http", "net/url"}
	return []OutputFile{{
		Path:     httpapiFixedFilePath("query"),
		Package:  packageHTTPAPI,
		Imports:  imports,
		Template: "httpapi/query.go",
		Data: queryData{
			fileData:          fileData{Package: packageHTTPAPI, Imports: imports},
			MaxLimit:          storeMaxLimit,
			HasRequireNoQuery: queryHasRequireNoQuery(s),
			HasList:           anyEntityHTTP(s, (*ir.Entity).HasList),
		},
	}}, nil
}

// queryHasRequireNoQuery reports whether some entity has an endpoint that
// takes no query parameter: every one but list.
func queryHasRequireNoQuery(s *ir.Schema) bool {
	return anyEntityHTTP(s, func(e *ir.Entity) bool { return e.HasGet() || hasAnyWrite(e) })
}

// httpapiQueryDeclared is what the query concern's template emits for s
// (plan A.3).
func httpapiQueryDeclared(s *ir.Schema) []string {
	if !anyEntityHTTP(s, hasAnyEndpoint) {
		return nil
	}
	out := []string{"parseQuery", "badQuery"}
	if queryHasRequireNoQuery(s) {
		out = append(out, "requireNoQuery")
	}
	if anyEntityHTTP(s, (*ir.Entity).HasList) {
		out = append(out, "parseLimit", "maxCursorLength", "checkCursor")
	}
	return out
}

// httpapiQueryPending is what spec §5.6 predicts for the query concern and no
// template emits yet: nothing, the template writes every name it predicts. The
// function stays because the registry's tests ask every concern for it.
func httpapiQueryPending(*ir.Schema) []string { return nil }

// listAllowedParams is the whitelist of query parameters e's list endpoint
// accepts (spec §6.9.4): the wire name of each declared filter, in declaration
// order, then the reserved names. It is the argument list of the parseQuery
// call in the list handler. The result is a fresh slice.
func listAllowedParams(e *ir.Entity) []string {
	out := make([]string, 0, len(e.Filters)+len(ir.ReservedQueryParams))
	for _, f := range e.Filters {
		out = append(out, f.Field.Column)
	}
	return append(out, ir.ReservedQueryParams...)
}
