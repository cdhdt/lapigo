package gen

import (
	"sort"

	"github.com/cdhdt/lapigo/internal/ir"
)

// This file is spec §5.6's declaration table, written as code.
//
// It exists to close the debt spec §10 records against step 3.
// internal/validate's reservedMethodNames rejects a schema field whose Go
// name would collide with a method the templates generate, and that list was
// asserted from the specification text because the templates it names did not
// exist. Nothing linked the two: a method added to a template without a
// matching entry there produces a schema that validates clean and fails to
// compile only once regenerated.
//
// §10's original mechanism -- "derive the reserved set from the templates" --
// is not achievable. Template files are text/template text, not parseable Go,
// and the identifier a template emits is a function of runtime data
// (`type {{.GoName}}Store struct`), so no static read of the template text
// yields "ArticleStore". The derivation runs the other way: render the
// fixture matrix, parse the OUTPUT with go/ast, and assert set equality per
// package in both directions (names_test.go).
//
// Two properties of the set are load-bearing (spec §5.6):
//
//   - Collisions are compared WITHIN a package, never across. Article in
//     model and ArticleStore in store are different packages and do not
//     collide. "Reject, never mangle" licenses rejecting an ambiguous schema;
//     it does not license rejecting a legal one, and a cross-package
//     comparison would.
//   - NoopEHooks is a PREFIX form. An implementation that asks "does this
//     name end in one of the known suffixes" is wrong, silently, for exactly
//     one entry in the table -- the one whose entity name lands at the end.
//     Nothing here matches on suffixes; every name is built from its parts.
//
// The containment check this file used to leave open: internal/validate's
// reservedMethodNames is deliberately a superset of what is emitted (spec
// §5.6), and the remaining half of the link is "every method name emitted
// here on a covered receiver is reserved there". It stayed vacuously true
// through step 6 (hooks) -- reservedMethodNames is scoped to methods on the
// model, CreateInput and UpdateInput types, the structs that carry an
// entity's fields as Go struct fields, per its own doc comment, and a hook
// lives on <Entity>Hooks and Noop<Entity>Hooks, neither of which carries a
// field -- but step 7's Validate (issue #28) is the first method this file
// predicts on a covered receiver, so it is the step that closes it:
// TestDeclarationSet_MethodsOnCoveredReceiversAreReserved (names_test.go)
// checks every "<GoName|GoName+CreateInput|GoName+UpdateInput>.Method" entry
// declarationSet produces against internal/validate.IsReservedMethodName,
// the minimal membership query exported for exactly this, so this package
// never carries a second copy of validate's own list.

// The fixed declarations are linked the other way round. internal/validate
// rejects a schema-derived name that takes one (spec §5.6, "reject, never
// mangle"), from a table it keeps itself, and names_test.go renders the
// schema with no entities -- whose output is, by construction, exactly what
// does not vary with the schema -- and asserts that table equals it
// (TestFixedNames_MatchWhatAnEmptySchemaRenders). declarationSet's own fixed
// rows above are a second, independent statement of the same set, compared
// to the rendered output by TestDeclarationSet_MatchesRenderedOutput.

// declarationSet returns, per generated package, every top-level declaration
// the templates emit for s -- types, functions, variables, constants and
// methods, exported or not (spec §5.6's definition of "declaration").
//
// A method is keyed "Receiver.Method". Bare method names would make every
// entity's Validate the same entry, which is exactly the resolution the
// equality test needs not to lose.
//
// Only packages whose templates exist are here. A package that does not yet
// render contributes no rows and contributes no fixture (spec §5.6): its
// share of the table lives in pendingDeclarations until the commit that adds
// its templates moves it, and the test that a pending name is absent from
// the output is what forces that move to happen in the same change.
func declarationSet(s *ir.Schema) map[string][]string {
	byPackage := map[string][]string{}
	if s == nil {
		return byPackage
	}

	// model, as rendered by templates/model_entity.tmpl,
	// templates/model_optional.tmpl and templates/model_validate.tmpl: the
	// fixed Optional[T] and its six methods (spec §6.5, §5.6's model fixed
	// row), the fixed ValidationError and its Error method (spec §6.5, §6.7;
	// issue #28), always present; the entity struct and, per enum field, a
	// generated type plus one constant per declared member; and, gated on
	// HasCreate()/HasUpdate(), the ECreateInput/EUpdateInput struct types
	// (spec §10's amended step 6 row) plus their Validate methods -- the row
	// step 7 (issue #28) moves out of pendingDeclarations below, now that
	// model_entity.tmpl actually renders them.
	model := []string{
		"Optional",
		"Optional.Present",
		"Optional.IsNull",
		"Optional.Get",
		"Optional.Set",
		"Optional.SetNull",
		"Optional.UnmarshalJSON",
		"ValidationError",
		"ValidationError.Error",
	}
	// jsonbRefusal and its two helpers (issue #83), declared in
	// model/validate.go only when some entity has a json member Validate
	// checks. They are unexported, so no schema-derived name -- every one of
	// them starts with an upper-case letter or a digit
	// (TestGoNameShape_HoldsForEveryIdentifier) -- can take one. They are not
	// in internal/validate's unconditional fixed identifiers, which are what
	// an empty schema renders, but in its conditional ones
	// (validate.ConditionalFixedIdents), and the same condition,
	// jsonbHelperFor, is held to validate's by TestJSONBHelperFor.
	if jsonbHelperFor(s) != nil {
		model = append(model, "jsonbNumberFits", "jsonbRefusal", "jsonbUnit")
	}
	for _, e := range s.Entities {
		g := e.GoName
		model = append(model, g)
		for _, f := range enumFields(e) {
			model = append(model, f.EnumGoType)
			for _, v := range f.EnumValues {
				model = append(model, f.EnumGoType+v.GoName)
			}
		}
		if e.HasCreate() {
			model = append(model, g+"CreateInput", g+"CreateInput.Validate")
		}
		if e.HasUpdate() {
			model = append(model, g+"UpdateInput", g+"UpdateInput.Validate")
		}
	}
	byPackage[packageModel] = sorted(model)

	// hooks, as rendered by templates/hooks_error.tmpl and
	// templates/hooks_entity.tmpl (step 6): the fixed Error type and
	// NewValidationError (spec §6.4, §5.6's hooks fixed row), always
	// present, plus per entity with at least one write operation the
	// <Entity>Hooks interface, its embeddable Noop<Entity>Hooks, and one
	// Before/After/AfterCommitted method trio per generated write operation
	// (spec §6.3, §5.6's hooks conditional row).
	hooks := []string{"Error", "Error.Error", "NewValidationError"}
	for _, e := range s.Entities {
		g := e.GoName
		if !e.HasWrite() {
			continue
		}
		noop := "Noop" + g + "Hooks"
		hooks = append(hooks, g+"Hooks", noop)
		for _, op := range writeOperationsOf(e) {
			hooks = append(hooks,
				noop+".Before"+op,
				noop+".After"+op,
				noop+".After"+op+"Committed",
			)
		}
	}
	byPackage[packageHooks] = sorted(hooks)

	// store: the cursor codec's declarations (templates/store_cursor.tmpl,
	// spec §7.4) and each concern's own, as store.go adds them up. Set only
	// when there is something to compare, as the cursor's rows were: a schema
	// whose store emits no declaration has no store row to be equal to.
	if store := storeDeclarations(s); len(store) != 0 {
		byPackage[packageStore] = sorted(store)
	}

	// httpapi: each concern's own, as httpapi.go adds them up (step 8). Set
	// only when there is something to compare, as the store's are: the empty
	// schema renders no httpapi file.
	if httpapi := httpapiDeclarations(s); len(httpapi) != 0 {
		byPackage[packageHTTPAPI] = sorted(httpapi)
	}

	return byPackage
}

