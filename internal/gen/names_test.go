package gen

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"sort"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/validate"
)

// declarationsIn parses every rendered file and returns, per Go package, the
// set of top-level declarations go/ast reports.
//
// "Declaration" is spec §5.6's definition, not a narrower one: types,
// functions, variables and constants, exported or not, AND methods. Methods
// are in the set on purpose -- internal/validate's reservedMethodNames is a
// list of METHOD names, so a table predicting only types would leave spec
// §10's debt exactly where it was. Unexported names are in for the opposite
// reason: a generated scanArticle row helper is a real declaration and its
// drift is real drift. That a schema-derived unexported name can never equal
// a fixed one is not a property of casing -- the cursor codec's derived names
// are unexported too -- but of cursorIdents's scheme (cursor.go), which
// TestCursorNames_AreInjective checks.
//
// A method is keyed "Receiver.Method", the receiver's type name with any
// pointer and any type parameters stripped. Keying it by the bare method
// name would make every entity's BeforeCreate the same declaration, which is
// the opposite of what the equality test needs to see.
func declarationsIn(t *testing.T, files map[string][]byte) map[string][]string {
	t.Helper()

	out := make(map[string][]string)
	paths := make([]string, 0, len(files))
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	fset := token.NewFileSet()
	for _, p := range paths {
		f, err := parser.ParseFile(fset, p, files[p], parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: the rendered output must parse as Go: %v", p, err)
		}
		pkg := f.Name.Name
		if want := path.Base(path.Dir(p)); pkg != want {
			t.Errorf("%s declares package %q but sits in directory %q", p, pkg, want)
		}
		for _, d := range f.Decls {
			out[pkg] = append(out[pkg], declKeys(t, p, d)...)
		}
	}
	return out
}

// declKeys returns the keys one top-level declaration contributes.
func declKeys(t *testing.T, file string, d ast.Decl) []string {
	t.Helper()

	switch d := d.(type) {
	case *ast.FuncDecl:
		if d.Recv == nil {
			return []string{d.Name.Name}
		}
		return []string{receiverTypeName(t, file, d.Recv) + "." + d.Name.Name}
	case *ast.GenDecl:
		var keys []string
		for _, spec := range d.Specs {
			switch spec := spec.(type) {
			case *ast.ImportSpec:
				// An import is not a declaration of this package's own.
			case *ast.TypeSpec:
				keys = append(keys, spec.Name.Name)
			case *ast.ValueSpec:
				for _, name := range spec.Names {
					keys = append(keys, name.Name)
				}
			default:
				t.Fatalf("%s: unhandled spec %T in a top-level declaration", file, spec)
			}
		}
		return keys
	default:
		t.Fatalf("%s: unhandled top-level declaration %T", file, d)
		return nil
	}
}

// receiverTypeName returns a method receiver's type name, stripped of a
// pointer and of type parameters, so that both `func (o Optional[T]) Get()`
// and `func (o *Optional[T]) Set()` key as "Optional".
func receiverTypeName(t *testing.T, file string, recv *ast.FieldList) string {
	t.Helper()

	if len(recv.List) != 1 {
		t.Fatalf("%s: a method receiver list has %d entries, want exactly 1", file, len(recv.List))
	}
	expr := recv.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	switch e := expr.(type) {
	case *ast.IndexExpr:
		expr = e.X
	case *ast.IndexListExpr:
		expr = e.X
	}
	id, ok := expr.(*ast.Ident)
	if !ok {
		t.Fatalf("%s: unrecognised method receiver type %T", file, expr)
	}
	return id.Name
}

// TestDeclarationSet_MatchesRenderedOutput is spec §5.6's equality test and
// the closing of spec §10's step-3 debt.
//
// It asserts SET EQUALITY, per package, in BOTH directions: every top-level
// declaration in the rendered output is predicted by declarationSet, and
// every name declarationSet predicts is present in the output. Equality, not
// subset -- a subset in direction 1 alone passes when the table lists a name
// no template emits, and in direction 2 alone it passes when a template
// emits a name the table has never heard of, which is the drift this exists
// to catch. Only both together fail on both.
//
// The comparison is WITHIN a package, never across (spec §5.6): Article in
// model and ArticleStore in store are different packages and do not collide.
func TestDeclarationSet_MatchesRenderedOutput(t *testing.T) {
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			schema := loadFixture(t, name)
			files, err := Generate(schema, testModulePath)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}

			got := declarationsIn(t, files)
			want := declarationSet(schema)

			for _, pkg := range unionOfKeys(got, want) {
				assertStringSetsEqual(t, "package "+pkg+"'s declarations", got[pkg], want[pkg])
			}
		})
	}
}

