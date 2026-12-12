package validate

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/source"
)

// TestValidateEntityStructNames_KeepsFirstPriorAcrossThreeWayCollision is the
// mutation-gap regression for validateEntityStructNames' `seen` map: on a
// three (or more) -way Go-identifier collision, every diagnostic after the
// first must blame the *first* declared member as "prior" -- not whichever
// member the previous diagnostic just compared against. seen[m.goName] is
// set exactly once, in the `else` branch that only runs the first time a
// goName is encountered, and must never be reassigned inside the collision
// branch; a mutant that reassigns it there (or unconditionally) would make
// the second diagnostic's "prior" silently become "aX" instead of staying
// "a_x".
//
// This cannot be exercised as a testdata/*.yaml golden fixture the way most
// of this package's rules are: any two plain fields whose GoName collides
// are already rejected by internal/parse's own checkFieldCollisions (see
// entityMembers' own doc comment) before an *ir.Schema exists at all, and
// any two `belongsTo` relations whose GoName collides also always collide on
// their own underlying FK field's GoName (goName(name)+"ID", set by
// internal/parse/relation.go), which checkFieldCollisions catches for the
// same reason. A field and a relation is the only pairing that reaches this
// function without also tripping a parse-time rejection first
// (relation_field_collision.yaml), and there is no third member available to
// extend that pairing into a three-way collision through parse.Parse.
//
// validateEntityStructNames is called directly here, on a hand-built
// *ir.Entity, the same way TestValidateSortKeyEligibility_UnknownFieldType
// (sort_test.go) reaches a FieldType no real parse.Parse output could ever
// produce.
func TestValidateEntityStructNames_KeepsFirstPriorAcrossThreeWayCollision(t *testing.T) {
	e := &ir.Entity{
		Name: "widget",
		Fields: []*ir.Field{
			{
				Name:   source.NewAt("a_x", source.Pos{Line: 2, Column: 7}, source.Pos{Line: 2, Column: 10}),
				GoName: "AX",
			},
			{
				Name:   source.NewAt("aX", source.Pos{Line: 3, Column: 7}, source.Pos{Line: 3, Column: 9}),
				GoName: "AX",
			},
			{
				Name:   source.NewAt("a__x", source.Pos{Line: 4, Column: 7}, source.Pos{Line: 4, Column: 11}),
				GoName: "AX",
			},
		},
	}

	var diags diag.Diagnostics
	validateEntityStructNames(e, "lapigo.yaml", &diags)

	want := diag.Diagnostics{
		{
			Severity:  diag.Error,
			File:      "lapigo.yaml",
			Pos:       source.Pos{Line: 3, Column: 7},
			EndColumn: 9,
			Message:   `field "a_x" and field "aX" of entity "widget" both produce Go identifier "AX"`,
			Hint:      "rename one of them so their generated Go identifiers don't collide (spec §5.6)",
		},
		{
			Severity:  diag.Error,
			File:      "lapigo.yaml",
			Pos:       source.Pos{Line: 4, Column: 7},
			EndColumn: 11,
			Message:   `field "a_x" and field "a__x" of entity "widget" both produce Go identifier "AX"`,
			Hint:      "rename one of them so their generated Go identifiers don't collide (spec §5.6)",
		},
	}

	if len(diags) != len(want) {
		t.Fatalf("len(diags) = %d, want %d: %+v", len(diags), len(want), diags)
	}
	for i := range want {
		if diags[i] != want[i] {
			t.Errorf("diags[%d] =\n%+v\nwant:\n%+v", i, diags[i], want[i])
		}
	}
}

