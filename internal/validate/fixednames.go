package validate

import (
	"fmt"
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
// Only model has a row. store and httpapi add theirs with the commit that
// gives them fixed declarations (spec §5.6, §10); hooks' fixed set (Error,
// NewValidationError, error.go) is not checked against schema-derived names
// yet. A new row needs no further wiring in the test: it iterates
// FixedPackageNames.
var fixedPackages = []fixedPackage{
	{
		name:   "model",
		idents: []string{"Optional", "ValidationError"},
		files:  []string{"optional.go", "validate.go"},
	},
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
		files = append(files, packageFile{
			name: e.Name + ".go", kind: "entity", label: e.Name,
			pos: e.NameSpan.Start, end: e.NameSpan.End,
		})
	}
	return files
}

// validateFixedNames reports spec §5.6's collisions against each package's
// fixed set: a schema-derived Go identifier equal to a fixed one, and a
// schema-derived file name equal to a fixed file's, compared the way the
// filesystems the output may land on compare them (case-insensitively; an
// identifier is case-sensitive, a path is not on macOS or Windows).
//
// Only model is checked, with the declarations and files schemaPackageDecls
// and modelPackageFiles say model receives from the schema. A package added
// to fixedPackages needs its own case in derivedFor; one without it would be
// silently unchecked, so TestFixedNames_EveryRegisteredPackageIsChecked turns
// that silence into a failure.
func validateFixedNames(schema *ir.Schema, file string, diags *diag.Diagnostics) {
	for _, p := range fixedPackages {
		decls, files, ok := derivedFor(p.name, schema)
		if !ok {
			continue
		}
		checkFixedNames(p, decls, files, file, diags)
	}
}

// derivedFor returns the package-level declarations and files the generator
// derives from schema for pkg, and false when pkg has no accessor yet.
func derivedFor(pkg string, schema *ir.Schema) (decls []packageDecl, files []packageFile, ok bool) {
	switch pkg {
	case "model":
		return schemaPackageDecls(schema), modelPackageFiles(schema), true
	default:
		return nil, nil, false
	}
}

// checkFixedNames compares one package's derived declarations and files to
// its fixed set.
func checkFixedNames(p fixedPackage, decls []packageDecl, files []packageFile, file string, diags *diag.Diagnostics) {
	for _, d := range decls {
		for _, fixed := range p.idents {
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
					p.name, strings.Join(p.idents, ", ")),
			})
		}
	}
	for _, f := range files {
		for _, fixed := range p.files {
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
					p.name, strings.Join(p.files, ", ")),
			})
		}
	}
}