// TestPendingDeclarations_AreAbsentFromTheOutput is the other half of the
// same mechanism.
//
// declarationSet predicts what the templates emit today; pendingDeclarations
// carries spec §5.6's rows whose templates do not exist yet (steps 6 to 8).
// A pending name that turns up in the rendered output means someone added
// the template without moving the row, so the equality test above would fail
// with a name "nothing predicts" and no hint as to why. Failing here instead
// names the fix.
func TestPendingDeclarations_AreAbsentFromTheOutput(t *testing.T) {
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			schema := loadFixture(t, name)
			files, err := Generate(schema, testModulePath)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}

			got := declarationsIn(t, files)
			pending := pendingDeclarations(schema)

			for pkg, names := range pending {
				emitted := make(map[string]bool, len(got[pkg]))
				for _, n := range got[pkg] {
					emitted[n] = true
				}
				for _, n := range names {
					if emitted[n] {
						t.Errorf("package %s emits %q, which is still listed as pending: "+
							"move that row from pendingDeclarations to declarationSet in names.go", pkg, n)
					}
				}
			}
		})
	}
}

// TestDeclarationMatrix_CoversEveryOptionInBothStates enforces spec §5.6's
// fixture-matrix rule: for every schema option that changes WHICH
// declarations are emitted, the matrix contains a fixture with it present
// and a fixture with it absent.
//
// A declaration emitted only for, say, entities that declare `update` is
// invisible to a matrix whose fixtures all declare it -- invisible in a way
// that looks exactly like a pass. Adding an option without extending the
// matrix must fail rather than quietly narrowing the coverage, which is what
// this test is for.
//
// `version:` is here since httpapi (step 8): it changes the BODIES of model and
// store declarations, not the set of them, but it does change the set in
// httpapi -- parseIfMatch and setETag for a versioned entity, refuseIfMatch for
// an unversioned one (plan A.3, D.13). "a filter" is here for the same reason:
// httpapi's values.go is emitted, and its parsers chosen, by whether some
// entity filters.
func TestDeclarationMatrix_CoversEveryOptionInBothStates(t *testing.T) {
	options := map[string]func(*ir.Entity) bool{
		"endpoints: list":   (*ir.Entity).HasList,
		"endpoints: get":    (*ir.Entity).HasGet,
		"endpoints: create": (*ir.Entity).HasCreate,
		"endpoints: update": (*ir.Entity).HasUpdate,
		"endpoints: delete": (*ir.Entity).HasDelete,
		"an enum field":     func(e *ir.Entity) bool { return len(enumFields(e)) != 0 },
		"a belongsTo":       func(e *ir.Entity) bool { return len(e.Relations) != 0 },
		"a version:":        func(e *ir.Entity) bool { return e.Version != nil },
		"a filter":          func(e *ir.Entity) bool { return len(e.Filters) != 0 },
	}

	present := make(map[string]bool, len(options))
	absent := make(map[string]bool, len(options))
	for _, name := range goldenCases {
		for _, e := range loadFixture(t, name).Entities {
			for opt, has := range options {
				if has(e) {
					present[opt] = true
				} else {
					absent[opt] = true
				}
			}
		}
	}

	names := make([]string, 0, len(options))
	for opt := range options {
		names = append(names, opt)
	}
	sort.Strings(names)
	for _, opt := range names {
		if !present[opt] {
			t.Errorf("no fixture in goldenCases has %q present: every declaration-changing "+
				"option needs a fixture in both states (spec §5.6)", opt)
		}
		if !absent[opt] {
			t.Errorf("no fixture in goldenCases has %q absent: every declaration-changing "+
				"option needs a fixture in both states (spec §5.6)", opt)
		}
	}
}