// TestValidatePackageNames_KeepsFirstPriorAcrossThreeWayEnumValueCollision is
// the enum-value counterpart of
// TestValidateEntityStructNames_KeepsFirstPriorAcrossThreeWayCollision,
// exercising schemaPackageDecls' enum-constant decls (packageDecl's own doc
// comment, review finding F1 on PR #39): on a three-way Go-identifier
// collision among one field's enum values, every diagnostic after the first
// must blame the *first* declared value as "prior", not whichever value the
// previous diagnostic just compared against. Three colliding enum values are
// reachable through parse.Parse itself (buildEnumValues has no reason to
// reject any of "in_progress", "in-progress" or "in progress" on its own),
// so this could have been a testdata/*.yaml golden fixture instead -- it is
// a direct unit test purely to keep the two "KeepsFirstPrior" regressions
// next to each other and in the same style.
func TestValidatePackageNames_KeepsFirstPriorAcrossThreeWayEnumValueCollision(t *testing.T) {
	e := &ir.Entity{
		Name:   "task",
		GoName: "Task",
		Fields: []*ir.Field{
			{
				Name: source.Bare("state"), Type: ir.FieldTypeEnum, EnumGoType: "TaskState",
				EnumValues: []ir.EnumValue{
					{Name: source.NewAt("in_progress", source.Pos{Line: 5, Column: 39}, source.Pos{Line: 5, Column: 50}), GoName: "InProgress"},
					{Name: source.NewAt("in-progress", source.Pos{Line: 5, Column: 52}, source.Pos{Line: 5, Column: 63}), GoName: "InProgress"},
					{Name: source.NewAt("in progress", source.Pos{Line: 5, Column: 65}, source.Pos{Line: 5, Column: 76}), GoName: "InProgress"},
				},
			},
		},
	}
	schema := &ir.Schema{Entities: []*ir.Entity{e}}

	var diags diag.Diagnostics
	validatePackageNames(schema, "lapigo.yaml", &diags)

	want := diag.Diagnostics{
		{
			Severity:  diag.Error,
			File:      "lapigo.yaml",
			Pos:       source.Pos{Line: 5, Column: 52},
			EndColumn: 63,
			Message:   `enum value "task.state.in_progress" and enum value "task.state.in-progress" both produce Go identifier "TaskStateInProgress"`,
			Hint:      "rename one of them so their generated Go identifiers don't collide (spec §5.6)",
		},
		{
			Severity:  diag.Error,
			File:      "lapigo.yaml",
			Pos:       source.Pos{Line: 5, Column: 65},
			EndColumn: 76,
			Message:   `enum value "task.state.in_progress" and enum value "task.state.in progress" both produce Go identifier "TaskStateInProgress"`,
			Hint:      "rename one of them so their generated Go identifiers don't collide (spec §5.6)",
		},
	}

	if len(diags) != len(want) {
		t.Fatalf("len(diags) = %d, want %d: %+v", len(diags), len(want), diags)
	}
	for i := range want {
		if diags[i] != want[i] {
			t.Errorf("diags[%d] =\n%+v\nwant:\n%+v", i, diags[i], want[i])
		}
	}
}

// TestFixedNames_EveryRegisteredPackageIsChecked fails when a package is
// registered in fixedPackages but derivedFor has no accessor for it: the
// table would say a name is reserved and the validator would never look. The
// registered fixed set is what "reject, never mangle" (spec §5.6) promises
// to enforce, so a row nothing enforces is a promise nothing keeps.
func TestFixedNames_EveryRegisteredPackageIsChecked(t *testing.T) {
	for _, p := range fixedPackages {
		if _, _, ok := derivedFor(p.name, &ir.Schema{}); !ok {
			t.Errorf("fixedPackages registers %q but derivedFor has no accessor for it: "+
				"validateFixedNames would never check it", p.name)
		}
	}
}

