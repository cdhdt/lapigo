package gen

import (
	"fmt"
	"sort"
	"strings"

	"github.com/cdhdt/lapigo/internal/ir"
)

// The httpapi core concern: the four files every httpapi package carries --
// router.go, errors.go, respond.go and requestid.go (step 8 plan, A.2, task 1).
//
//   - router.go: NewRouter and the Hooks struct (plan A.1).
//   - errors.go: apiError, the envelope's types, respondError and toAPIError,
//     the one place an error becomes a status, a code and a message.
//   - respond.go: the writers every handler ends in, and locationOf.
//   - requestid.go: the middleware of spec §6.9.6, and the interception of the
//     mux's own 404 and 405 (plan B.3).
//
// The handlers are other concerns' (list, get, create, update, delete); this
// one only registers the routes they return (httpapiRoutes), and knows which
// sentinels of the store it must map.

var httpapiCoreConcern = httpapiConcern{
	Name:      "core",
	PlanFixed: planHTTPAPICoreFixed,
	Declared:  httpapiCoreDeclared,
}

// httpapiCoreFileNames is the four files of the concern, in plan order.
var httpapiCoreFileNames = []string{"router", "errors", "respond", "requestid"}

// storeImportPath is the import path of the target project's generated store
// package, the counterpart of modelImportPath and hooksImportPath: every
// httpapi file that names store.DB, a store type or one of its sentinels.
func storeImportPath(modulePath string) string {
	return modulePath + "/" + genRoot + "/" + packageStore
}

// hookField is one field of the generated Hooks struct: an entity that has a
// write endpoint, and the hooks interface that entity's store takes.
type hookField struct {
	// Name is the entity's Go name; Type its hooks interface as httpapi writes
	// it, "hooks.<Name>Hooks".
	Name string
	Type string
}

// sentinelFlags says which sentinels of package store toAPIError maps. Each is
// the condition under which the store declares them (step 7 plan, B.3), and
// not a looser one: a branch naming a sentinel the store did not declare is a
// file that does not compile.
type sentinelFlags struct {
	// List: some entity lists, so store declares ErrInvalidQuery and
	// ErrInvalidCursor.
	List bool
	// Write: some entity creates, updates or deletes, so store declares
	// ErrConflict, ErrVersionConflict and ErrInvalidValue.
	Write bool
}

// coreData is what the four core templates render. Every decision is made here,
// in Go (spec §5.1); each file reads the members it needs and ignores the rest.
type coreData struct {
	fileData

	// Routes are the routes NewRouter registers, in httpapiRoutes' order.
	Routes []httpRoute
	// HookFields are the fields of Hooks, in schema order.
	HookFields []hookField
	// Sentinels are the store sentinels errors.go maps.
	Sentinels sentinelFlags
	// HasLocation is true when some entity has create and get: respond.go then
	// declares locationOf, and imports net/url for it.
	HasLocation bool
}

// httpapiStoreExpr is the expression a route hands its handler constructor: the
// entity's store, built inline from NewRouter's db and, when the entity has a
// write endpoint and so a Hooks field, its hooks. It is the Store of every
// httpRoute the handler concerns return.
func httpapiStoreExpr(e *ir.Entity) string {
	storeType, _, _ := storeTypeIdents(e.GoName)
	expr := "&store." + storeType + "{DB: db"
	if hasAnyWrite(e) {
		expr += ", Hooks: h." + e.GoName
	}
	return expr + "}"
}

// checkRoutePattern refuses a route pattern that does not start with an HTTP
// method and a path ("GET /articles"). The router registers method-qualified
// patterns only (plan B.3, measured in C.1): a pattern without a method
// conflicts with the user's own `GET /`, `GET /{x}/{id}` and `GET /{path...}`
// and makes their registration panic, which would cost spec §6.2's escape
// hatch 2.
func checkRoutePattern(pattern string) error {
	method, path, ok := strings.Cut(pattern, " ")
	valid := ok && method != "" && strings.HasPrefix(path, "/")
	for _, c := range method {
		if c < 'A' || c > 'Z' {
			valid = false
		}
	}
	if !valid {
		return fmt.Errorf("gen: route pattern %q has no method: the router registers \"METHOD /path\" "+
			"patterns only, because a pattern without a method conflicts with the user's own routes (plan B.3)", pattern)
	}
	return nil
}