// TestDeclarationSet_MethodsOnCoveredReceiversAreReserved closes spec §5.6's
// own "what this does not yet check" (names.go's doc comment), the
// containment half of the link between declarationSet and
// internal/validate's reservedMethodNames: every method name declarationSet
// predicts on a "covered receiver" -- an entity's model type, or its
// CreateInput/UpdateInput type -- must be reserved there, or a schema field
// could be given a Go name that collides with a method regenerated code
// will emit, with internal/validate never the wiser.
//
// It stayed vacuously true through step 6: reservedMethodNames is scoped to
// methods on the model, CreateInput and UpdateInput types specifically (its
// own doc comment), and hooks live on <Entity>Hooks/Noop<Entity>Hooks,
// neither of which is a covered receiver. Step 7's Validate (issue #28) is
// the first method declarationSet ever predicts on one, which is why this
// test could not have existed, non-vacuously, before this change -- and
// also why it is scoped to exactly those three receiver shapes per entity,
// rather than every key in declarationSet's model package: Optional and
// ValidationError are fixed helper types no schema field is ever named
// after, so their own methods (Present, Error, ...) are outside
// reservedMethodNames' stated scope on purpose, not an oversight this test
// should widen.
//
// The loop below only ever fails on a method it examines, so a declarationSet
// that stopped predicting any method on a covered receiver would pass it
// vacuously (issue #140, #138). The methods examined are counted, and the
// count is held to the one fact the schema decides: every entity that creates
// has a CreateInput.Validate, and every entity that updates an UpdateInput.Validate.
func TestDeclarationSet_MethodsOnCoveredReceiversAreReserved(t *testing.T) {
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			schema := loadFixture(t, name)
			model := declarationSet(schema)[packageModel]

			wantExamined := 0
			for _, e := range schema.Entities {
				if e.HasCreate() {
					wantExamined++
				}
				if e.HasUpdate() {
					wantExamined++
				}
			}
			examined := 0

			for _, e := range schema.Entities {
				for _, receiver := range []string{e.GoName, e.GoName + "CreateInput", e.GoName + "UpdateInput"} {
					prefix := receiver + "."
					for _, decl := range model {
						method, ok := strings.CutPrefix(decl, prefix)
						if !ok {
							continue
						}
						examined++
						if !validate.IsReservedMethodName(method) {
							t.Errorf("declarationSet predicts %s (a method on the covered receiver %q), "+
								"but internal/validate does not reserve %q", decl, receiver, method)
						}
					}
				}
			}
			if examined != wantExamined {
				t.Errorf("examined %d methods on covered receivers, want %d (one Validate per CreateInput and per UpdateInput the schema has)",
					examined, wantExamined)
			}
		})
	}
}

