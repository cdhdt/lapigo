package gen

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/source"
	"github.com/cdhdt/lapigo/internal/validate"
)

// This file is plan task 11's computation for the store package: every
// package-level name the store derives from an entity, in every form its
// templates use, checked against the same forms of every other entity and
// against the package's fixed names. The cursor codec's own proof is in
// cursor_names_test.go; what this adds is that the check covers ALL forms, not
// the five cursor names and three type names that file hard-codes, by reading
// them from internal/validate's derivation -- the one TestDerivedNames_EqualWhatTheTemplatesRender
// holds to the templates -- so a form a later concern adds cannot be missing
// from the computation without that test failing first.

// storeEverythingSchema is a schema in which every conditional fixed name of
// the store is declared: an entity with all five endpoints, sorted on a
// timestamp and a uuid.
func storeEverythingSchema(goName string) *ir.Schema {
	e := &ir.Entity{
		Name: "x_" + goName, GoName: goName,
		NameSpan: source.Span{Start: source.Pos{Line: 2, Column: 3}, End: source.Pos{Line: 2, Column: 8}},
	}
	for _, k := range []ir.EndpointKind{ir.EndpointList, ir.EndpointGet, ir.EndpointCreate, ir.EndpointUpdate, ir.EndpointDelete} {
		e.Endpoints = append(e.Endpoints, ir.Endpoint{Kind: k})
	}
	e.Sort.Keys = []ir.SortKey{
		{Field: &ir.Field{Type: ir.FieldTypeTimestamp}},
		{Field: &ir.Field{Type: ir.FieldTypeUUID}},
	}
	return &ir.Schema{Entities: []*ir.Entity{e}}
}

// storeDerivedNames returns, in the validator's order, the package-level names
// the store declares for one entity whose Go name is goName and which has every
// endpoint.
func storeDerivedNames(t *testing.T, goName string) []string {
	t.Helper()
	names, _, ok := validate.DerivedNames(packageStore, storeEverythingSchema(goName))
	if !ok {
		t.Fatal("validate.DerivedNames has no accessor for the store")
	}
	return names
}

// TestStoreDerivedNames_NeverCollide is the computation. For every join of up
// to three hostile words that is a Go name an entity could have, each name the
// store derives from it is produced by exactly one (entity, form) pair, and
// none is a fixed name the store declares for a schema that exercises all of
// them. A prefix form (scan<E>, encode<E>Cursor) is therefore never another
// entity's suffix form (<E>Store, <E>ListQuery), nor the same family of an
// entity named after the prefix (`encode_article` against `article`), nor a
// fixed name -- the classes issue #70 and the first review of PR #64 found.
//
// It is enumerative, over its own vocabulary; the argument that covers the
// words it did not think of is spec §5.6's (cursorIdents's doc comment has it
// in four steps) and its premises are pinned by TestGoNameShape_HoldsForEveryIdentifier
// and TestStoreFormsAreOneAffixPerSide. This is the check that the argument is
// about the forms the validator derives, which the equality tests hold to the
// templates.
func TestStoreDerivedNames_NeverCollide(t *testing.T) {
	fixed := validate.ConditionalFixedIdents(packageStore, storeEverythingSchema("Probe"))
	if len(fixed) != 19 {
		t.Fatalf("the everything schema declares %d fixed store identifiers %q, want 19: the check would run against a thinner set than the store has", len(fixed), fixed)
	}

	produced := map[string][]nameOwner{}
	names := hostileGoNames(t)
	for _, g := range names {
		for _, n := range storeDerivedNames(t, g) {
			produced[n] = append(produced[n], nameOwner{"derived", g})
		}
	}
	for _, f := range fixed {
		produced[f] = append(produced[f], nameOwner{"fixed", ""})
	}

	if got := findCollisions(produced); len(got) != 0 {
		t.Errorf("%d store names are produced twice, over %d Go names; first ones:\n%s",
			len(got), len(names), strings.Join(got[:min(len(got), 10)], "\n"))
	}
	t.Logf("%d Go names, %d distinct store names, %d fixed", len(names), len(produced)-len(fixed), len(fixed))
}

// TestStoreDerivedNames_CheckerSeesAConstructorForm is the checker's own
// control, as TestFindCollisions_SeesTheFirstScheme is for the cursor's: the
// computation above must refuse the form the plan rejected on exactly these
// grounds (B.2, decision (a)), a New<E>Store constructor, for entities
// `article` and `new_article`, which both produce `NewArticleStore` -- one as
// the constructor of the first, one as the store type of the second.
func TestStoreDerivedNames_CheckerSeesAConstructorForm(t *testing.T) {
	produced := map[string][]nameOwner{}
	for _, g := range []string{"Article", "NewArticle"} {
		for _, n := range storeDerivedNames(t, g) {
			produced[n] = append(produced[n], nameOwner{"derived", g})
		}
		hypothetical := "New" + g + "Store"
		produced[hypothetical] = append(produced[hypothetical], nameOwner{"constructor", g})
	}

	got := findCollisions(produced)
	want := []string{"NewArticleStore <- [constructor(Article) derived(NewArticle)]"}
	if len(got) != len(want) || got[0] != want[0] {
		t.Errorf("collisions = %q, want %q", got, want)
	}
}

