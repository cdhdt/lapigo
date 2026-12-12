package gen

import (
	"fmt"
	"go/build"
	"io"
	"path"
	"reflect"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// httpapiFixturePaths is the exact, ordered list of the paths package httpapi
// has for each fixture whose HTTP shape the plan (A.2) states. It is the
// contract of task 0: every later task fills a template in at one of these
// paths and never moves one.
//
// Order: the four core files, then query, values, body and ifmatch where the
// schema calls for them, then, entity by entity in schema order, list, get,
// create, update and delete.
var httpapiFixturePaths = map[string][]string{
	"full": {
		"router.go", "errors.go", "respond.go", "requestid.go",
		"query.go", "values.go", "body.go", "ifmatch.go",
		"article_list.go", "article_get.go", "article_create.go", "article_update.go", "article_delete.go",
		"user_list.go", "user_get.go", "user_create.go", "user_update.go", "user_delete.go",
	},
	// list_only declares `list` and nothing else: no path key, no body, no
	// If-Match, so neither values.go, body.go nor ifmatch.go.
	"list_only": {
		"router.go", "errors.go", "respond.go", "requestid.go",
		"query.go",
		"note_list.go",
	},
	// no_list has every endpoint but `list`; its entity has no version, and
	// still gets ifmatch.go, because an unversioned update or delete has to
	// refuse an If-Match other than `*` (plan B.7).
	"no_list": {
		"router.go", "errors.go", "respond.go", "requestid.go",
		"query.go", "values.go", "body.go", "ifmatch.go",
		"event_get.go", "event_create.go", "event_update.go", "event_delete.go",
	},
	"http_shapes": {
		"router.go", "errors.go", "respond.go", "requestid.go",
		"query.go", "values.go", "body.go", "ifmatch.go",
		"counter_get.go", "counter_delete.go",
		"entry_list.go", "entry_create.go",
		"item_list.go", "item_get.go", "item_create.go", "item_update.go", "item_delete.go",
		"measure_get.go",
		"page_list.go", "page_get.go", "page_update.go", "page_delete.go",
	},
	// store_times has get and delete only, no write that carries a body, so
	// no body.go; calendar and tick delete without a version, so ifmatch.go.
	"store_times": {
		"router.go", "errors.go", "respond.go", "requestid.go",
		"query.go", "values.go", "ifmatch.go",
		"calendar_get.go", "calendar_delete.go",
		"reading_get.go",
		"tick_get.go", "tick_delete.go",
	},
}

// httpapiPlanPaths returns the paths of the httpapi files of a plan, in plan
// order, relative to the package directory.
func httpapiPlanPaths(t *testing.T, s *ir.Schema) []string {
	t.Helper()

	files, err := planHTTPAPIFiles(s, testModulePath)
	if err != nil {
		t.Fatalf("planHTTPAPIFiles: %v", err)
	}
	var out []string
	for _, f := range files {
		dir, base := path.Split(f.Path)
		if want := genRoot + "/" + packageHTTPAPI + "/"; dir != want {
			t.Errorf("%s is not directly under %s", f.Path, want)
		}
		out = append(out, base)
	}
	return out
}

// TestPlanHTTPAPIFiles_Paths pins, whole and in order, the files of package
// httpapi for the fixtures whose shape A.2 of the plan states, and that the
// schema with no entity has none (plan A.1: the package imports store.DB, which
// an empty schema does not have either).
func TestPlanHTTPAPIFiles_Paths(t *testing.T) {
	for name, want := range httpapiFixturePaths {
		t.Run(name, func(t *testing.T) {
			got := httpapiPlanPaths(t, loadFixture(t, name))
			if !reflect.DeepEqual(got, want) {
				t.Errorf("httpapi files = %v, want %v", got, want)
			}
		})
	}

	files, err := planHTTPAPIFiles(&ir.Schema{}, testModulePath)
	if err != nil {
		t.Fatalf("planHTTPAPIFiles(empty schema): %v", err)
	}
	if files != nil {
		t.Errorf("planHTTPAPIFiles(empty schema) = %v, want nil", files)
	}
}

// TestPlanHTTPAPIFiles_PackageAndTemplates pins, for every httpapi file of
// every fixture, the package clause, the template that renders it and the
// import set, which is stated by the concern that owns the file
// (wantHTTPAPIImports). A path no concern claims fails, it does not answer nil.
func TestPlanHTTPAPIFiles_PackageAndTemplates(t *testing.T) {
	wantTemplate := map[string]string{
		"router.go": "httpapi/router.go", "errors.go": "httpapi/errors.go",
		"respond.go": "httpapi/respond.go", "requestid.go": "httpapi/requestid.go",
		"query.go": "httpapi/query.go", "values.go": "httpapi/values.go",
		"body.go": "httpapi/body.go", "ifmatch.go": "httpapi/ifmatch.go",
	}
	for _, k := range []string{"list", "get", "create", "update", "delete"} {
		wantTemplate["_"+k+".go"] = "httpapi/entity_" + k + ".go"
	}

	for name := range httpapiFixturePaths {
		t.Run(name, func(t *testing.T) {
			files, err := planHTTPAPIFiles(loadFixture(t, name), testModulePath)
			if err != nil {
				t.Fatalf("planHTTPAPIFiles: %v", err)
			}
			for _, f := range files {
				base := path.Base(f.Path)
				want, ok := wantTemplate[base]
				if !ok {
					want = wantTemplate[base[strings.LastIndexByte(base, '_'):]]
				}
				if want == "" {
					t.Fatalf("%s: the test knows no template for it", f.Path)
				}
				if f.Template != want {
					t.Errorf("%s: Template = %q, want %q", f.Path, f.Template, want)
				}
				if f.Package != packageHTTPAPI {
					t.Errorf("%s: Package = %q, want %q", f.Path, f.Package, packageHTTPAPI)
				}
				if got, want := f.Imports, wantHTTPAPIImportsFor(t, name, f.Path, testModulePath); !reflect.DeepEqual(got, want) {
					t.Errorf("%s: Imports = %v, want %v", f.Path, got, want)
				}
			}
		})
	}
}

// httpapiConcernOf names the concern that owns the httpapi file at p: a fixed
// file by its name, a per-entity file by its last "_" segment, which is the
// endpoint (httpapiEntityFilePath).
func httpapiConcernOf(t *testing.T, p string) string {
	t.Helper()

	base := strings.TrimSuffix(path.Base(p), ".go")
	switch base {
	case "router", "errors", "respond", "requestid":
		return "core"
	case "query", "values", "body", "ifmatch":
		return base
	}
	if i := strings.LastIndexByte(base, '_'); i >= 0 {
		switch endpoint := base[i+1:]; endpoint {
		case "list", "get", "create", "update", "delete":
			return endpoint
		}
	}
	t.Fatalf("httpapiConcernOf: no concern owns %s", p)
	return ""
}

// wantHTTPAPIImports is the exact import set the plan must carry for an
// httpapi file. It hands over to the function of the concern that owns p, so
// that a task fills in its own want<Concern>HTTPImports and edits no shared
// test. It answers for the full fixture; wantHTTPAPIImportsFor names another.
func wantHTTPAPIImports(t *testing.T, p, modulePath string) []string {
	t.Helper()
	return wantHTTPAPIImportsFor(t, "full", p, modulePath)
}

// wantHTTPAPIImportsFor is wantHTTPAPIImports for the plan of the named
// fixture. The core concern's files are the first whose imports depend on the
// schema -- router.go imports hooks only when some entity writes, respond.go
// imports net/url only when one creates and gets -- so wantCoreHTTPImports is
// given the fixture; the other concerns still answer from the path alone.
func wantHTTPAPIImportsFor(t *testing.T, fixture, p, modulePath string) []string {
	t.Helper()

	switch httpapiConcernOf(t, p) {
	case "core":
		return wantCoreHTTPImports(t, fixture, p, modulePath)
	case "query":
		return wantQueryHTTPImports(p, modulePath)
	case "values":
		return wantValuesHTTPImports(p, modulePath)
	case "body":
		return wantBodyHTTPImports(p, modulePath)
	case "ifmatch":
		return wantIfMatchHTTPImports(p, modulePath)
	case "list":
		return wantListHTTPImports(p, modulePath)
	case "get":
		return wantGetHTTPImports(p, modulePath)
	case "create":
		return wantCreateHTTPImports(p, modulePath)
	case "update":
		return wantUpdateHTTPImports(p, modulePath)
	case "delete":
		return wantDeleteHTTPImports(p, modulePath)
	}
	t.Fatalf("wantHTTPAPIImportsFor: no concern owns %s", p)
	return nil
}

// TestHTTPAPIConcerns_Registry pins the registry itself: its concerns in plan
// order, and that no two of them claim a file. The order is observable: it is
// the order the fixed files, and then each entity's, are planned in.
func TestHTTPAPIConcerns_Registry(t *testing.T) {
	var names []string
	for _, c := range httpapiConcerns {
		names = append(names, c.Name)
	}
	want := []string{"core", "query", "values", "body", "ifmatch", "list", "get", "create", "update", "delete"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("httpapiConcerns = %v, want %v", names, want)
	}
}

// TestHTTPAPIFilePaths_Builders pins the two path builders' exact output.
func TestHTTPAPIFilePaths_Builders(t *testing.T) {
	if got, want := httpapiFixedFilePath("router"), "internal/gen/httpapi/router.go"; got != want {
		t.Errorf("httpapiFixedFilePath(router) = %q, want %q", got, want)
	}
	e := loadFixture(t, "full").Entities[0]
	if got, want := httpapiEntityFilePath(e, "update"), "internal/gen/httpapi/article_update.go"; got != want {
		t.Errorf("httpapiEntityFilePath(article, update) = %q, want %q", got, want)
	}
}

// TestHTTPAPIFilePaths_NoBuildConstraintSuffix is the store's first review
// focus applied to httpapi. go/build reads the last "_" segment of a file name
// as a GOOS, a GOARCH or "test": `note_windows.go` is silently left out of a
// Linux build and `item_test.go` is a test file. A per-entity file here ends in
// the endpoint -- list, get, create, update or delete, none a platform name --
// and a fixed file carries no underscore, so no entity name can make two paths
// equal or an entity's handler vanish from the build.
//
// The check is go/build's own MatchFile, not a re-implementation of its rule.
func TestHTTPAPIFilePaths_NoBuildConstraintSuffix(t *testing.T) {
	const entity = `
    fields:
      id: { type: uuid, pk: true }
      title: { type: string, required: true }
    sort: [id]
    endpoints: [list, get, create, update, delete]
`
	names := []string{"note_windows", "item_test", "blob_arm64", "router", "errors", "a", "a_list"}
	var b strings.Builder
	b.WriteString("entities:\n")
	for _, name := range names {
		fmt.Fprintf(&b, "  %s:%s", name, entity)
	}
	// Not validated, as the store's twin of this test: the validator rejects
	// note_windows, item_test and blob_arm64 (issue #73), and what is pinned
	// is that httpapi's own naming does not depend on that rejection.
	schema := parseUnvalidated(t, b.String())

	files, err := planHTTPAPIFiles(schema, testModulePath)
	if err != nil {
		t.Fatalf("planHTTPAPIFiles: %v", err)
	}
	// Eight fixed files, then five per entity.
	if want := 8 + 5*len(names); len(files) != want {
		t.Fatalf("planHTTPAPIFiles returned %d files, want %d", len(files), want)
	}

	ctxt := build.Default
	ctxt.GOOS, ctxt.GOARCH = "linux", "amd64"
	ctxt.OpenFile = func(string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("package httpapi\n")), nil
	}
	seen := map[string]bool{}
	for _, f := range files {
		dir, base := path.Split(f.Path)
		if want := genRoot + "/" + packageHTTPAPI + "/"; dir != want {
			t.Errorf("%s is not directly under %s", f.Path, want)
		}
		if strings.HasSuffix(base, "_test.go") {
			t.Errorf("%s would be compiled as a test file", f.Path)
		}
		ok, err := ctxt.MatchFile(dir, base)
		if err != nil {
			t.Fatalf("MatchFile(%s): %v", f.Path, err)
		}
		if !ok {
			t.Errorf("%s is excluded from a linux/amd64 build by its name alone", f.Path)
		}
		if seen[f.Path] {
			t.Errorf("%s is planned twice", f.Path)
		}
		seen[f.Path] = true
	}
}

