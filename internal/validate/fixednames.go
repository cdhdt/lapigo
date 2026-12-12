package validate

import (
	"fmt"
	"sort"
	"strings"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/source"
)

// fixedPackage is what one generated package declares regardless of the
// schema (spec §5.6's "Fixed" table): top-level identifiers and whole files
// that a schema-derived name must never take, because the generator would
// then emit two declarations of one identifier or two files at one path.
// "Reject, never mangle" (spec §5.6) is the rule; this is its list.
//
// idents holds package-level, non-method declarations only. A method of a
// fixed type (Optional's Get, ValidationError's Error) can never collide with
// a schema-derived name, because a schema-derived name is a package-level
// identifier or a method on a type a schema names -- never a method of a
// fixed type -- and reservedMethodNames is the separate list for the latter.
// files holds base names, the form a file takes in every generated package's
// directory (internal/gen/<package>/<base>).
type fixedPackage struct {
	name   string
	idents []string
	files  []string

	// conditional is the identifiers the package declares only for some
	// schemas: each is as fixed as an idents entry whenever its condition
	// holds, and not declared at all otherwise, so a schema-derived name is a
	// collision with it only then. They are not in idents because
	// TestFixedNames_MatchWhatAnEmptySchemaRenders renders the empty schema
	// and holds idents to what comes out of it.
	conditional []conditionalName

	// conditionalFiles is the files the package writes only for some schemas,
	// on the same terms as conditional: as fixed as an entry of files whenever
	// the condition holds, not written at all otherwise.
	conditionalFiles []conditionalName
}

// conditionalName is one fixed identifier or file of a package that the
// templates declare or write only when when(schema) holds.
type conditionalName struct {
	name string
	when func(*ir.Schema) bool
}

// fixedPackages is the table. It is written out here, not derived, because
// this package cannot see the templates: nothing in the generator's own
// output says "this one does not vary with the schema" except rendering it
// with no entities at all, and that is internal/gen's to do. The link is
// therefore a test, not a comment: internal/gen's
// TestFixedNames_MatchWhatAnEmptySchemaRenders renders the empty schema,
// reads back every package-level declaration and file it produces, and
// fails when this table and that output differ in either direction -- a
// fixed declaration or file added to a template without a row here, or a row
// here that nothing renders.
//
// model, hooks and store have a row. The store's is entirely conditional (see
// storenames.go). The model row also holds, as conditional
// identifiers, the three helpers model/validate.go declares only when some
// entity has a json member that Validate checks (issue #83): internal/gen's
// TestDerivedNames_EqualWhatTheTemplatesRender takes them out of the rendered
// set with ConditionalFixedIdents, so a helper the templates declare under a
// condition this table does not state, or a row nothing declares, fails
// there; storenames.go's store row is held to the output the same way
// (TestStoreFixedNames_EqualWhatTheTemplatesRender). httpapi adds its own with
// the commit that gives it fixed declarations (spec §5.6, §10). A new row needs
// no further wiring in the test: it iterates FixedPackageNames.
var fixedPackages = []fixedPackage{
	{
		name:   "model",
		idents: []string{"Optional", "ValidationError"},
		files:  []string{"optional.go", "validate.go"},
		// jsonbRefusal and its two helpers. They are unexported, and every
		// package-level name the model package derives from a schema is the
		// entity's Go name or built on it, which begins with an upper-case
		// ASCII letter or a digit (internal/parse's goName upper-cases the
		// first letter of an identifier the grammar limits to ASCII; a digit
		// is rejected), so today no schema can take one of them. The row is
		// here anyway: the equality test needs the validator to state the full
		// declared set, and the rejection is what stands in the way the day a
		// derived name stops being capitalised.
		// TestGoNameShape_HoldsForEveryIdentifier (internal/gen) pins the
		// premise, against the real parser.
		conditional: []conditionalName{
			{"jsonbNumberFits", declaresJSONBHelpers},
			{"jsonbRefusal", declaresJSONBHelpers},
			{"jsonbUnit", declaresJSONBHelpers},
		},
	},
	{
		// No schema-derived identifier can equal one of these (hooks'
		// derived names all end in "Hooks", and neither does "Error" or
		// "NewValidationError"), which TestFixedNames_HooksIdentsAreUnreachable
		// asserts, so the row's identifiers are there for internal/gen's
		// equality test and for the day a derived form changes. Its file is
		// reachable: an entity `error` with a write operation is written to
		// hooks/error.go.
		name:   "hooks",
		idents: []string{"Error", "NewValidationError"},
		files:  []string{"error.go"},
	},
	storeFixedRow,
}

