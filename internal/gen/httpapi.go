package gen

import (
	"fmt"
	"strings"

	"github.com/cdhdt/lapigo/internal/ir"
)

// This file is the httpapi package's registry (step 8 of the build order,
// issue #29), the twin of store.go. It exists so that the package can be
// written by several people at once.
//
// The generated httpapi is split into files by concern -- core, query, values,
// body, ifmatch, and one per endpoint -- and the generator follows the same
// split: one Go file, one template, one test file and one set of goldens per
// concern. What a concern contributes to the shared machinery -- the files it
// plans, the routes it registers, the declarations it will emit and those it has
// not emitted yet -- is an httpapiConcern value, and this file is the only place
// that adds them up. plan.go calls planHTTPAPIFiles and names.go calls
// httpapiDeclarations and httpapiPendingDeclarations; neither of them changes
// again when a concern's template is written.
//
// Every file of the package is planned from the start, at its final path, with
// a stub template that renders the header and the package clause and nothing
// else (errors.go also carries apiError, the one type the others are written
// against). A concern fills its stubs in; it never moves a path.
//
// The files, and the conditions under which each exists, are the step 8 plan's
// A.2; the declarations they carry and the conditions of those, its A.3.

// httpRoute is one route NewRouter registers: a Go 1.22 "METHOD /path" pattern,
// the handler constructor it is served by, and the store it is given. All three
// are Go text, decided here and written by the template.
type httpRoute struct {
	// Pattern is the mux pattern, e.g. "GET /articles/{id}".
	Pattern string
	// Handler is the handler constructor, e.g. "serveGetArticle".
	Handler string
	// Store is the expression the constructor is given, e.g.
	// "&store.ArticleStore{DB: db, Hooks: h.Article}".
	Store string
}

// httpapiConcern is what one concern of the httpapi package contributes.
type httpapiConcern struct {
	// Name names the concern, in an error message and in the registry: "core",
	// "query", "values", "body", "ifmatch", or an endpoint ("list", "get",
	// "create", "update", "delete"). For an endpoint it is also the last
	// segment of the concern's per-entity file name (httpapiEntityFilePath).
	Name string
	// PlanFixed returns the concern's schema-wide files, or nil.
	PlanFixed func(s *ir.Schema, modulePath string) ([]OutputFile, error)
	// PlanEntity returns the concern's file for e, or nil when e's endpoints do
	// not call for one.
	PlanEntity func(e *ir.Entity, modulePath string) ([]OutputFile, error)
	// Routes returns the routes the concern registers for e. It is nil until
	// the task that writes the handler has merged.
	Routes func(e *ir.Entity) []httpRoute
	// Declared returns the top-level declarations the concern's templates emit
	// for s, keyed as declarationSet keys them ("unroutedWriter.Write").
	Declared func(s *ir.Schema) []string
	// Pending returns the declarations spec §5.6 predicts for the concern whose
	// template does not emit them yet. A declaration moves from here to
	// Declared in the commit that writes its template, and the test that a
	// pending name is absent from the output is what forces that.
	Pending func(s *ir.Schema) []string
}

// httpapiConcerns is every concern of the httpapi package, in plan order: the
// core, then the helpers the handlers are built from, then the five endpoints.
// The order is observable. The fixed files of the package are planned in it
// (router, errors, respond, requestid, query, values, body, ifmatch) and so are
// each entity's files (list, get, create, update, delete).
var httpapiConcerns = []httpapiConcern{
	httpapiCoreConcern,
	httpapiQueryConcern,
	httpapiValuesConcern,
	httpapiBodyConcern,
	httpapiIfMatchConcern,
	httpapiListConcern,
	httpapiGetConcern,
	httpapiCreateConcern,
	httpapiUpdateConcern,
	httpapiDeleteConcern,
}

// httpapiRouteOrder is the order the routes of one entity are registered in,
// by the name of the concern that owns each. It is not the registry's order:
// the registry reads list, get, create, update, delete, the routes read list,
// create, get, update, delete -- the collection, then the resource -- and the
// registration order is part of the generated file, so it is stated, not
// derived from a map or from a slice that happens to be in the right order.
var httpapiRouteOrder = []string{"list", "create", "get", "update", "delete"}

// httpapiFixedFilePath is the path of one of the httpapi package's fixed files.
// A fixed file's name carries no underscore, which is what keeps it from ever
// equalling a per-entity file (httpapiEntityFilePath): those always end in
// "_<endpoint>.go".
func httpapiFixedFilePath(name string) string {
	return genRoot + "/" + packageHTTPAPI + "/" + name + ".go"
}

// httpapiEntityFilePath is the path of e's file for endpoint.
//
// "<entity>_<endpoint>.go" and not "<entity>.go", which is how model and hooks
// name theirs: go/build reads the last "_" segment of a file name as a GOOS, a
// GOARCH or "test", so `note_windows.go` is silently left out of a Linux build
// and `item_test.go` is compiled as a test. The last segment here is always an
// endpoint -- list, get, create, update or delete, none of them a platform name
// -- and contains no underscore, so the mapping from (entity, endpoint) to a
// path is injective whatever the entity is called: "a_list" with endpoint get is
// "a_list_get.go", "a" with endpoint list is "a_list.go". It is also the model
// file of the entity plus "_<endpoint>", which is why two httpapi files cannot
// collide, in case or otherwise, unless two model files already do, which the
// validator rejects.
func httpapiEntityFilePath(e *ir.Entity, endpoint string) string {
	return genRoot + "/" + packageHTTPAPI + "/" + e.Name + "_" + endpoint + ".go"
}