// TestHTTPAPIFiles_AreModelFilesPlusEndpoint pins the claim of plan A.3 that
// replaces a row in internal/validate's fixed table: the files httpapi plans
// per entity are, one for one, the model package's file of that entity with
// "_<endpoint>" before the extension. Two httpapi files can then be equal, or
// differ only in case, only when two model files already are, which the
// validator rejects.
func TestHTTPAPIFiles_AreModelFilesPlusEndpoint(t *testing.T) {
	for name := range httpapiFixturePaths {
		t.Run(name, func(t *testing.T) {
			schema := loadFixture(t, name)
			generated, err := Generate(schema, testModulePath)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			modelBases := map[string]bool{}
			for p := range generated {
				if path.Dir(p) == genRoot+"/"+packageModel {
					modelBases[strings.TrimSuffix(path.Base(p), ".go")] = true
				}
			}
			endpoints := map[string]bool{"list": true, "get": true, "create": true, "update": true, "delete": true}
			for p := range generated {
				if path.Dir(p) != genRoot+"/"+packageHTTPAPI {
					continue
				}
				base := strings.TrimSuffix(path.Base(p), ".go")
				i := strings.LastIndexByte(base, '_')
				if i < 0 {
					continue // a fixed file
				}
				if !endpoints[base[i+1:]] {
					t.Errorf("%s ends in %q, which is not an endpoint", p, base[i+1:])
				}
				if !modelBases[base[:i]] {
					t.Errorf("%s is not a model file (%q) plus an endpoint", p, base[:i])
				}
			}
		})
	}
}

