package gen

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// wantCoreHTTPImports is the exact import set the plan must carry for each
// httpapi file the core concern owns -- router.go, errors.go, respond.go and
// requestid.go -- for the schema the fixture holds (see wantHTTPAPIImports).
//
// Two of the four depend on the schema, and the table says how, fixture by
// fixture, instead of computing it: router.go imports hooks when some entity
// has a write endpoint (the Hooks struct has a field for it), and respond.go
// imports net/url when one entity has create and get (locationOf escapes the
// key). errors.go and requestid.go answer the same for every schema.
//
// Each list is in the order sort.Strings gives, which is the order the plan
// carries: byte order, so "errors" comes before "example.com/..." and
// "strconv" after "net/http".
func wantCoreHTTPImports(t *testing.T, fixture, path, modulePath string) []string {
	t.Helper()

	var hooks, location bool
	switch fixture {
	case "full", "no_list", "http_shapes":
		hooks, location = true, true
	case "list_only":
		hooks, location = false, false
	case "store_times":
		// get and delete: a write, so hooks; no create, so no Location.
		hooks, location = true, false
	default:
		t.Fatalf("wantCoreHTTPImports: the test knows nothing of fixture %q", fixture)
	}

	gen := modulePath + "/internal/gen/"
	switch {
	case strings.HasSuffix(path, "/httpapi/router.go"):
		if hooks {
			return []string{gen + "hooks", gen + "store", "net/http"}
		}
		return []string{gen + "store", "net/http"}
	case strings.HasSuffix(path, "/httpapi/errors.go"):
		return []string{
			"encoding/json", "errors", gen + "hooks", gen + "model", gen + "store",
			"log/slog", "net/http", "strconv",
		}
	case strings.HasSuffix(path, "/httpapi/respond.go"):
		if location {
			return []string{"encoding/json", "fmt", "net/http", "net/url", "strconv"}
		}
		return []string{"encoding/json", "fmt", "net/http", "strconv"}
	case strings.HasSuffix(path, "/httpapi/requestid.go"):
		return []string{"context", "crypto/rand", "encoding/hex", "log/slog", "net/http"}
	}
	t.Fatalf("wantCoreHTTPImports: the core concern owns no file %s", path)
	return nil
}

// TestHTTPAPICoreDeclarations_Full pins, whole, what the core concern emits on
// the full fixture (plan A.3): every name of the four files has its template,
// so the concern has nothing left pending.
func TestHTTPAPICoreDeclarations_Full(t *testing.T) {
	schema := loadFixture(t, "full")
	assertStringSetsEqual(t, "the core concern's declarations",
		httpapiCoreDeclared(schema), []string{
			"NewRouter", "Hooks",
			"apiError", "apiError.Error", "errorEnvelope", "errorBody", "respondError", "toAPIError",
			"writeJSON", "writeNoContent", "setCommonHeaders", "locationOf",
			"WithRequestID", "RequestID", "requestIDKey", "newRequestID", "isRequestID",
			"unroutedWriter", "unroutedWriter.WriteHeader", "unroutedWriter.Write",
		})
	if httpapiCoreConcern.Pending != nil {
		t.Errorf("the core concern still has pending declarations: %v", httpapiCoreConcern.Pending(schema))
	}
}

// TestHTTPAPICoreDeclarations_LocationOf: locationOf is emitted when ONE entity
// has both create and get, not when some entity has create and another has get
// (plan A.3): the Location header names the entity's own get route.
func TestHTTPAPICoreDeclarations_LocationOf(t *testing.T) {
	has := func(src string) bool {
		schema := loadSchemaFromYAML(t, src)
		for _, n := range httpapiCoreDeclared(schema) {
			if n == "locationOf" {
				return true
			}
		}
		return false
	}
	entity := func(name, endpoints string) string {
		return "  " + name + ":\n    fields:\n      id: { type: uuid, pk: true }\n    endpoints: [" + endpoints + "]\n"
	}

	if has("entities:\n" + entity("a", "create") + entity("b", "get")) {
		t.Error("locationOf is declared when create and get are on two different entities")
	}
	if !has("entities:\n" + entity("a", "create, get") + entity("b", "list")) {
		t.Error("locationOf is not declared when one entity has create and get")
	}
}

// coreShape builds a schema of the entities given, each `name: endpoints`,
// every one with a uuid key.
func coreShape(t *testing.T, entities ...[2]string) *ir.Schema {
	t.Helper()

	var b strings.Builder
	b.WriteString("entities:\n")
	for _, e := range entities {
		b.WriteString("  " + e[0] + ":\n    fields:\n      id: { type: uuid, pk: true }\n    endpoints: [" + e[1] + "]\n")
	}
	return loadSchemaFromYAML(t, b.String())
}