// httpapiHandlerName is the name of the constructor of e's handler for k:
// "serve", the kind and the entity's Go name -- serveListArticle,
// serveGetArticle, serveCreateArticle, serveUpdateArticle, serveDeleteArticle.
//
// It is the only schema-derived name package httpapi declares (plan A.3). No
// word of the kind is a prefix of another, so what follows "serve" names the
// kind without ambiguity and the rest is the entity's Go name exactly: two
// distinct (kind, entity) pairs give two distinct names
// (TestHTTPAPINames_AreInjective). A fixed name is never of the form "serve" +
// kind + upper-case letter or digit (TestHTTPAPIFixedNames_CannotBeDerived).
func httpapiHandlerName(k ir.EndpointKind, e *ir.Entity) string {
	kind := k.String()
	return "serve" + strings.ToUpper(kind[:1]) + kind[1:] + e.GoName
}

// planHTTPAPIFiles returns every file of the httpapi package for s, in plan
// order: each concern's fixed files in registry order, then, entity by entity
// in schema order, each concern's per-entity files.
//
// A schema with no entity plans nothing: the package imports store.DB, which an
// empty schema does not have either, and there is nothing to route. That keeps
// the empty project's tree the one internal/validate's fixed-name table
// describes, and httpapi out of that table (plan A.3).
func planHTTPAPIFiles(s *ir.Schema, modulePath string) ([]OutputFile, error) {
	if len(s.Entities) == 0 {
		return nil, nil
	}

	var files []OutputFile
	for _, c := range httpapiConcerns {
		if c.PlanFixed == nil {
			continue
		}
		fixed, err := c.PlanFixed(s, modulePath)
		if err != nil {
			return nil, fmt.Errorf("httpapi %s: %w", c.Name, err)
		}
		files = append(files, fixed...)
	}
	for _, e := range s.Entities {
		for _, c := range httpapiConcerns {
			if c.PlanEntity == nil {
				continue
			}
			perEntity, err := c.PlanEntity(e, modulePath)
			if err != nil {
				return nil, fmt.Errorf("httpapi %s: %w", c.Name, err)
			}
			files = append(files, perEntity...)
		}
	}
	return files, nil
}

// httpapiStubFile is the OutputFile of a file whose template is, for now, the
// header and the package clause: every file of the package at its final path,
// with the imports its concern says it has (none, while it is a stub).
func httpapiStubFile(path, template string, imports []string, e *ir.Entity) OutputFile {
	return OutputFile{
		Path:     path,
		Package:  packageHTTPAPI,
		Imports:  imports,
		Template: template,
		Data:     fileData{Package: packageHTTPAPI, Imports: imports, Entity: e},
	}
}

// httpapiDeclarations returns the httpapi package's declarations that the
// templates emit for s, concern by concern. Unsorted; declarationSet sorts and
// deduplicates. It is empty for a schema with no entity, which renders no file.
func httpapiDeclarations(s *ir.Schema) []string {
	if len(s.Entities) == 0 {
		return nil
	}
	var out []string
	for _, c := range httpapiConcerns {
		if c.Declared != nil {
			out = append(out, c.Declared(s)...)
		}
	}
	return out
}

// httpapiPendingDeclarations returns the httpapi package's declarations that
// spec §5.6 predicts and no template emits yet, concern by concern. Unsorted.
func httpapiPendingDeclarations(s *ir.Schema) []string {
	if len(s.Entities) == 0 {
		return nil
	}
	var out []string
	for _, c := range httpapiConcerns {
		if c.Pending != nil {
			out = append(out, c.Pending(s)...)
		}
	}
	return out
}

// httpapiRoutes returns every route NewRouter registers for s: the entities in
// schema order and, for each, its routes in httpapiRouteOrder. Every route is
// written by the concern that owns the endpoint, so the list grows as the
// handler tasks merge and is empty before any has.
func httpapiRoutes(s *ir.Schema) []httpRoute {
	return httpapiRoutesFrom(httpapiConcerns, s)
}

// httpapiRoutesFrom is httpapiRoutes over the concerns it is given, so that the
// order can be tested with concerns that have routes.
func httpapiRoutesFrom(concerns []httpapiConcern, s *ir.Schema) []httpRoute {
	byName := make(map[string]httpapiConcern, len(concerns))
	for _, c := range concerns {
		byName[c.Name] = c
	}

	var routes []httpRoute
	for _, e := range s.Entities {
		for _, name := range httpapiRouteOrder {
			if c, ok := byName[name]; ok && c.Routes != nil {
				routes = append(routes, c.Routes(e)...)
			}
		}
	}
	return routes
}

// anyEntityHTTP reports whether some entity of s satisfies pred. It is the
// question every fixed httpapi file's condition asks (plan A.2); anyEntity,
// store.go's, answers the same one, and this is its name in the plan.
func anyEntityHTTP(s *ir.Schema, pred func(*ir.Entity) bool) bool {
	return anyEntity(s, pred)
}

// httpapiHandlerNames returns serve<Kind><Entity> for each entity of s that
// declares kind: what the handler concern of that kind predicts until its
// template emits them.
func httpapiHandlerNames(s *ir.Schema, k ir.EndpointKind, has func(*ir.Entity) bool) []string {
	var out []string
	for _, e := range s.Entities {
		if has(e) {
			out = append(out, httpapiHandlerName(k, e))
		}
	}
	return out
}

// httpapiEntityEndpointFile plans e's file for an endpoint concern: one file,
// present exactly when e declares the endpoint.
func httpapiEntityEndpointFile(e *ir.Entity, has func(*ir.Entity) bool, endpoint string) []OutputFile {
	if !has(e) {
		return nil
	}
	return []OutputFile{httpapiStubFile(httpapiEntityFilePath(e, endpoint), "httpapi/entity_"+endpoint+".go", nil, e)}
}