// httpapiHandlerKinds is every endpoint kind, in the order of ir.
var httpapiHandlerKinds = []ir.EndpointKind{ir.EndpointList, ir.EndpointGet, ir.EndpointCreate, ir.EndpointUpdate, ir.EndpointDelete}

// TestHTTPAPIHandlerName pins the five families by example, whole.
func TestHTTPAPIHandlerName(t *testing.T) {
	e := loadFixture(t, "full").Entities[0]
	for k, want := range map[ir.EndpointKind]string{
		ir.EndpointList:   "serveListArticle",
		ir.EndpointGet:    "serveGetArticle",
		ir.EndpointCreate: "serveCreateArticle",
		ir.EndpointUpdate: "serveUpdateArticle",
		ir.EndpointDelete: "serveDeleteArticle",
	} {
		if got := httpapiHandlerName(k, e); got != want {
			t.Errorf("httpapiHandlerName(%s, article) = %q, want %q", k, got, want)
		}
	}
}

// TestHTTPAPINames_AreInjective is plan A.3's argument as a test: two distinct
// (kind, entity) pairs give two distinct handler names. The entity names are
// every join of at most three words of a hostile vocabulary -- the five kinds
// themselves, "serve", and short words that make one join read two ways -- and
// the check is over all five kinds for each.
func TestHTTPAPINames_AreInjective(t *testing.T) {
	words := []string{"List", "Get", "Create", "Update", "Delete", "Serve", "A", "Article", "X1"}

	goNames := map[string]bool{}
	var extend func(prefix string, left int)
	extend = func(prefix string, left int) {
		if prefix != "" {
			goNames[prefix] = true
		}
		if left == 0 {
			return
		}
		for _, w := range words {
			extend(prefix+w, left-1)
		}
	}
	extend("", 3)

	owner := map[string]string{}
	for goName := range goNames {
		e := &ir.Entity{GoName: goName}
		for _, k := range httpapiHandlerKinds {
			name := httpapiHandlerName(k, e)
			pair := k.String() + "/" + goName
			if prev, dup := owner[name]; dup {
				t.Errorf("%q is the handler of both %s and %s", name, prev, pair)
			}
			owner[name] = pair
		}
	}
	if want := 5 * len(goNames); len(owner) != want {
		t.Errorf("%d distinct handler names for %d (kind, entity) pairs", len(owner), want)
	}
}

