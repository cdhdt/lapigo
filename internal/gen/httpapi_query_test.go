package gen

import "testing"

// wantQueryHTTPImports is the exact import set the plan must carry for
// httpapi/query.go (see wantHTTPAPIImports). A stub for now.
func wantQueryHTTPImports(path, modulePath string) []string {
	return nil
}

// httpapiEndpointsSchema is a schema of one entity per row, each with a uuid
// key and the endpoints it names, in the order given. The names are a, b, c...
func httpapiEndpointsSchema(t *testing.T, endpoints ...string) string {
	t.Helper()

	src := "entities:\n"
	for i, e := range endpoints {
		src += "  " + string(rune('a'+i)) + ":\n    fields:\n      id: { type: uuid, pk: true }\n    endpoints: [" + e + "]\n"
	}
	return src
}

// TestHTTPAPIQueryDeclarations_Conditions pins the three conditions of
// query.go's declarations (plan A.3) on schemas of one or two entities: the
// structure parser and badQuery follow the file (any endpoint), requireNoQuery
// follows get, create, update and delete, and the pagination names follow list.
func TestHTTPAPIQueryDeclarations_Conditions(t *testing.T) {
	cases := []struct {
		name      string
		endpoints []string
		want      []string
	}{
		{"list alone", []string{"list"},
			[]string{"parseQuery", "badQuery", "parseLimit", "maxCursorLength", "checkCursor"}},
		{"get alone", []string{"get"},
			[]string{"parseQuery", "badQuery", "requireNoQuery"}},
		{"list on one entity and delete on another", []string{"list", "delete"},
			[]string{"parseQuery", "badQuery", "requireNoQuery", "parseLimit", "maxCursorLength", "checkCursor"}},
		{"every endpoint", []string{"list, get, create, update, delete"},
			[]string{"parseQuery", "badQuery", "requireNoQuery", "parseLimit", "maxCursorLength", "checkCursor"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			schema := loadSchemaFromYAML(t, httpapiEndpointsSchema(t, c.endpoints...))
			assertStringSetsEqual(t, "the query concern's declarations",
				concatStrings(httpapiQueryDeclared(schema), httpapiQueryPending(schema)), c.want)
		})
	}
}