// TestFixedNames_EveryFixedEntryIsRejected makes every row of fixedPackages
// refuse something: for each fixed identifier, an entity whose Go name is it,
// and for each fixed file, an entity whose file name is that file's.
// Without it a row could be misspelled (or a case added to derivedFor could
// compare the wrong field) and every other test would still pass, because
// they name the fixed values literally rather than reading them from the
// table.
func TestFixedNames_EveryFixedEntryIsRejected(t *testing.T) {
	for _, pkg := range FixedPackageNames() {
		idents, files := FixedDeclarations(pkg)

		for _, ident := range idents {
			if pkg == "hooks" {
				// Unreachable by construction: TestFixedNames_HooksIdentsAreUnreachable.
				continue
			}
			t.Run(pkg+"/ident/"+ident, func(t *testing.T) {
				var diags diag.Diagnostics
				// An entity name that is not a fixed file's, so only the
				// identifier rule is in play.
				name := "x_" + ident
				validateFixedNames(entitySchema(name, ident), "lapigo.yaml", &diags)
				want := diag.Diagnostics{{
					Severity:  diag.Error,
					File:      "lapigo.yaml",
					Pos:       source.Pos{Line: 2, Column: 3},
					EndColumn: 3 + len(name),
					Message: fmt.Sprintf("entity %q produces Go identifier %q, which collides with the fixed declaration %q of the generated %s package",
						name, ident, ident, pkg),
					Hint: fmt.Sprintf("rename it so its Go identifier is not one of the %s package's fixed names: %s (spec §5.6)",
						pkg, strings.Join(idents, ", ")),
				}}
				if !reflect.DeepEqual(diags, want) {
					t.Errorf("diagnostics = %+v, want %+v", diags, want)
				}
			})
		}

		for _, f := range files {
			name := strings.TrimSuffix(f, ".go")
			t.Run(pkg+"/file/"+f, func(t *testing.T) {
				var diags diag.Diagnostics
				// A GoName that cannot equal a fixed identifier, so only the
				// file rule is in play.
				validateFixedNames(entitySchema(name, "X"+name), "lapigo.yaml", &diags)
				want := diag.Diagnostics{{
					Severity:  diag.Error,
					File:      "lapigo.yaml",
					Pos:       source.Pos{Line: 2, Column: 3},
					EndColumn: 3 + len(name),
					Message: fmt.Sprintf("entity %q is written to file %q, which collides with the fixed file %q of the generated %s package",
						name, f, f, pkg),
					Hint: fmt.Sprintf("rename it so its file name is not one of the %s package's fixed files: %s (spec §5.6)",
						pkg, strings.Join(files, ", ")),
				}}
				if !reflect.DeepEqual(diags, want) {
					t.Errorf("diagnostics = %+v, want %+v", diags, want)
				}
			})
		}
	}
}

// TestFixedDeclarations_ReturnsACopy pins that a caller cannot edit the
// table through the slices it is given.
func TestFixedDeclarations_ReturnsACopy(t *testing.T) {
	idents, files := FixedDeclarations("model")
	idents[0], files[0] = "Mutated", "mutated.go"

	gotIdents, gotFiles := FixedDeclarations("model")
	if !reflect.DeepEqual(gotIdents, []string{"Optional", "ValidationError"}) ||
		!reflect.DeepEqual(gotFiles, []string{"optional.go", "validate.go"}) {
		t.Errorf("FixedDeclarations(model) = %q, %q after a caller edited its result; the table must be unaffected", gotIdents, gotFiles)
	}
	if i, f := FixedDeclarations("store"); i != nil || f != nil {
		t.Errorf("FixedDeclarations(store) = %q, %q, want nil, nil: every fixed name of store is conditional (storenames.go)", i, f)
	}
}

// TestFixedNames_HooksIdentsAreUnreachable pins why the hooks row's
// identifiers are not rejected by TestFixedNames_EveryFixedEntryIsRejected: a
// schema-derived hooks identifier is `<E>Hooks` or `Noop<E>Hooks`, so it ends
// in "Hooks", and neither fixed identifier does. The rule is still in place
// (derivedFor compares them), and this is the premise that makes it
// unreachable for now -- when a derived form stops ending in "Hooks", or a
// fixed identifier starts to, this fails and the row's identifiers need a
// rejection case of their own.
func TestFixedNames_HooksIdentsAreUnreachable(t *testing.T) {
	idents, _ := FixedDeclarations("hooks")
	for _, d := range hooksPackageDecls(entitySchema("x", "X")) {
		if !strings.HasSuffix(d.goName, "Hooks") {
			t.Errorf("hooks derives %q, which does not end in \"Hooks\": the premise of this test is gone", d.goName)
		}
	}
	for _, ident := range idents {
		if strings.HasSuffix(ident, "Hooks") {
			t.Errorf("hooks' fixed identifier %q ends in \"Hooks\", so a schema can produce it: "+
				"TestFixedNames_EveryFixedEntryIsRejected must cover it", ident)
		}
	}
}