// httpapiFixedNameProblems returns what is wrong with names as the fixed
// declarations of package httpapi: a name of the form serve<Kind><Upper or
// digit>..., which a schema-derived handler name could equal, and an exported
// name other than the four of the public API (plan A.1), which a schema-derived
// name could not be told apart from.
func httpapiFixedNameProblems(names []string) []string {
	exported := map[string]bool{"NewRouter": true, "Hooks": true, "WithRequestID": true, "RequestID": true}
	var problems []string
	for _, n := range names {
		if strings.Contains(n, ".") {
			continue // a method: Receiver.Method
		}
		if rest, ok := strings.CutPrefix(n, "serve"); ok {
			for _, k := range httpapiHandlerKinds {
				kind := strings.ToUpper(k.String()[:1]) + k.String()[1:]
				if after, ok := strings.CutPrefix(rest, kind); ok && after != "" {
					if c := after[0]; c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
						problems = append(problems, n+": has the form of a handler name")
					}
				}
			}
		}
		if c := n[0]; c >= 'A' && c <= 'Z' && !exported[n] {
			problems = append(problems, n+": is exported and not part of the public API")
		}
	}
	return problems
}

// TestHTTPAPIFixedNames_CannotBeDerived is the other half of the argument: no
// fixed name -- the ones httpapi declares or will declare, the pending set
// included -- can be one a schema derives. It is run on two fixtures, because
// the set of fixed names varies with the schema.
//
// The guard is seen refusing: the same function is handed a list with a name of
// the handler shape and an exported name that is not in the API, and must name
// both.
func TestHTTPAPIFixedNames_CannotBeDerived(t *testing.T) {
	for _, name := range []string{"full", "http_shapes"} {
		t.Run(name, func(t *testing.T) {
			schema := loadFixture(t, name)
			derived := map[string]bool{}
			for _, e := range schema.Entities {
				for _, k := range httpapiHandlerKinds {
					derived[httpapiHandlerName(k, e)] = true
				}
			}
			var fixed []string
			for _, n := range append(httpapiDeclarations(schema), httpapiPendingDeclarations(schema)...) {
				if !derived[n] {
					fixed = append(fixed, n)
				}
			}
			if len(fixed) == 0 {
				t.Fatal("no fixed name: the test would pass on nothing")
			}
			if problems := httpapiFixedNameProblems(fixed); len(problems) != 0 {
				t.Errorf("fixed names that a schema could derive or that leak: %q", problems)
			}
		})
	}

	got := httpapiFixedNameProblems([]string{"serveGetX", "serveList", "serveGet1", "Leak", "NewRouter", "apiError.Error", "serveHTTP"})
	want := []string{
		"serveGetX: has the form of a handler name",
		"serveGet1: has the form of a handler name",
		"Leak: is exported and not part of the public API",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("httpapiFixedNameProblems = %q, want %q", got, want)
	}
}