// FixedPackageNames returns the generated packages that have a fixed set
// registered, in table order.
//
// Exported, like IsReservedMethodName, for internal/gen's equality test: it
// is the one package that can render the generator's output, and so the one
// positioned to compare this table against it.
func FixedPackageNames() []string {
	names := make([]string, len(fixedPackages))
	for i, p := range fixedPackages {
		names[i] = p.name
	}
	return names
}

// FixedDeclarations returns a copy of pkg's fixed package-level identifiers
// and fixed file base names, or nil, nil when pkg has no row. A copy, so a
// caller cannot reorder or edit the table through the result.
func FixedDeclarations(pkg string) (idents, files []string) {
	for _, p := range fixedPackages {
		if p.name == pkg {
			return append([]string(nil), p.idents...), append([]string(nil), p.files...)
		}
	}
	return nil, nil
}

// ConditionalFixedIdents returns pkg's conditional fixed identifiers that the
// templates declare for schema, sorted, or nil when there are none (or pkg has
// no row). Exported, like FixedDeclarations, for internal/gen's equality
// tests, which hold the table to what the templates render.
func ConditionalFixedIdents(pkg string, schema *ir.Schema) []string {
	for _, p := range fixedPackages {
		if p.name == pkg {
			return p.activeConditional(schema)
		}
	}
	return nil
}

// ConditionalFixedFiles is ConditionalFixedIdents for files: the base names of
// pkg's conditional fixed files that the templates write for schema, sorted, or
// nil when there are none (or pkg has no row).
func ConditionalFixedFiles(pkg string, schema *ir.Schema) []string {
	for _, p := range fixedPackages {
		if p.name == pkg {
			return activeNames(p.conditionalFiles, schema)
		}
	}
	return nil
}

// activeConditional returns the names of p's conditional identifiers whose
// condition holds for schema, sorted; nil when none does.
func (p fixedPackage) activeConditional(schema *ir.Schema) []string {
	return activeNames(p.conditional, schema)
}

// activeNames returns the names among conds whose condition holds for schema,
// sorted; nil when none does.
func activeNames(conds []conditionalName, schema *ir.Schema) []string {
	var names []string
	for _, c := range conds {
		if c.when(schema) {
			names = append(names, c.name)
		}
	}
	sort.Strings(names)
	return names
}

// declaresJSONBHelpers reports whether model/validate.go declares
// jsonbRefusal, jsonbNumberFits and jsonbUnit for schema: some entity has a
// json member in an input type it has, that Validate checks. That is
// internal/gen's jsonbHelperFor, restated from the same ir predicates (a
// create or update endpoint, and a field that has a member on that input
// type, a readonly one included: a hook can set it, and the store validates
// again after the hook);
// internal/gen's TestJSONBHelperFor holds the two
// to each other.
func declaresJSONBHelpers(schema *ir.Schema) bool {
	for _, e := range schema.Entities {
		for _, f := range e.Fields {
			if f.Type != ir.FieldTypeJSON {
				continue
			}
			if e.HasCreate() && f.CreateInputPresence() != ir.PresenceAbsent {
				return true
			}
			if e.HasUpdate() && f.UpdateInputPresence() != ir.PresenceAbsent {
				return true
			}
		}
	}
	return false
}

// packageFile is one file the generator writes into a package's directory
// because of a schema entity: the counterpart of packageDecl for paths.
type packageFile struct {
	name     string // base name, e.g. "article.go"
	kind     string // what the file is for, e.g. "entity"
	label    string
	pos, end source.Pos
}

// modelPackageFiles returns one packageFile per entity: the model package
// writes each entity's declarations to <Entity.Name>.go (internal/gen's
// planModelFile). Entity.Name is written as the schema spells it, never
// recased, which is why a case-differing name is a collision on a
// case-insensitive filesystem; internal/gen's
// TestFixedNames_ModelFilesAreTheFixedOnesPlusOnePerEntity asserts the
// convention this function relies on.
func modelPackageFiles(schema *ir.Schema) []packageFile {
	files := make([]packageFile, 0, len(schema.Entities))
	for _, e := range schema.Entities {
		files = append(files, entityFile(e))
	}
	return files
}

