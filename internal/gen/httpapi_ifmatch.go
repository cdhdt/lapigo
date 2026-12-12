package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The httpapi If-Match concern: ifmatch.go, the grammar of the If-Match header
// and the ETag a versioned entity answers with (step 8 plan, A.2, task 5, spec
// §6.6). It has no per-entity file.
//
// This is what makes `version:` a declaration-changing option (plan D.13): the
// set of names ifmatch.go declares depends on whether an entity carries a
// version, which no other package's set does (a version changes the bodies of
// model and store, not what they declare). Task 0 plans the file, a stub, at its
// final path, and states which names the schema calls for.

var httpapiIfMatchConcern = httpapiConcern{
	Name:      "ifmatch",
	PlanFixed: planHTTPAPIIfMatchFixed,
	Declared:  httpapiIfMatchDeclared,
	Pending:   httpapiIfMatchPending,
}

// readsIfMatch reports whether e has an endpoint that reads an If-Match header:
// update and delete (spec §6.6; get and create ignore it, plan B.7). A versioned
// entity compares it to the version; an unversioned one refuses all but `*`.
func readsIfMatch(e *ir.Entity) bool { return e.HasUpdate() || e.HasDelete() }

// answersWithETag reports whether e has an endpoint whose answer carries an
// ETag, which only a versioned entity has: get, create and update.
func answersWithETag(e *ir.Entity) bool {
	return e.Version != nil && (e.HasGet() || e.HasCreate() || e.HasUpdate())
}

// parsesIfMatch reports whether e compares an If-Match to its version.
func parsesIfMatch(e *ir.Entity) bool { return e.Version != nil && readsIfMatch(e) }

// refusesIfMatch reports whether e has an If-Match to refuse: an unversioned
// entity's update or delete, which has no version to compare a tag to.
func refusesIfMatch(e *ir.Entity) bool { return e.Version == nil && readsIfMatch(e) }

// versionData is what the concern knows about an entity's version, for the
// handlers that instantiate parseIfMatch and setETag with its type.
type versionData struct {
	// Versioned is true when the entity has a `version:` column.
	Versioned bool
	// GoType is the column's Go type, "int32" or "int64" (spec §3.6: int and
	// bigint); empty when the entity is not versioned.
	GoType string
}

// versionFor returns what e's version is.
func versionFor(e *ir.Entity) versionData {
	if e.Version == nil {
		return versionData{}
	}
	return versionData{Versioned: true, GoType: e.Version.ValueGoType()}
}

// ifMatchData is what templates/httpapi_ifmatch.tmpl's ifmatch.go renders. Which
// of the three functions it emits is decided here, in Go (spec §5.1), by the
// same predicates that predict the declarations (plan A.3); the template only
// tests the three flags.
type ifMatchData struct {
	fileData

	// Parse is true when some entity compares an If-Match to its version
	// (parseIfMatch); Refuse when some entity has an If-Match to refuse
	// (refuseIfMatch); ETag when some entity answers with an ETag (setETag).
	Parse, Refuse, ETag bool
}

// planHTTPAPIIfMatchFixed plans ifmatch.go when some entity names one of the
// three functions.
//
// The import set follows the functions: every one names net/http, and
// parseIfMatch and setETag read and format the version with strconv. An import
// for a function that was not emitted would not compile, so the set is computed
// from the same three flags the template tests.
func planHTTPAPIIfMatchFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	if !anyEntityHTTP(s, func(e *ir.Entity) bool { return answersWithETag(e) || readsIfMatch(e) }) {
		return nil, nil
	}

	data := ifMatchData{
		Parse:  anyEntityHTTP(s, parsesIfMatch),
		Refuse: anyEntityHTTP(s, refusesIfMatch),
		ETag:   anyEntityHTTP(s, answersWithETag),
	}
	imports := []string{"net/http"}
	if data.Parse || data.ETag {
		imports = append(imports, "strconv")
	}
	data.fileData = fileData{Package: packageHTTPAPI, Imports: imports}

	return []OutputFile{{
		Path:     httpapiFixedFilePath("ifmatch"),
		Package:  packageHTTPAPI,
		Imports:  imports,
		Template: "httpapi/ifmatch.go",
		Data:     data,
	}}, nil
}

// httpapiIfMatchDeclared is what the ifmatch concern's template emits for s
// (plan A.3): parseIfMatch for a versioned entity that updates or deletes,
// refuseIfMatch for an unversioned one, setETag for a versioned one that gets,
// creates or updates.
func httpapiIfMatchDeclared(s *ir.Schema) []string {
	var out []string
	if anyEntityHTTP(s, parsesIfMatch) {
		out = append(out, "parseIfMatch")
	}
	if anyEntityHTTP(s, refusesIfMatch) {
		out = append(out, "refuseIfMatch")
	}
	if anyEntityHTTP(s, answersWithETag) {
		out = append(out, "setETag")
	}
	return out
}

// httpapiIfMatchPending is what spec §5.6 predicts for the ifmatch concern and
// no template emits yet: nothing, now that ifmatch.go is written.
func httpapiIfMatchPending(*ir.Schema) []string { return nil }