// httpapiCoreData decides everything the core templates render for s, given the
// routes the handler concerns registered. It sets no fileData: each file's
// imports are its own (httpapiCoreFiles).
func httpapiCoreData(s *ir.Schema, _ string, routes []httpRoute) (coreData, error) {
	data := coreData{
		Routes: routes,
		Sentinels: sentinelFlags{
			List:  anyEntityHTTP(s, (*ir.Entity).HasList),
			Write: anyEntityHTTP(s, hasAnyWrite),
		},
		HasLocation: anyEntityHTTP(s, func(e *ir.Entity) bool { return e.HasCreate() && e.HasGet() }),
	}
	for _, r := range routes {
		if err := checkRoutePattern(r.Pattern); err != nil {
			return coreData{}, err
		}
	}
	for _, e := range s.Entities {
		if hasAnyWrite(e) {
			data.HookFields = append(data.HookFields, hookField{Name: e.GoName, Type: "hooks." + e.GoName + "Hooks"})
		}
	}
	return data, nil
}

// httpapiCoreImports is the import set of one core file, sorted. Each path is
// there for a declaration the file emits, and a file that does not emit it
// must not carry the import: the formatter does not remove one (spec §5.2), so
// the compile tier is what catches a wrong set.
func httpapiCoreImports(name string, data coreData, modulePath string) []string {
	var imports []string
	switch name {
	case "router":
		imports = []string{"net/http", storeImportPath(modulePath)}
		if len(data.HookFields) != 0 {
			imports = append(imports, hooksImportPath(modulePath))
		}
	case "errors":
		imports = []string{
			"encoding/json", "errors", "log/slog", "net/http", "strconv",
			hooksImportPath(modulePath), modelImportPath(modulePath), storeImportPath(modulePath),
		}
	case "respond":
		imports = []string{"encoding/json", "fmt", "net/http", "strconv"}
		if data.HasLocation {
			imports = append(imports, "net/url")
		}
	case "requestid":
		imports = []string{"context", "crypto/rand", "encoding/hex", "log/slog", "net/http"}
	}
	// Sorted before it leaves the function: the plan's import sets are in byte
	// order (OutputFile.Imports).
	sort.Strings(imports)
	return imports
}

// httpapiCoreFiles is the four files of the concern for the data given.
func httpapiCoreFiles(_ *ir.Schema, modulePath string, data coreData) []OutputFile {
	var files []OutputFile
	for _, name := range httpapiCoreFileNames {
		d := data
		d.fileData = fileData{Package: packageHTTPAPI, Imports: httpapiCoreImports(name, data, modulePath)}
		files = append(files, OutputFile{
			Path:     httpapiFixedFilePath(name),
			Package:  packageHTTPAPI,
			Imports:  d.Imports,
			Template: "httpapi/" + name + ".go",
			Data:     d,
		})
	}
	return files
}

// routesOf is httpapiRoutes, reached through a variable. The registry
// (httpapiConcerns) holds this concern, and this concern's plan needs the
// registry's routes; a direct call is an initialization cycle, which Go refuses
// to compile. Assigned in init, once, and never changed.
var routesOf func(*ir.Schema) []httpRoute

func init() { routesOf = httpapiRoutes }

// planHTTPAPICoreFixed plans the four core files, always.
func planHTTPAPICoreFixed(s *ir.Schema, modulePath string) ([]OutputFile, error) {
	data, err := httpapiCoreData(s, modulePath, routesOf(s))
	if err != nil {
		return nil, err
	}
	return httpapiCoreFiles(s, modulePath, data), nil
}

// httpapiCoreDeclared is what the core concern's templates emit for s (plan
// A.3), keyed as declarationSet keys them. locationOf is conditional on one
// entity having create and get: the Location header of a create is the
// entity's own get route, and an entity that creates and does not get has no
// such route.
func httpapiCoreDeclared(s *ir.Schema) []string {
	out := []string{
		// router.go
		"NewRouter", "Hooks",
		// errors.go
		"apiError", "apiError.Error", "errorEnvelope", "errorBody", "respondError", "toAPIError",
		// respond.go
		"writeJSON", "writeNoContent", "setCommonHeaders",
		// requestid.go
		"WithRequestID", "RequestID", "requestIDKey", "newRequestID", "isRequestID",
		"unroutedWriter", "unroutedWriter.WriteHeader", "unroutedWriter.Write",
	}
	if anyEntityHTTP(s, func(e *ir.Entity) bool { return e.HasCreate() && e.HasGet() }) {
		out = append(out, "locationOf")
	}
	return out
}