// entitySchema is a one-entity schema whose entity is written as name, with
// Go name goName, every endpoint (so that it has every derived declaration
// and file: input types, hooks) and its name span at line 2, column 3 (the
// position every fixture in testdata/ gives its first entity).
func entitySchema(name, goName string) *ir.Schema {
	start := source.Pos{Line: 2, Column: 3}
	end := source.Pos{Line: 2, Column: 3 + len(name)}
	return &ir.Schema{Entities: []*ir.Entity{{
		Name: name, GoName: goName,
		NameSpan: source.Span{Start: start, End: end},
		Endpoints: []ir.Endpoint{
			{Kind: ir.EndpointList}, {Kind: ir.EndpointGet}, {Kind: ir.EndpointCreate},
			{Kind: ir.EndpointUpdate}, {Kind: ir.EndpointDelete},
		},
	}}}
}

// jsonEntitySchema is a one-entity schema whose entity has Go name goName,
// the endpoints given, and one json field with the flags set by tweak (nil
// for a plain one). It is built by hand: an entity whose Go name is
// lower-case cannot come out of internal/parse (see
// TestGoNameShape_HoldsForEveryIdentifier in internal/gen), which is exactly
// why the guard has to be shown refusing on an IR it cannot reach.
func jsonEntitySchema(goName string, tweak func(*ir.Field), kinds ...ir.EndpointKind) *ir.Schema {
	f := &ir.Field{Name: source.Bare("doc"), GoName: "Doc", Type: ir.FieldTypeJSON}
	if tweak != nil {
		tweak(f)
	}
	e := &ir.Entity{
		Name: "x_" + goName, GoName: goName,
		NameSpan: source.Span{Start: source.Pos{Line: 2, Column: 3}, End: source.Pos{Line: 2, Column: 3 + len("x_"+goName)}},
		Fields:   []*ir.Field{f},
	}
	for _, k := range kinds {
		e.Endpoints = append(e.Endpoints, ir.Endpoint{Kind: k})
	}
	return &ir.Schema{Entities: []*ir.Entity{e}}
}

// TestFixedNames_JSONHelpersCollideExactlyWhenDeclared pins the conditional
// half of the model package's fixed set (issue #83): jsonbNumberFits,
// jsonbRefusal and jsonbUnit are declared in model/validate.go only when some
// entity has a json member that Validate checks, and an entity whose Go name
// is one of them is a collision under exactly that condition -- not when the
// schema has no such member, because then the generator declares nothing to
// collide with.
func TestFixedNames_JSONHelpersCollideExactlyWhenDeclared(t *testing.T) {
	readonly := func(f *ir.Field) { f.ReadOnly = true }
	immutable := func(f *ir.Field) { f.Immutable = true }
	cases := []struct {
		name   string
		schema *ir.Schema
		reject bool
	}{
		{"json on create", jsonEntitySchema("jsonbUnit", nil, ir.EndpointCreate), true},
		{"json on update", jsonEntitySchema("jsonbUnit", nil, ir.EndpointUpdate), true},
		{"json on create, readonly: a hook can set it, and the store validates after the hook", jsonEntitySchema("jsonbUnit", readonly, ir.EndpointCreate), true},
		{"json on update, immutable: absent from UpdateInput", jsonEntitySchema("jsonbUnit", immutable, ir.EndpointUpdate), false},
		{"json on an entity with list and delete only", jsonEntitySchema("jsonbUnit", nil, ir.EndpointList, ir.EndpointDelete), false},
		{"json on an entity with no endpoint", jsonEntitySchema("jsonbUnit", nil), false},
		{"no json member", &ir.Schema{Entities: []*ir.Entity{{
			Name: "x_jsonbUnit", GoName: "jsonbUnit",
			NameSpan:  source.Span{Start: source.Pos{Line: 2, Column: 3}, End: source.Pos{Line: 2, Column: 14}},
			Endpoints: []ir.Endpoint{{Kind: ir.EndpointCreate}},
		}}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var diags diag.Diagnostics
			validateFixedNames(c.schema, "lapigo.yaml", &diags)
			var want diag.Diagnostics
			if c.reject {
				want = diag.Diagnostics{{
					Severity:  diag.Error,
					File:      "lapigo.yaml",
					Pos:       source.Pos{Line: 2, Column: 3},
					EndColumn: 3 + len("x_jsonbUnit"),
					Message:   `entity "x_jsonbUnit" produces Go identifier "jsonbUnit", which collides with the fixed declaration "jsonbUnit" of the generated model package`,
					Hint:      "rename it so its Go identifier is not one of the model package's fixed names: Optional, ValidationError, jsonbUnit (spec §5.6)",
				}}
			}
			if !reflect.DeepEqual(diags, want) {
				t.Errorf("diagnostics = %+v, want %+v", diags, want)
			}
		})
	}
}

