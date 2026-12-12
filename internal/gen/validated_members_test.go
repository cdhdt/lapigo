package gen

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/parse"
	"github.com/cdhdt/lapigo/internal/source"
	"github.com/cdhdt/lapigo/internal/validate"
)

// updateOnlyYAML is issue #86's fixture, and the only schema in this package
// whose answer depends on validatedMembers asking HasCreate and HasUpdate
// separately rather than together.
//
// `note` lists `update` and not `create`. Its string `slug` and json `doc` are
// immutable, so they are on CreateInput (where there is no such input type
// here) and absent from UpdateInput, which is the only input type note has.
// Its Validate therefore checks no string and no json. The members a
// create-shaped walk would find on `slug` -- a length check, a NUL search --
// belong to a type that is not emitted, and a file that imports `strings` and
// `unicode/utf8` for them does not compile ("imported and not used"), and the
// json helper declared for `doc` is dead code in the project that receives
// it.
//
// plan_test.go's "a max on a validated member of update only" cannot see
// this: its string is mutable, so it is a member of UpdateInput too and both
// readings agree.
const updateOnlyYAML = `entities:
  note:
    fields:
      id:   { type: uuid, pk: true }
      slug: { type: string, required: true, immutable: true, max: 20 }
      doc:  { type: json, immutable: true }
      qty:  { type: int }
    endpoints: [update]
`

// loadInline runs the real pipeline over src, as loadFixture does over a
// testdata file, for a schema too narrow to deserve a golden directory: its
// output is compiled and its predicates asked, never compared byte for byte.
func loadInline(t *testing.T, src string) *ir.Schema {
	t.Helper()
	f := source.File{Name: "lapigo.yaml", Src: []byte(src)}
	schema, diags := parse.Parse(f)
	if len(diags) != 0 {
		t.Fatalf("the schema must parse cleanly; got:\n%s", diags.Render(f))
	}
	if err := validate.Validate(schema, f.Name).Err(); err != nil {
		t.Fatalf("the schema must carry no error-severity diagnostics: %v", err)
	}
	if err := schema.Freeze(); err != nil {
		t.Fatalf("the schema must freeze: %v", err)
	}
	return schema
}

// TestValidatedMembers_UpdateOnlyEntityHasNoCreateMembers pins what
// validatedMembers answers for updateOnlyYAML's entity, and what every
// predicate built on it says in turn: nothing. Each assertion is on the exact
// value, because the mutation this exists for (`if e.HasCreate()` widened to
// `HasCreate() || HasUpdate()`) changes the value, not the shape.
func TestValidatedMembers_UpdateOnlyEntityHasNoCreateMembers(t *testing.T) {
	schema := loadInline(t, updateOnlyYAML)
	e := schema.Entities[0]
	if e.Name != "note" || e.HasCreate() || !e.HasUpdate() {
		t.Fatalf("fixture drifted: entity %q, HasCreate=%v, HasUpdate=%v; want note, false, true", e.Name, e.HasCreate(), e.HasUpdate())
	}

	if got := validatedMembers(e); got != nil {
		t.Errorf("validatedMembers = %#v, want nil: UpdateInput has no member Validate checks", got)
	}
	if usesRuneCount(e) {
		t.Error("usesRuneCount = true, want false: the only max belongs to an immutable field, absent from UpdateInput")
	}
	if usesStrings(e) {
		t.Error("usesStrings = true, want false: the only string belongs to an immutable field, absent from UpdateInput")
	}
	if got := jsonbHelperFor(schema); got != nil {
		t.Errorf("jsonbHelperFor = %#v, want nil: the only json member belongs to an immutable field, absent from UpdateInput", got)
	}

	got, err := modelImports(e)
	if err != nil {
		t.Fatalf("modelImports: %v", err)
	}
	want := []string{"encoding/json", "github.com/jackc/pgx/v5/pgtype"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("modelImports = %q, want %q (neither strings nor unicode/utf8)", got, want)
	}
}

// TestValidatedMembers_CreateOnlyEntityKeepsItsCreateMembers is the other
// direction, the control that keeps the test above from passing on a
// validatedMembers that returns nothing: the same fields on an entity that
// lists `create` are on CreateInput, and Validate checks them.
func TestValidatedMembers_CreateOnlyEntityKeepsItsCreateMembers(t *testing.T) {
	schema := loadInline(t, strings.Replace(updateOnlyYAML, "endpoints: [update]", "endpoints: [create]", 1))
	e := schema.Entities[0]
	if !e.HasCreate() || e.HasUpdate() {
		t.Fatalf("fixture drifted: HasCreate=%v, HasUpdate=%v; want true, false", e.HasCreate(), e.HasUpdate())
	}

	var names []string
	for _, m := range validatedMembers(e) {
		names = append(names, m.GoName)
	}
	if want := []string{"Slug", "Doc"}; !reflect.DeepEqual(names, want) {
		t.Errorf("validatedMembers = %q, want %q", names, want)
	}
	if !usesRuneCount(e) || !usesStrings(e) {
		t.Errorf("usesRuneCount = %v, usesStrings = %v, want true, true", usesRuneCount(e), usesStrings(e))
	}
	if jsonbHelperFor(schema) == nil {
		t.Error("jsonbHelperFor = nil, want the helper: doc is a json member of CreateInput")
	}
	got, err := modelImports(e)
	if err != nil {
		t.Fatalf("modelImports: %v", err)
	}
	want := []string{"encoding/json", "github.com/jackc/pgx/v5/pgtype", "strings", "unicode/utf8"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("modelImports = %q, want %q", got, want)
	}
}

// TestGenerate_UpdateOnlyEntityCompiles is the compile tier for
// updateOnlyYAML, which is where the defect the two tests above guard
// actually surfaces: a model file importing `strings` and `unicode/utf8` for
// checks it does not contain. It builds the one schema, in a module of its
// own, with the same offline settings as TestGenerate_OutputCompiles.
func TestGenerate_UpdateOnlyEntityCompiles(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the compile tier under -short: it shells out to `go build`")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("no go toolchain on PATH: %v", err)
	}

	files, err := Generate(loadInline(t, updateOnlyYAML), compileModule)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	dir := t.TempDir()
	writeTempModule(t, dir)
	for p, src := range files {
		dst := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, src, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the generated code for an update-only entity does not compile: %v\n%s", err, out)
	}
}