// unionOfKeys returns the sorted union of two maps' keys, so that a package
// present on one side only is still compared -- and therefore still fails.
func unionOfKeys(a, b map[string][]string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	for k := range a {
		seen[k] = true
	}
	for k := range b {
		seen[k] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// fixedNamesNotYetChecked lists the generated packages that render
// declarations or files with no entity in the schema, and that
// internal/validate.FixedDeclarations has no row for yet. It is empty since
// hooks got its row (issue #70: its error.go and Error/NewValidationError are
// now compared with what an entity derives), and stays as the place a package
// is named when it becomes fixed before its row exists.
// It is an inventory, not an exemption: TestFixedNames_EveryFixedPackageHasARowOrIsListed
// fails when a package appears here without being fixed, or is fixed and
// absent from both -- so store and httpapi cannot gain fixed declarations,
// with their own commit, and be forgotten by the check.
var fixedNamesNotYetChecked = []string{}

// emptySchemaOutput renders the schema with no entities. What that produces
// is, by construction, exactly what does not vary with the schema: the fixed
// declarations and files of spec §5.6's "Fixed" table, read off the real
// templates rather than copied from them. It is the one ground truth
// internal/validate's fixed-name table is compared against.
func emptySchemaOutput(t *testing.T) map[string][]byte {
	t.Helper()
	files, err := Generate(&ir.Schema{}, testModulePath)
	if err != nil {
		t.Fatalf("Generate on an empty schema: %v", err)
	}
	return files
}

// fixedFilesIn returns the base names of the files in files that sit in
// pkg's directory, sorted.
func fixedFilesIn(files map[string][]byte, pkg string) []string {
	var out []string
	for p := range files {
		if path.Base(path.Dir(p)) == pkg {
			out = append(out, path.Base(p))
		}
	}
	sort.Strings(out)
	return out
}

// fixedIdentsIn returns pkg's package-level, non-method declarations among
// decls (declarationsIn's keys: a method is "Receiver.Method"), sorted.
func fixedIdentsIn(decls []string) []string {
	var out []string
	for _, d := range decls {
		if !strings.Contains(d, ".") {
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}

// TestFixedNames_MatchWhatAnEmptySchemaRenders is the link spec §5.6 requires
// between internal/validate's fixed-name table (the names a schema-derived
// name is rejected for taking) and the templates: render the schema with no
// entities, and what comes out is the fixed set. The table must equal it,
// in both directions, for both identifiers and files.
//
// Without this a template that gains a fixed declaration or a fixed file --
// a new model/*.tmpl with its own type, as validate.go's ValidationError was
// -- leaves a hole: an entity or enum with that name passes validation and
// fails only at `go build` ("redeclared") or at write time ("two output
// files claim the path"). Both were measured against this PR's own
// ValidationError and validate.go before the table existed.
func TestFixedNames_MatchWhatAnEmptySchemaRenders(t *testing.T) {
	files := emptySchemaOutput(t)
	decls := declarationsIn(t, files)

	for _, pkg := range validate.FixedPackageNames() {
		idents, wantFiles := validate.FixedDeclarations(pkg)
		sort.Strings(idents)
		sort.Strings(wantFiles)

		assertStringSetsEqual(t, "package "+pkg+"'s fixed identifiers", fixedIdentsIn(decls[pkg]), idents)
		assertStringSetsEqual(t, "package "+pkg+"'s fixed files", fixedFilesIn(files, pkg), wantFiles)
	}
}

// TestFixedNames_EveryFixedPackageHasARowOrIsListed closes the other gap: a
// package that renders fixed content with no entity in the schema but has no
// row in internal/validate's table, and is not on the explicit
// fixedNamesNotYetChecked inventory. A package becoming fixed (store's
// cursor codec, httpapi's router) must either get a row or be named here;
// it cannot be neither.
func TestFixedNames_EveryFixedPackageHasARowOrIsListed(t *testing.T) {
	files := emptySchemaOutput(t)

	rendered := map[string]bool{}
	for p := range files {
		rendered[path.Base(path.Dir(p))] = true
	}
	var renderedPkgs []string
	for pkg := range rendered {
		renderedPkgs = append(renderedPkgs, pkg)
	}

	// A row renders with no entity only if it has an unconditional name. The
	// store's rows are all conditional (internal/validate/storenames.go): its
	// templates render nothing for the empty schema, so its row is checked
	// against the output of the schemas that do declare its names
	// (TestStoreFixedNames_EqualWhatTheTemplatesRender), and the row of a
	// package that has no unconditional name must indeed render nothing here.
	var want []string
	for _, pkg := range validate.FixedPackageNames() {
		idents, files := validate.FixedDeclarations(pkg)
		if len(idents)+len(files) > 0 {
			want = append(want, pkg)
		}
	}
	want = append(want, fixedNamesNotYetChecked...)
	assertStringSetsEqual(t, "packages that render with no entity (validate's rows with an unconditional name, plus fixedNamesNotYetChecked)", renderedPkgs, want)
}

// storeEndpointSubsetSchema is a one-entity schema for the store whose entity
// declares the endpoints of subset (a bit mask over storeEndpointKinds) and
// sorts as sortSpec says: `thing`, with a uuid primary key, a timestamp
// and an int (the key of a sort that needs neither strict wire type).
func storeEndpointSubsetSchema(t *testing.T, subset int, sortSpec string) *ir.Schema {
	t.Helper()
	var kinds []string
	for i, k := range storeEndpointKinds {
		if subset&(1<<i) != 0 {
			kinds = append(kinds, k)
		}
	}
	return loadSchemaFromYAML(t, "entities:\n"+
		"  thing:\n"+
		"    fields:\n"+
		"      id:      { type: uuid, pk: true }\n"+
		"      at:      { type: timestamp, required: true }\n"+
		"      day:     { type: date, required: true }\n"+
		"      n:       { type: int, required: true, unique: true }\n"+
		"      title:   { type: string }\n"+
		"    sort: "+sortSpec+"\n"+
		"    endpoints: ["+strings.Join(kinds, ", ")+"]\n")
}

// storeEndpointKinds are the endpoints of storeEndpointSubsetSchema's mask.
var storeEndpointKinds = []string{"list", "get", "create", "update", "delete"}

// TestStoreFixedNames_EqualWhatTheTemplatesRender is the link spec §5.6
// requires for the store's row of internal/validate's fixed-name table, which
// is wholly conditional: for every schema it is tried on -- the fixture matrix,
// and a one-entity schema for each of the 32 subsets of the five endpoints
// under each of three sorts (a uuid key, a timestamp, a date and a uuid, an
// int) -- the package-level identifiers and the files the store renders that
// are not derived from an entity must equal what the table says the schema
// makes it declare, in both directions.
//
// The derived ones are removed through validate.DerivedNames, so a name the
// templates emit that neither the table nor the derivation states is a surplus
// here, which is the failure this test exists for: a store template that gains
// a fixed declaration or a fixed file without a row, or a row whose condition
// is not the template's.
func TestStoreFixedNames_EqualWhatTheTemplatesRender(t *testing.T) {
	check := func(t *testing.T, schema *ir.Schema) {
		t.Helper()
		files, err := Generate(schema, testModulePath)
		if err != nil {
			t.Fatalf("Generate: %v", err)
		}
		derived, _, ok := validate.DerivedNames(packageStore, schema)
		if !ok {
			t.Fatal("validate.DerivedNames has no accessor for the store")
		}
		var storeEntityFiles []string
		for _, e := range schema.Entities {
			for _, c := range storeConcernNames {
				storeEntityFiles = append(storeEntityFiles, e.Name+"_"+c+".go")
			}
		}
		rendered := declarationsIn(t, files)[packageStore]
		assertStringSetsEqual(t, "store: fixed identifiers",
			withoutNames(fixedIdentsIn(rendered), derived), validate.ConditionalFixedIdents(packageStore, schema))
		assertStringSetsEqual(t, "store: fixed files",
			withoutNames(fixedFilesIn(files, packageStore), storeEntityFiles), validate.ConditionalFixedFiles(packageStore, schema))
	}

	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) { check(t, loadFixture(t, name)) })
	}
	for _, sortSpec := range []string{"[id]", "[-at, -day, -id]", "[n]"} {
		for subset := 0; subset < 1<<len(storeEndpointKinds); subset++ {
			t.Run(fmt.Sprintf("subset %05b sort %s", subset, sortSpec), func(t *testing.T) {
				check(t, storeEndpointSubsetSchema(t, subset, sortSpec))
			})
		}
	}
}

// TestFixedNames_ModelFilesAreTheFixedOnesPlusOnePerEntity pins the
// convention internal/validate's modelPackageFiles relies on: the model
// package's files are its fixed files plus exactly one <entity name>.go per
// entity, named as the schema spells the entity. If planModelFile changes
// that (a prefix, a recased name, two files per entity), validate would keep
// checking the wrong path and say nothing.
func TestFixedNames_ModelFilesAreTheFixedOnesPlusOnePerEntity(t *testing.T) {
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			schema := loadFixture(t, name)
			files, err := Generate(schema, testModulePath)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}

			_, fixed := validate.FixedDeclarations(packageModel)
			want := append([]string(nil), fixed...)
			for _, e := range schema.Entities {
				want = append(want, e.Name+".go")
			}
			assertStringSetsEqual(t, "model's files", fixedFilesIn(files, packageModel), want)
		})
	}
}