// hooksPackageFiles returns one packageFile per entity that has hooks: the
// hooks package writes `<Entity.Name>.go` for an entity with a write
// operation and nothing for one without (internal/gen's planHooksFiles, which
// reads the same ir.Entity.HasWrite). internal/gen's
// TestDerivedNames_EqualWhatTheTemplatesRender compares this list to the
// rendered file set.
func hooksPackageFiles(schema *ir.Schema) []packageFile {
	var files []packageFile
	for _, e := range schema.Entities {
		if e.HasWrite() {
			files = append(files, entityFile(e))
		}
	}
	return files
}

// entityFile is the file `<name>.go` the model and hooks packages write for e.
func entityFile(e *ir.Entity) packageFile {
	return packageFile{
		name: e.Name + ".go", kind: "entity", label: e.Name,
		pos: e.NameSpan.Start, end: e.NameSpan.End,
	}
}

// validateEntityFileNames reports the two ways an entity's own file name can
// be wrong whatever else the schema holds (spec §5.6): the name is one the Go
// toolchain does not build as an ordinary source file
// (goToolchainFileIssue), or it differs only in case from another entity's.
//
// Only the model package's files are compared. Every entity has one there,
// and hooks writes `<entity>.go` under the same names for the subset that has
// hooks, so a pair or a name that is wrong in hooks is wrong in model, and
// reporting it once, at the entity, is the diagnostic that names the fix.
// internal/gen's TestDerivedNames_EqualWhatTheTemplatesRender pins that the
// hooks file names are a subset of model's, which is the premise.
//
// An entity whose Go name begins with a digit is skipped: it is rejected for
// that already (validateLeadingDigits), and a name that has to change anyway
// is not blamed a second time for a property of the spelling it is about to
// lose. Same convention as the collision comparison's.
//
// Two entities with one Go name are not compared for their files either:
// `abc` and `Abc` both produce `Abc`, which validatePackageNames already
// reports on the same span, and renaming either one fixes the file names too.
// A second diagnostic on the name, for the same rename, is the double report
// the collision comparison's builtOn rule avoids (issue #98).
func validateEntityFileNames(schema *ir.Schema, file string, diags *diag.Diagnostics) {
	type seenFile struct {
		packageFile
		goName string
	}
	// Keyed by the lower-cased name: identifiers are ASCII (internal/parse's
	// identifier grammar), so ToLower is the same fold the filesystems use.
	seen := make(map[string]seenFile, len(schema.Entities))
	for _, e := range schema.Entities {
		if beginsWithDigit(e.GoName) {
			continue
		}
		f := entityFile(e)
		if issue := goToolchainFileIssue(f.name); issue != nil {
			diags.Add(diag.Diagnostic{
				Severity:  diag.Error,
				File:      file,
				Pos:       f.pos,
				EndColumn: f.end.Column,
				Message:   fmt.Sprintf("%s %q is written to file %q, which the Go toolchain %s", f.kind, f.label, f.name, issue.effect),
				Hint:      issue.hint,
			})
		}
		key := strings.ToLower(f.name)
		prior, ok := seen[key]
		if !ok {
			seen[key] = seenFile{f, e.GoName}
			continue
		}
		if e.GoName == prior.goName {
			continue
		}
		diags.Add(diag.Diagnostic{
			Severity:  diag.Error,
			File:      file,
			Pos:       f.pos,
			EndColumn: f.end.Column,
			Message: fmt.Sprintf("%s %q is written to file %q, which differs only in case from file %q of %s %q in the generated model package",
				f.kind, f.label, f.name, prior.name, prior.kind, prior.label),
			Hint: "rename one of them so their file names differ by more than case: " +
				"the Go toolchain refuses two files whose names differ only in case, on every filesystem (spec §5.6)",
		})
	}
}

// validateFixedNames reports spec §5.6's collisions against each package's
// fixed set: a schema-derived Go identifier equal to a fixed one, and a
// schema-derived file name equal to a fixed file's, compared the way the
// filesystems the output may land on compare them (case-insensitively; an
// identifier is case-sensitive, a path is not on macOS or Windows).
//
// Every package with a row is checked, with the declarations and files
// schemaPackageDecls / modelPackageFiles and hooksPackageDecls /
// hooksPackageFiles say it receives from the schema. A package added to
// fixedPackages needs its own case in derivedFor; one without it would be
// silently unchecked, so TestFixedNames_EveryRegisteredPackageIsChecked turns
// that silence into a failure.
func validateFixedNames(schema *ir.Schema, file string, diags *diag.Diagnostics) {
	for _, p := range fixedPackages {
		decls, files, ok := derivedFor(p.name, schema)
		if !ok {
			continue
		}
		checkFixedNames(p, schema, decls, files, file, diags)
	}
}