// coreShapes are one-entity and two-entity schemas that differ in what the core
// templates depend on: which sentinels the store declares, and whether a
// Location helper is called for. Each says what the core data must be for it.
var coreShapes = []struct {
	name     string
	entities [][2]string
	want     sentinelFlags
	location bool
}{
	{"get only", [][2]string{{"a", "get"}}, sentinelFlags{}, false},
	{"list only", [][2]string{{"a", "list"}}, sentinelFlags{List: true}, false},
	{"create only", [][2]string{{"a", "create"}}, sentinelFlags{Write: true}, false},
	{"update only", [][2]string{{"a", "update"}}, sentinelFlags{Write: true}, false},
	{"delete only", [][2]string{{"a", "delete"}}, sentinelFlags{Write: true}, false},
	{"list on one, delete on another", [][2]string{{"a", "list"}, {"b", "delete"}}, sentinelFlags{List: true, Write: true}, false},
	{"create and get", [][2]string{{"a", "create, get"}}, sentinelFlags{Write: true}, true},
	{"create on one, get on another", [][2]string{{"a", "create"}, {"b", "get"}}, sentinelFlags{Write: true}, false},
}

// TestCoreData_Full pins, whole, what the core templates are given for the full
// fixture: a hooks field per entity that writes, in schema order; every
// sentinel the store declares; the Location helper. No route yet: the handler
// tasks register them.
func TestCoreData_Full(t *testing.T) {
	got, err := httpapiCoreData(loadFixture(t, "full"), testModulePath, httpapiRoutes(loadFixture(t, "full")))
	if err != nil {
		t.Fatalf("httpapiCoreData: %v", err)
	}
	want := coreData{
		Routes: nil,
		HookFields: []hookField{
			{Name: "Article", Type: "hooks.ArticleHooks"},
			{Name: "User", Type: "hooks.UserHooks"},
		},
		Sentinels:   sentinelFlags{List: true, Write: true},
		HasLocation: true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("httpapiCoreData(full) =\n%#v\nwant\n%#v", got, want)
	}
}

// TestCoreData_ListOnly: an entity that only lists has no hooks field, no
// write sentinel and no Location helper, and keeps the two list sentinels.
func TestCoreData_ListOnly(t *testing.T) {
	got, err := httpapiCoreData(loadFixture(t, "list_only"), testModulePath, nil)
	if err != nil {
		t.Fatalf("httpapiCoreData: %v", err)
	}
	want := coreData{Sentinels: sentinelFlags{List: true}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("httpapiCoreData(list_only) =\n%#v\nwant\n%#v", got, want)
	}
}

// TestCoreData_SentinelsFollowTheStore: each flag is the condition under which
// the store declares the sentinels it stands for (step 7 plan, B.3) -- a list
// for ErrInvalidQuery and ErrInvalidCursor, any write for ErrConflict,
// ErrVersionConflict and ErrInvalidValue -- and not a looser one. A branch of
// toAPIError naming a sentinel the store did not declare does not compile.
func TestCoreData_SentinelsFollowTheStore(t *testing.T) {
	for _, tt := range coreShapes {
		t.Run(tt.name, func(t *testing.T) {
			got, err := httpapiCoreData(coreShape(t, tt.entities...), testModulePath, nil)
			if err != nil {
				t.Fatalf("httpapiCoreData: %v", err)
			}
			if got.Sentinels != tt.want {
				t.Errorf("Sentinels = %+v, want %+v", got.Sentinels, tt.want)
			}
			if got.HasLocation != tt.location {
				t.Errorf("HasLocation = %v, want %v", got.HasLocation, tt.location)
			}
		})
	}
}

// TestCoreImports_Shapes pins the import set of the four core files on schemas
// that differ in exactly the two ways the set depends on: whether an entity
// writes, and whether one creates and gets. The fixtures cover each of the
// three combinations they meet; this one names the fourth, a write that is not
// a create-and-get, on its own.
func TestCoreImports_Shapes(t *testing.T) {
	const gen = testModulePath + "/internal/gen/"
	tests := []struct {
		name     string
		entities [][2]string
		router   []string
		respond  []string
		files    int
	}{
		{
			"nothing but a get",
			[][2]string{{"a", "get"}},
			[]string{gen + "store", "net/http"},
			[]string{"encoding/json", "fmt", "net/http", "strconv"},
			4,
		},
		{
			"a create without a get",
			[][2]string{{"a", "create"}},
			[]string{gen + "hooks", gen + "store", "net/http"},
			[]string{"encoding/json", "fmt", "net/http", "strconv"},
			4,
		},
		{
			"a create and a get",
			[][2]string{{"a", "create, get"}},
			[]string{gen + "hooks", gen + "store", "net/http"},
			[]string{"encoding/json", "fmt", "net/http", "net/url", "strconv"},
			4,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files, err := planHTTPAPICoreFixed(coreShape(t, tt.entities...), testModulePath)
			if err != nil {
				t.Fatalf("planHTTPAPICoreFixed: %v", err)
			}
			if len(files) != tt.files {
				t.Fatalf("planned %d core files, want %d", len(files), tt.files)
			}
			got := map[string][]string{}
			for _, f := range files {
				got[f.Path] = f.Imports
			}
			if g := got["internal/gen/httpapi/router.go"]; !reflect.DeepEqual(g, tt.router) {
				t.Errorf("router.go imports = %v, want %v", g, tt.router)
			}
			if g := got["internal/gen/httpapi/respond.go"]; !reflect.DeepEqual(g, tt.respond) {
				t.Errorf("respond.go imports = %v, want %v", g, tt.respond)
			}
		})
	}
}