// TestFixedNames_EveryConditionalIdentIsRejected is
// TestFixedNames_EveryFixedEntryIsRejected for the conditional rows: each of
// the three helper names, taken as an entity's Go name on a schema where the
// helper is declared, is refused. Without it one of the three could be
// misspelled in the table and the equality test in internal/gen -- which
// compares sets, not what the validator does with them -- would not notice.
func TestFixedNames_EveryConditionalIdentIsRejected(t *testing.T) {
	idents := ConditionalFixedIdents("model", jsonEntitySchema("probe", nil, ir.EndpointCreate))
	if want := []string{"jsonbNumberFits", "jsonbRefusal", "jsonbUnit"}; !reflect.DeepEqual(idents, want) {
		t.Fatalf("ConditionalFixedIdents(model, json on create) = %q, want %q", idents, want)
	}
	for _, ident := range idents {
		t.Run(ident, func(t *testing.T) {
			var diags diag.Diagnostics
			validateFixedNames(jsonEntitySchema(ident, nil, ir.EndpointCreate), "lapigo.yaml", &diags)
			want := fmt.Sprintf(`entity %q produces Go identifier %q, which collides with the fixed declaration %q of the generated model package`,
				"x_"+ident, ident, ident)
			if len(diags) != 1 || diags[0].Message != want {
				t.Errorf("diagnostics = %+v, want exactly one, %q", diags, want)
				return
			}
			// The hint names the identifier that collided, not its two
			// siblings (issue #110).
			wantHint := fmt.Sprintf("rename it so its Go identifier is not one of the model package's fixed names: Optional, ValidationError, %s (spec §5.6)", ident)
			if diags[0].Hint != wantHint {
				t.Errorf("hint = %q, want %q", diags[0].Hint, wantHint)
			}
		})
	}
}

// TestConditionalFixedIdents_AreNilWithoutTheirCondition pins the other side
// of the table: no json member, no helper; and a package with no conditional
// row, none.
func TestConditionalFixedIdents_AreNilWithoutTheirCondition(t *testing.T) {
	if got := ConditionalFixedIdents("model", entitySchema("x", "X")); got != nil {
		t.Errorf("ConditionalFixedIdents(model, no json member) = %q, want nil", got)
	}
	if got := ConditionalFixedIdents("hooks", jsonEntitySchema("X", nil, ir.EndpointCreate)); got != nil {
		t.Errorf("ConditionalFixedIdents(hooks, json on create) = %q, want nil: hooks declares no helper", got)
	}
	if got := ConditionalFixedIdents("store", &ir.Schema{}); got != nil {
		t.Errorf("ConditionalFixedIdents(store, no entity) = %q, want nil: the store renders nothing for an empty schema", got)
	}
	if got := ConditionalFixedIdents("httpapi", jsonEntitySchema("X", nil, ir.EndpointCreate)); got != nil {
		t.Errorf("ConditionalFixedIdents(httpapi, ...) = %q, want nil: httpapi has no row", got)
	}
}