// TestHTTPAPIRoutes_Full pins the route list. No concern emits a handler yet,
// so it is empty; each handler task extends this expectation with its routes.
func TestHTTPAPIRoutes_Full(t *testing.T) {
	if got := httpapiRoutes(loadFixture(t, "full")); len(got) != 0 {
		t.Errorf("httpapiRoutes(full) = %v, want none until a handler concern emits one", got)
	}
}

// TestHTTPAPIRoutes_Order drives the route collection with concerns that each
// return one route, to pin its order without waiting for the handlers: the
// entities in schema order, and per entity List, Create, Get, Update, Delete
// (plan A.4 and the determinism rule of the constraints) -- not the order of
// the registry, which is list, get, create, update, delete.
func TestHTTPAPIRoutes_Order(t *testing.T) {
	var concerns []httpapiConcern
	for _, k := range []string{"list", "get", "create", "update", "delete"} {
		concerns = append(concerns, httpapiConcern{
			Name: k,
			Routes: func(e *ir.Entity) []httpRoute {
				return []httpRoute{{Pattern: k + " " + e.Name}}
			},
		})
	}
	// A concern with no routes, as every task 0 stub is, takes no part.
	concerns = append(concerns, httpapiConcern{Name: "core"})

	got := httpapiRoutesFrom(concerns, loadFixture(t, "full"))
	var patterns []string
	for _, r := range got {
		patterns = append(patterns, r.Pattern)
	}
	want := []string{
		"list article", "create article", "get article", "update article", "delete article",
		"list user", "create user", "get user", "update user", "delete user",
	}
	if !reflect.DeepEqual(patterns, want) {
		t.Errorf("route order = %v, want %v", patterns, want)
	}
}

// httpapiUnion is what the declaration table predicts for httpapi: the names
// the concerns' templates emit and those still pending.
func httpapiUnion(s *ir.Schema) []string {
	return concatStrings(httpapiDeclarations(s), httpapiPendingDeclarations(s))
}