// TestCoreData_RejectsAPatternWithoutAMethod is the guard on plan B.3. The
// router registers "METHOD /path" patterns only: a method-less pattern such as
// "/articles/{id}" makes a user's own `GET /`, `GET /{x}/{id}` or
// `GET /{path...}` panic at registration (measured, plan C.1), which would cost
// the user spec §6.2's escape hatch 2. A handler task that registered one would
// find out here, with the pattern named, and not in a user's main.go.
func TestCoreData_RejectsAPatternWithoutAMethod(t *testing.T) {
	tests := []struct {
		pattern string
		want    string
	}{
		{"/articles/{id}", `gen: route pattern "/articles/{id}" has no method: the router registers "METHOD /path" patterns only, because a pattern without a method conflicts with the user's own routes (plan B.3)`},
		{"get /articles", `gen: route pattern "get /articles" has no method: the router registers "METHOD /path" patterns only, because a pattern without a method conflicts with the user's own routes (plan B.3)`},
		{"GET articles", `gen: route pattern "GET articles" has no method: the router registers "METHOD /path" patterns only, because a pattern without a method conflicts with the user's own routes (plan B.3)`},
		{"", `gen: route pattern "" has no method: the router registers "METHOD /path" patterns only, because a pattern without a method conflicts with the user's own routes (plan B.3)`},
	}
	for _, tt := range tests {
		t.Run(tt.pattern, func(t *testing.T) {
			_, err := httpapiCoreData(loadFixture(t, "full"), testModulePath,
				[]httpRoute{{Pattern: tt.pattern, Handler: "serveListArticle", Store: "nil"}})
			if err == nil {
				t.Fatal("httpapiCoreData accepted the pattern")
			}
			if err.Error() != tt.want {
				t.Errorf("error =\n%s\nwant\n%s", err.Error(), tt.want)
			}
		})
	}

	if _, err := httpapiCoreData(loadFixture(t, "full"), testModulePath,
		[]httpRoute{{Pattern: "GET /articles/{id}", Handler: "serveGetArticle", Store: "nil"}}); err != nil {
		t.Errorf("httpapiCoreData refused a pattern with a method: %v", err)
	}
}

// TestHTTPAPIStoreExpr: the expression a route hands its handler constructor.
// An entity with a write has a hooks field and the store takes it; one without
// has none, and naming one would not compile. A store holds no state, so it is
// built inline, once per route, and no variable derived from the schema exists
// in NewRouter (plan A.1).
func TestHTTPAPIStoreExpr(t *testing.T) {
	full := loadFixture(t, "full")
	if got, want := httpapiStoreExpr(full.Lookup("article")), "&store.ArticleStore{DB: db, Hooks: h.Article}"; got != want {
		t.Errorf("httpapiStoreExpr(article) = %q, want %q", got, want)
	}
	listOnly := loadFixture(t, "list_only")
	if got, want := httpapiStoreExpr(listOnly.Lookup("note")), "&store.NoteStore{DB: db}"; got != want {
		t.Errorf("httpapiStoreExpr(note) = %q, want %q", got, want)
	}
}

// renderCoreFile renders the core file at path for s, with the routes given,
// exactly as Generate would: planned, executed, formatted.
func renderCoreFile(t *testing.T, s *ir.Schema, routes []httpRoute, path string) string {
	t.Helper()

	data, err := httpapiCoreData(s, testModulePath, routes)
	if err != nil {
		t.Fatalf("httpapiCoreData: %v", err)
	}
	files := httpapiCoreFiles(s, testModulePath, data)
	for _, f := range files {
		if f.Path != path {
			continue
		}
		tmpl, err := newTemplate(templatesFS, templateGlob)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := render(tmpl, f)
		if err != nil {
			t.Fatalf("render %s: %v", path, err)
		}
		out, err := format(path, raw)
		if err != nil {
			t.Fatalf("format %s: %v", path, err)
		}
		return string(out)
	}
	t.Fatalf("the core concern plans no %s", path)
	return ""
}