// pendingDeclarations returns, per generated package, the declarations spec
// §5.6 predicts whose templates do not exist yet.
//
// It is not decoration. names_test.go asserts that none of these names
// appears in the rendered output, so the commit that adds a template for one
// of them fails until it moves the row into declarationSet -- which is the
// only moment at which the table and the templates can be written together
// and known to agree.
//
// The conditions are spec §5.6's own and are not decoration either. The
// fixture matrix requires a fixture with each `endpoints:` member absent, so
// an unconditional row would predict, say, ArticleCreateInput for an entity
// that declares no create.
//
// Nothing is left out of it any more. The list used to leave out the
// identifiers of the fixed per-package types the spec names without naming
// them -- store's cursor codec, and httpapi's router constructor and request-id
// middleware (spec §6.2, §6.9.6) -- because predicting them would have been
// inventing a contract rather than recording one. Issue #28 named the cursor's,
// and step 8's plan (A.3) names httpapi's: they are in the concerns' Pending
// lists now, and move to Declared as each template is written, which is the
// move this mechanism exists to force.
func pendingDeclarations(s *ir.Schema) map[string][]string {
	byPackage := map[string][]string{}
	if s == nil {
		return byPackage
	}

	// model has no remaining rows: the two input types' Validate methods
	// (spec §5.6, §6.5) moved into declarationSet with issue #28 -- the only
	// row this table predicted for model, now that model_entity.tmpl actually
	// renders them.
	//
	// store's rows are the concerns' own (store.go): the cursor codec of
	// spec §7.4 moved into declarationSet with issue #28, and everything else
	// is pending until the concern that owns it writes its template.
	//
	// httpapi's rows are the concerns' own (httpapi.go): respondError, which
	// spec §6.7 names outright and this table used to carry alone, and
	// everything else plan A.3 of step 8 names, each under the condition of its
	// file.

	byPackage[packageStore] = sorted(storePendingDeclarations(s))
	byPackage[packageHTTPAPI] = sorted(httpapiPendingDeclarations(s))
	return byPackage
}

// storeTypeIdents returns the three package-level names spec §5.6 gives the
// store type's own rows for an entity whose Go name is g: <E>Store, scan<E>
// and <E>ListQuery. One function, read by pendingDeclarations and by the
// collision tests, so that the families those tests check a fixed name
// against are the ones the table predicts.
func storeTypeIdents(g string) (storeType, scan, listQuery string) {
	return g + "Store", "scan" + g, g + "ListQuery"
}

// writeOperationsOf returns the write operations e generates hooks for, in a
// fixed order (spec §6.3: one method trio per generated write operation, and
// no List or Get hooks in phase 1).
func writeOperationsOf(e *ir.Entity) []string {
	var out []string
	if e.HasCreate() {
		out = append(out, "Create")
	}
	if e.HasUpdate() {
		out = append(out, "Update")
	}
	if e.HasDelete() {
		out = append(out, "Delete")
	}
	return out
}

// sorted returns names sorted and deduplicated. Deduplicated because two
// entities of one schema can legitimately contribute the same fixed name,
// and a set is what both directions of the equality test compare.
func sorted(names []string) []string {
	seen := make(map[string]bool, len(names))
	out := make([]string, 0, len(names))
	for _, n := range names {
		if seen[n] {
			continue
		}
		seen[n] = true
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