// derivedFor returns the package-level declarations and files the generator
// derives from schema for pkg, and false when pkg has no accessor yet.
func derivedFor(pkg string, schema *ir.Schema) (decls []packageDecl, files []packageFile, ok bool) {
	switch pkg {
	case "model":
		return schemaPackageDecls(schema), modelPackageFiles(schema), true
	case "hooks":
		return hooksPackageDecls(schema), hooksPackageFiles(schema), true
	case "store":
		// No derived files: storePackageDecls says why they cannot collide.
		return storePackageDecls(schema), nil, true
	default:
		return nil, nil, false
	}
}

// DerivedNames returns the identifiers and file base names the generator
// derives from schema for pkg, which is what validate compares to each other
// and to the fixed set: the model, hooks or store package's schema-derived
// package-level declarations (not their methods) and per-entity files, sorted,
// and false for a package with no accessor. The store's files are always nil:
// they are `<entity>_<concern>.go`, which no fixed file can equal
// (storePackageDecls).
//
// Exported, like FixedDeclarations, for internal/gen: the claim that this
// package derives the same names the templates emit, under the same
// conditions, is one only a package that can render them can check, and
// TestDerivedNames_EqualWhatTheTemplatesRender does, in both directions, over
// the fixture matrix.
func DerivedNames(pkg string, schema *ir.Schema) (idents, files []string, ok bool) {
	decls, fs, ok := derivedFor(pkg, schema)
	if !ok {
		return nil, nil, false
	}
	for _, d := range decls {
		idents = append(idents, d.goName)
	}
	for _, f := range fs {
		files = append(files, f.name)
	}
	sort.Strings(idents)
	sort.Strings(files)
	return idents, files, true
}

// hintIdents is the list of fixed names a collision with fixed tells the author
// to avoid: p's always-declared identifiers, plus fixed itself when it is one of
// p's conditional ones.
//
// Not every conditional identifier of p. They are unexported and no schema's
// name can equal one (only hand-built IR reaches the collision), so listing all
// of them whenever the schema happens to declare them would change the hint of
// a collision with Optional because of an unrelated json field (issue #110).
// The one that was actually hit is named so the hint still says what collided.
func hintIdents(p fixedPackage, fixed string) []string {
	names := append([]string(nil), p.idents...)
	for _, c := range p.conditional {
		if c.name == fixed {
			names = append(names, fixed)
		}
	}
	return names
}

// checkFixedNames compares one package's derived declarations and files to
// its fixed set: the identifiers it always declares and those of its
// conditional ones that schema makes it declare.
func checkFixedNames(p fixedPackage, schema *ir.Schema, decls []packageDecl, files []packageFile, file string, diags *diag.Diagnostics) {
	idents := append(append([]string(nil), p.idents...), p.activeConditional(schema)...)
	fixedFiles := append(append([]string(nil), p.files...), activeNames(p.conditionalFiles, schema)...)
	for _, d := range decls {
		for _, fixed := range idents {
			if d.goName != fixed {
				continue
			}
			diags.Add(diag.Diagnostic{
				Severity:  diag.Error,
				File:      file,
				Pos:       d.pos,
				EndColumn: d.end.Column,
				Message: fmt.Sprintf("%s %q produces Go identifier %q, which collides with the fixed declaration %q of the generated %s package",
					d.kind, d.label, d.goName, fixed, p.name),
				Hint: fmt.Sprintf("rename it so its Go identifier is not one of the %s package's fixed names: %s (spec §5.6)",
					p.name, strings.Join(hintIdents(p, fixed), ", ")),
			})
		}
	}
	for _, f := range files {
		for _, fixed := range fixedFiles {
			if !strings.EqualFold(f.name, fixed) {
				continue
			}
			diags.Add(diag.Diagnostic{
				Severity:  diag.Error,
				File:      file,
				Pos:       f.pos,
				EndColumn: f.end.Column,
				Message: fmt.Sprintf("%s %q is written to file %q, which collides with the fixed file %q of the generated %s package",
					f.kind, f.label, f.name, fixed, p.name),
				Hint: fmt.Sprintf("rename it so its file name is not one of the %s package's fixed files: %s (spec §5.6)",
					p.name, strings.Join(fixedFiles, ", ")),
			})
		}
	}
}