// fromMarker returns the part of src that starts at marker.
func fromMarker(t *testing.T, src, marker string) string {
	t.Helper()

	i := strings.Index(src, marker)
	if i < 0 {
		t.Fatalf("%q is not in:\n%s", marker, src)
	}
	return src[i:]
}

// TestRouterTemplate_RegistersEachRoute: one mux.Handle per route, in the order
// the routes were given, each with its store built inline. The handler tasks
// supply the routes; the template only writes them.
func TestRouterTemplate_RegistersEachRoute(t *testing.T) {
	full := loadFixture(t, "full")
	article, user := full.Lookup("article"), full.Lookup("user")
	routes := []httpRoute{
		{Pattern: "GET /articles", Handler: "serveListArticle", Store: httpapiStoreExpr(article)},
		{Pattern: "GET /articles/{id}", Handler: "serveGetArticle", Store: httpapiStoreExpr(article)},
		{Pattern: "DELETE /users/{id}", Handler: "serveDeleteUser", Store: httpapiStoreExpr(user)},
	}

	got := fromMarker(t, renderCoreFile(t, full, routes, "internal/gen/httpapi/router.go"), "func NewRouter(")
	want := `func NewRouter(db store.DB, h Hooks) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("GET /articles", serveListArticle(&store.ArticleStore{DB: db, Hooks: h.Article}))
	mux.Handle("GET /articles/{id}", serveGetArticle(&store.ArticleStore{DB: db, Hooks: h.Article}))
	mux.Handle("DELETE /users/{id}", serveDeleteUser(&store.UserStore{DB: db, Hooks: h.User}))
	return mux
}
`
	if got != want {
		t.Errorf("NewRouter =\n%s\nwant\n%s", got, want)
	}
}

// TestRouterTemplate_NoRoutes: with no route, NewRouter is the empty mux, and
// the Hooks struct of a schema with no write is empty. A router with nothing to
// register is still a valid one to hang a user's routes on.
func TestRouterTemplate_NoRoutes(t *testing.T) {
	src := renderCoreFile(t, loadFixture(t, "list_only"), nil, "internal/gen/httpapi/router.go")

	gotHooks, _, _ := strings.Cut(fromMarker(t, src, "type Hooks struct"), "\n")
	if want := "type Hooks struct{}"; gotHooks != want {
		t.Errorf("Hooks = %q, want %q", gotHooks, want)
	}

	got := fromMarker(t, src, "func NewRouter(")
	want := `func NewRouter(db store.DB, h Hooks) *http.ServeMux {
	mux := http.NewServeMux()
	return mux
}
`
	if got != want {
		t.Errorf("NewRouter =\n%s\nwant\n%s", got, want)
	}
}

// TestRouterTemplate_HooksFields: one field per entity that writes, in schema
// order, typed with the entity's hooks interface; an entity that does not write
// has none.
func TestRouterTemplate_HooksFields(t *testing.T) {
	src := renderCoreFile(t, loadFixture(t, "full"), nil, "internal/gen/httpapi/router.go")
	got, _, _ := strings.Cut(fromMarker(t, src, "type Hooks struct"), "\n\n")
	want := `type Hooks struct {
	Article hooks.ArticleHooks
	User    hooks.UserHooks
}`
	if got != want {
		t.Errorf("Hooks =\n%s\nwant\n%s", got, want)
	}
}

// TestHTTPAPICore_CompilesForEveryShape builds the generated module for each of
// coreShapes. The golden fixtures meet the core templates' conditions through
// more than one branch each (a fixture that has no list also has a write), so
// the compile tier over them cannot see a branch of toAPIError that names a
// sentinel the store did not declare, or an import that only one shape leaves
// unused. Here every shape is its own module, built once, and a get-only
// schema, which has the ErrNotFound case and nothing else, is one of them.
func TestHTTPAPICore_CompilesForEveryShape(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the compile tier under -short: it shells out to `go build`")
	}

	dir := t.TempDir()
	writeTempModule(t, dir)
	for i, tt := range coreShapes {
		sub := fmt.Sprintf("shape%d", i)
		files, err := Generate(coreShape(t, tt.entities...), compileModule+"/"+sub)
		if err != nil {
			t.Fatalf("Generate %q: %v", tt.name, err)
		}
		for p, src := range files {
			dst := filepath.Join(dir, sub, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dst, src, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the generated code does not compile: %v\n%s", err, out)
	}
}
