package gen

import (
	"reflect"
	"testing"
)

// wantQueryHTTPImports is the exact import set the plan must carry for
// httpapi/query.go (see wantHTTPAPIImports). It does not depend on the schema:
// query.go always parses a request (net/http) and a raw query (net/url), and
// parseLimit needs neither strconv nor the store -- the bound is a literal
// the generator takes from the store's own constant, and a driver proves the
// two agree (query_nodb_test.go.txt, TestParseLimit).
func wantQueryHTTPImports(path, modulePath string) []string {
	return []string{"net/http", "net/url"}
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
			assertStringSetsEqual(t, "the query concern's declarations", httpapiQueryDeclared(schema), c.want)
			if got := httpapiQueryPending(schema); got != nil {
				t.Errorf("the query concern still predicts %v: its template emits every name it predicts", got)
			}
		})
	}
}

// TestListAllowedParams pins the whitelist a list handler hands parseQuery
// (spec §6.9.4): the wire name of each declared filter, in declaration order --
// a belongsTo's wire name is its column, not the field's name -- and then the
// two reserved names. A request selects which whitelisted name; it can never
// name one.
func TestListAllowedParams(t *testing.T) {
	cases := []struct {
		fixture, entity string
		want            []string
	}{
		{"full", "article", []string{"status", "author_id", "limit", "after"}},
		{"full", "user", []string{"limit", "after"}},
		{"http_shapes", "item", []string{
			"code", "label", "qty", "big", "ratio", "amount", "active", "seen_at", "due_on", "kind", "owner_id",
			"limit", "after",
		}},
	}
	for _, c := range cases {
		t.Run(c.fixture+"/"+c.entity, func(t *testing.T) {
			e := loadFixture(t, c.fixture).Lookup(c.entity)
			if e == nil {
				t.Fatalf("fixture %s has no entity %q", c.fixture, c.entity)
			}
			if got := listAllowedParams(e); !reflect.DeepEqual(got, c.want) {
				t.Errorf("listAllowedParams(%s) = %q, want %q", c.entity, got, c.want)
			}
		})
	}
}

// TestListAllowedParams_DoesNotAliasReserved: the result is a fresh slice, so
// a caller writing into it cannot reach ir.ReservedQueryParams, which every
// other list handler also reads.
func TestListAllowedParams_DoesNotAliasReserved(t *testing.T) {
	e := loadFixture(t, "full").Lookup("user")
	listAllowedParams(e)[0] = "tampered"
	if got, want := listAllowedParams(e), []string{"limit", "after"}; !reflect.DeepEqual(got, want) {
		t.Errorf("listAllowedParams after a caller wrote into a result = %q, want %q", got, want)
	}
}

// TestQueryData pins, whole, what query.go's template is given for each
// fixture that plans it: the flags that decide which functions it carries, and
// the page bound, which is the store's own (storeMaxLimit, 100).
func TestQueryData(t *testing.T) {
	cases := []struct {
		fixture string
		want    queryData
	}{
		{"full", queryData{MaxLimit: 100, HasRequireNoQuery: true, HasList: true}},
		{"list_only", queryData{MaxLimit: 100, HasRequireNoQuery: false, HasList: true}},
		{"no_list", queryData{MaxLimit: 100, HasRequireNoQuery: true, HasList: false}},
		{"http_shapes", queryData{MaxLimit: 100, HasRequireNoQuery: true, HasList: true}},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			files, err := planHTTPAPIQueryFixed(loadFixture(t, c.fixture), testModulePath)
			if err != nil {
				t.Fatalf("planHTTPAPIQueryFixed: %v", err)
			}
			if len(files) != 1 {
				t.Fatalf("planHTTPAPIQueryFixed planned %d files, want 1", len(files))
			}
			got, ok := files[0].Data.(queryData)
			if !ok {
				t.Fatalf("Data is a %T, want queryData", files[0].Data)
			}
			c.want.fileData = fileData{Package: packageHTTPAPI, Imports: []string{"net/http", "net/url"}}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("Data = %+v, want %+v", got, c.want)
			}
		})
	}
}