// TestHTTPAPIDeclarations_ExactSets pins, whole, every declaration spec §5.6
// predicts for package httpapi on the four fixtures whose conditions differ:
// the names emitted plus the names pending. A declaration moves from Pending to
// Declared in the commit that writes its template, and pinning the union keeps
// this test true across the move, so concerns written in parallel never edit it
// to say so.
//
// The sets are written out by hand, from plan A.3's table and its conditions,
// and not read from the code under test.
func TestHTTPAPIDeclarations_ExactSets(t *testing.T) {
	core := []string{
		"NewRouter", "Hooks",
		"apiError", "apiError.Error", "errorEnvelope", "errorBody", "respondError", "toAPIError",
		"writeJSON", "writeNoContent", "setCommonHeaders",
		"WithRequestID", "RequestID", "requestIDKey", "newRequestID", "isRequestID",
		"unroutedWriter", "unroutedWriter.WriteHeader", "unroutedWriter.Write",
	}
	cases := map[string][]string{
		// Every option present: a list, a path key, a body, a version on one
		// entity and none on the other, a filter of an enum and of a uuid, and
		// an entity that creates and gets (so locationOf).
		"full": concatStrings(core, []string{
			"locationOf",
			"parseQuery", "badQuery", "requireNoQuery", "parseLimit", "maxCursorLength", "checkCursor",
			"badPathKey", "parseUUIDValue", "parseTextValue", "parseEnumValue",
			"maxBodyBytes", "unknownField", "readJSONObject",
			"parseIfMatch", "refuseIfMatch", "setETag",
			"serveListArticle", "serveGetArticle", "serveCreateArticle", "serveUpdateArticle", "serveDeleteArticle",
			"serveListUser", "serveGetUser", "serveCreateUser", "serveUpdateUser", "serveDeleteUser",
		}),
		// Only a list: no requireNoQuery, no path key, no body, no If-Match, no
		// Location.
		"list_only": concatStrings(core, []string{
			"parseQuery", "badQuery", "parseLimit", "maxCursorLength", "checkCursor",
			"serveListNote",
		}),
		// No list, so none of the pagination names; no version, so refuseIfMatch
		// and neither parseIfMatch nor setETag; a uuid key and no filter.
		"no_list": concatStrings(core, []string{
			"locationOf",
			"parseQuery", "badQuery", "requireNoQuery",
			"badPathKey", "parseUUIDValue",
			"maxBodyBytes", "unknownField", "readJSONObject",
			"refuseIfMatch",
			"serveGetEvent", "serveCreateEvent", "serveUpdateEvent", "serveDeleteEvent",
		}),
		// A filter of every type and a key of four types: every value parser,
		// and a versioned and an unversioned entity with writes.
		"http_shapes": concatStrings(core, []string{
			"locationOf",
			"parseQuery", "badQuery", "requireNoQuery", "parseLimit", "maxCursorLength", "checkCursor",
			"badPathKey",
			"parseUUIDValue", "parseInt32Value", "parseInt64Value", "parseFloatValue", "parseDecimalValue",
			"parseBoolValue", "parseTimeValue", "parseTextValue", "parseEnumValue",
			"maxBodyBytes", "unknownField", "readJSONObject",
			"parseIfMatch", "refuseIfMatch", "setETag",
			"serveGetCounter", "serveDeleteCounter",
			"serveListEntry", "serveCreateEntry",
			"serveListItem", "serveGetItem", "serveCreateItem", "serveUpdateItem", "serveDeleteItem",
			"serveGetMeasure",
			"serveListPage", "serveGetPage", "serveUpdatePage", "serveDeletePage",
		}),
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			assertStringSetsEqual(t, "httpapi's predicted declarations", httpapiUnion(loadFixture(t, name)), want)
		})
	}

	if got := httpapiUnion(&ir.Schema{}); len(got) != 0 {
		t.Errorf("the empty schema predicts %v for httpapi, want nothing: it renders no file", got)
	}
}

// assertHTTPAPIHandlerFamily is the one test every handler concern runs for its
// declarations: serve<Kind><Entity> is predicted for each entity that declares
// the endpoint, entity by entity, and for no other. The schema has three
// entities: a declares the kind alone, b every kind but it, c all five.
func assertHTTPAPIHandlerFamily(t *testing.T, kind string, predicted func(*ir.Schema) []string) {
	t.Helper()

	all := []string{"list", "get", "create", "update", "delete"}
	var others []string
	for _, k := range all {
		if k != kind {
			others = append(others, k)
		}
	}
	schema := loadSchemaFromYAML(t, httpapiEndpointsSchema(t, kind, strings.Join(others, ", "), strings.Join(all, ", ")))

	name := "serve" + strings.ToUpper(kind[:1]) + kind[1:]
	assertStringSetsEqual(t, "the "+kind+" concern's declarations", predicted(schema), []string{name + "A", name + "C"})
}

// TestHTTPAPIDeclarations_NoneIsPredictedTwice:a name listed both as declared
// and as pending, or twice by two concerns, is a row that was copied instead of
// moved.
func TestHTTPAPIDeclarations_NoneIsPredictedTwice(t *testing.T) {
	for name := range httpapiFixturePaths {
		t.Run(name, func(t *testing.T) {
			schema := loadFixture(t, name)
			seen := map[string]bool{}
			for _, n := range httpapiUnion(schema) {
				if seen[n] {
					t.Errorf("%s is predicted twice", n)
				}
				seen[n] = true
			}
		})
	}
}
