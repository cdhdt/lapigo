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

// planHTTPAPIIfMatchFixed plans ifmatch.go when some entity names one of the
// three functions.
func planHTTPAPIIfMatchFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	if !anyEntityHTTP(s, func(e *ir.Entity) bool { return answersWithETag(e) || readsIfMatch(e) }) {
		return nil, nil
	}
	return []OutputFile{httpapiStubFile(httpapiFixedFilePath("ifmatch"), "httpapi/ifmatch.go", nil, nil)}, nil
}

// httpapiIfMatchDeclared is what the ifmatch concern's template emits for s:
// nothing yet.
func httpapiIfMatchDeclared(*ir.Schema) []string { return nil }

// httpapiIfMatchPending is what spec §5.6 predicts for the ifmatch concern and
// no template emits yet (plan A.3).
func httpapiIfMatchPending(s *ir.Schema) []string {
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