// TestStoreFormsAreOneAffixPerSide pins the shape every form of the derivation
// above has, which is what the proof reads off: a name the store derives from
// an entity is prefix + E + suffix, the prefix a possibly empty run of
// lower-case letters and the suffix a possibly empty run of letters that begins
// with an upper-case one, and every form has at least one of the two. The forms
// are measured, by deriving the names of an entity called `Probe` and cutting
// at it, so a form added to the templates (and, with them, to the derivation)
// is read here without anyone listing it.
//
// A form of another shape -- a prefix that is not lower-case (`NewE`...), an E
// in the middle of two words -- is the kind the proof does not cover, and fails
// here before it can fail a schema.
func TestStoreFormsAreOneAffixPerSide(t *testing.T) {
	forms := storeForms(t)
	if len(forms) != 8 {
		t.Fatalf("the store derives %d forms from an entity with every endpoint, want 8 (%q): this test reads them off the validator's derivation, which changed", len(forms), forms)
	}
	for _, f := range forms {
		if !lowerRun.MatchString(f.prefix) {
			t.Errorf("form %s + E + %s: the prefix is not a (possibly empty) run of lower-case letters", f.prefix, f.suffix)
		}
		if f.suffix != "" && !upperLed.MatchString(f.suffix) {
			t.Errorf("form %s + E + %s: the suffix is not a word beginning with an upper-case letter", f.prefix, f.suffix)
		}
		if f.prefix == "" && f.suffix == "" {
			t.Errorf("a form is E itself: it would be the entity's own Go name in the model package's namespace, and the store has no such name")
		}
	}
}

type storeForm struct{ prefix, suffix string }

var (
	lowerRun = regexp.MustCompile(`^[a-z]*$`)
	upperLed = regexp.MustCompile(`^[A-Z][A-Za-z]*$`)
)

// storeForms measures the forms of the validator's store derivation.
func storeForms(t *testing.T) []storeForm {
	t.Helper()
	const probe = "Probe"
	var forms []storeForm
	for _, n := range storeDerivedNames(t, probe) {
		prefix, suffix, ok := strings.Cut(n, probe)
		if !ok {
			t.Fatalf("the derived name %q does not contain the entity's Go name %q", n, probe)
		}
		forms = append(forms, storeForm{prefix, suffix})
	}
	return forms
}

// TestStoreFixedNames_CannotBeDerived is the structural counterpart for the
// fixed names: none is a member of any derived form, that is, none is
// prefix + <a Go name> + suffix for a form measured by storeForms. It covers
// every fixed name of the table, which TestStoreFixedNames_CannotBeStoreDerived
// (cursor_names_test.go) does only for the cursor codec's.
func TestStoreFixedNames_CannotBeDerived(t *testing.T) {
	fixed := validate.ConditionalFixedIdents(packageStore, storeEverythingSchema("Probe"))
	for _, f := range storeForms(t) {
		for _, name := range fixed {
			rest, ok := strings.CutPrefix(name, f.prefix)
			if !ok {
				continue
			}
			middle, ok := strings.CutSuffix(rest, f.suffix)
			if !ok {
				continue
			}
			if goNameShape.MatchString(middle) {
				t.Errorf("fixed name %q is %s + %q + %s: an entity with that Go name would redeclare it", name, f.prefix, middle, f.suffix)
			}
		}
	}
}

// TestGenerate_StoreNamesNeverCollide is the witness that the computation is
// about the code that ships: internal/validate/testdata/store_names_near_misses_ok.yaml
// (the neighbours of every pair above: `x` and `encode_x`, `scan_foo_bar` and
// `foo_bar_cursor`, `article` and `new_article`, and entities named after the
// store's own fixed names) is accepted by the validator -- loadSchemaFromYAML
// fails on a diagnostic -- and the store it generates, with the model and hooks
// beside it, compiles.
func TestGenerate_StoreNamesNeverCollide(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "validate", "testdata", "store_names_near_misses_ok.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(src), "\n    endpoints:"); n < 40 {
		t.Fatalf("the fixture declares %d entities, want at least 40: the pairs this test exists for are missing", n)
	}
	buildGenerated(t, string(src))
}
