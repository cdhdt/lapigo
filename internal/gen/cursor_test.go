package gen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/parse"
	"github.com/cdhdt/lapigo/internal/source"
	"github.com/cdhdt/lapigo/internal/validate"
)

// TestCanonicalCursorShape_Full pins the canonical form spec §7.4 requires
// the cursor fingerprint to be computed over, whole and to the byte.
//
// Whole, because it IS the contract: the fingerprint is what rejects a
// cursor minted against another entity or against an older shape of this
// one, and any change to these bytes silently invalidates every cursor in
// flight. A substring assertion here would pass on a form that had lost the
// entity name -- revision 1's defect exactly (spec §7.4, §12).
//
// The filter order is the one spec §7.4 spells out -- "filters sorted by
// name" -- which is ir.Entity.SortedFilters, not e.Filters: the fixture
// declares `filters: [status, author]` in that order and the canonical form
// carries author's column first.
func TestCanonicalCursorShape_Full(t *testing.T) {
	e := loadFixture(t, "full").Lookup("article")
	if e == nil {
		t.Fatal(`the full fixture must declare an entity named "article"`)
	}

	got := canonicalCursorShape(e)
	const want = "lapigo-cursor-fingerprint-v1\n" +
		"entity=article\n" +
		"sort=-created_at,-id\n" +
		"filters=author_id:eq,status:eq\n"
	if got != want {
		t.Errorf("canonicalCursorShape(article) =\n%q\nwant\n%q", got, want)
	}
}

// TestCanonicalCursorShape_Blog pins the form for what full does not reach:
// an ASCENDING sort, spelled with "+" (spec §7.4), whose fingerprint must
// differ from the descending spelling of the same keys, and an entity whose
// name has an underscore.
func TestCanonicalCursorShape_Blog(t *testing.T) {
	e := loadFixture(t, "blog").Lookup("blog_post")
	if e == nil {
		t.Fatal(`the blog fixture must declare an entity named "blog_post"`)
	}

	const want = "lapigo-cursor-fingerprint-v1\n" +
		"entity=blog_post\n" +
		"sort=+status,+published_on,+slug\n" +
		"filters=status:eq\n"
	if got := canonicalCursorShape(e); got != want {
		t.Errorf("canonicalCursorShape(blog_post) =\n%q\nwant\n%q", got, want)
	}
	// sha256(want)[:16], computed outside the generator with sha256sum.
	if got, want := cursorFingerprint(e), "a4c2c1776d4333932727684df94a9f61"; got != want {
		t.Errorf("cursorFingerprint(blog_post) = %q, want %q", got, want)
	}
}

// TestCursorFingerprint_Full pins the constant the generated code carries,
// literally. It is the value baked into every cursor the generated store
// mints, so it is asserted as a whole literal and not recomputed here from
// canonicalCursorShape: a test that hashes the same input the
// implementation does passes on any hash, including one that dropped the
// entity name on the way in.
func TestCursorFingerprint_Full(t *testing.T) {
	e := loadFixture(t, "full").Lookup("article")
	if e == nil {
		t.Fatal(`the full fixture must declare an entity named "article"`)
	}

	got := cursorFingerprint(e)
	const want = "438049d90cc210822a2f11aa70026b89"
	if got != want {
		t.Errorf("cursorFingerprint(article) = %q, want %q", got, want)
	}
}

// TestCursorFingerprint_DiffersByEntityAlone is spec §7.4's own reason for
// putting the entity name in the fingerprint: revision 1 omitted it, so two
// entities sharing a sort and a filter shape produced interchangeable
// cursors and a cursor from one replayed against the other.
//
// The two entities below are byte-identical apart from their names.
func TestCursorFingerprint_DiffersByEntityAlone(t *testing.T) {
	schema := loadSchemaFromYAML(t, `
entities:
  alpha:
    fields:
      id:         { type: uuid, pk: true }
      created_at: { type: timestamp, required: true }
      status:     { type: string, required: true }
    sort: [-created_at, -id]
    filters: [status]
    endpoints: [list]
  beta:
    fields:
      id:         { type: uuid, pk: true }
      created_at: { type: timestamp, required: true }
      status:     { type: string, required: true }
    sort: [-created_at, -id]
    filters: [status]
    endpoints: [list]
`)

	alpha, beta := schema.Lookup("alpha"), schema.Lookup("beta")
	if alpha == nil || beta == nil {
		t.Fatal("both entities must resolve")
	}
	if got, want := cursorFingerprint(alpha), "f02e9457af91a0ad10a91b2ab1dd8ed7"; got != want {
		t.Errorf("cursorFingerprint(alpha) = %q, want %q", got, want)
	}
	if cursorFingerprint(alpha) == cursorFingerprint(beta) {
		t.Errorf("alpha and beta share the fingerprint %q, so a cursor from one is accepted by the "+
			"other: the entity name is missing from the canonical form (spec §7.4)",
			cursorFingerprint(alpha))
	}
}

// loadSchemaFromYAML parses, validates and freezes src, the way loadFixture
// does for a file under testdata/.
//
// It exists because testdata/ is not free real estate: golden_test.go's
// orphan guard fails on a fixture no golden case renders, and a schema this
// package needs only to compare two fingerprints has no business growing
// the golden corpus. Same pipeline, same strictness -- Generate's contract
// is a frozen, validated *ir.Schema (spec §2.1).
func loadSchemaFromYAML(t *testing.T, src string) *ir.Schema {
	t.Helper()

	f := source.File{Name: "lapigo.yaml", Src: []byte(src)}
	schema, parseDiags := parse.Parse(f)
	if len(parseDiags) != 0 {
		t.Fatalf("the inline schema must parse cleanly; got:\n%s", parseDiags.Render(f))
	}
	diags := validate.Validate(schema, f.Name)
	if err := diags.Err(); err != nil {
		t.Fatalf("the inline schema must carry no error-severity diagnostics; got:\n%s", diags.Render(f))
	}
	if err := schema.Freeze(); err != nil {
		t.Fatalf("the inline schema must freeze: %v", err)
	}
	return schema
}

// TestPlan_StoreCursorFile pins the cursor file's whole plan entry for each
// fixture: its path, its package, the template that renders it and -- the
// part a wrong answer turns into generated code that does not compile --
// its exact import set.
//
// The import set is per SCHEMA, not per entity: one file carries every
// listing entity's codec, so `time` is in it when some entity sorts on a
// timestamp and out of it when none does. list_only is what pins the
// "out" direction; without a fixture whose sort keys need no time import,
// a surplus import would compile everywhere the corpus looks.
func TestPlan_StoreCursorFile(t *testing.T) {
	base := []string{"bytes", "encoding/base64", "encoding/json", "errors", "fmt", "io", "strings"}

	cases := []struct {
		fixture string
		want    []string // the complete import set, unsorted; nil means "no file at all"
	}{
		{
			// article sorts on created_at (timestamp -> time) and id
			// (uuid -> pgtype); user sorts on id.
			fixture: "full",
			want: append(append([]string{}, base...),
				"time", pgtypeImport, modelImportPath(testModulePath)),
		},
		{
			// note sorts on id alone: a uuid key, so pgtype but no time.
			fixture: "list_only",
			want: append(append([]string{}, base...),
				pgtypeImport, modelImportPath(testModulePath)),
		},
		{
			// blog_post sorts on an enum (model only), a date (time) and a
			// string: no uuid key, so no pgtype.
			fixture: "blog",
			want: append(append([]string{}, base...),
				"time", modelImportPath(testModulePath)),
		},
		{
			// event declares no `list`, so nothing in the schema paginates
			// and the file is not planned at all.
			fixture: "no_list",
			want:    nil,
		},
	}

	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			files, err := plan(loadFixture(t, c.fixture), testModulePath)
			if err != nil {
				t.Fatalf("plan: %v", err)
			}

			var got *OutputFile
			for i, f := range files {
				if f.Path == "internal/gen/store/cursor.go" {
					got = &files[i]
				}
			}

			if c.want == nil {
				if got != nil {
					t.Fatalf("plan(%s) includes internal/gen/store/cursor.go, but no entity in that "+
						"fixture declares `list`: a schema that never paginates needs no cursor codec", c.fixture)
				}
				return
			}
			if got == nil {
				t.Fatalf("plan(%s) has no internal/gen/store/cursor.go", c.fixture)
			}
			if got.Package != packageStore {
				t.Errorf("Package = %q, want %q", got.Package, packageStore)
			}
			if got.Template != "store/cursor.go" {
				t.Errorf("Template = %q, want %q", got.Template, "store/cursor.go")
			}
			assertStringSetsEqual(t, "the cursor file's imports", got.Imports, c.want)
		})
	}
}

// TestGeneratedCursor_Full compiles the generated codec of the full fixture
// and RUNS testdata/drivers/full_cursor.go.txt against it.
//
// It exists because every other test in this package reads bytes. A golden
// file proves the generator emits the text someone reviewed; the compile tier
// proves that text type-checks. Neither can tell whether a cursor decodes back
// to the values it was built from, whether a timestamp survives to the
// microsecond, or whether a forged one is refused with the right error --
// the properties spec §12 records as revision 1's worst defects.
func TestGeneratedCursor_Full(t *testing.T) {
	runGeneratedDriver(t, "full", "full_cursor.go.txt", "cursor_full_test.go")
}

// TestGeneratedCursor_Blog is the same for the blog fixture: the sort key
// types, the ascending direction and the two-word entity name the full
// fixture does not reach.
func TestGeneratedCursor_Blog(t *testing.T) {
	runGeneratedDriver(t, "blog", "blog_cursor.go.txt", "cursor_blog_test.go")
}

// modelImportPlaceholder is what a driver carries where the model package's
// import path goes: the path is only known once a module path is chosen.
const modelImportPlaceholder = "__MODEL_IMPORT_PATH__"

// runGeneratedDriver writes fixture's generated output into a temp module,
// drops the named driver (testdata/drivers/<driverFile>) beside the codec in
// package store -- in package, because every identifier it exercises is
// unexported -- and runs `go test` there. The driver is a .go.txt file
// rather than a literal in this file so that it can be read, and diffed, as
// the Go it is. goTestArgs are further arguments to `go test`, e.g. -fuzz.
func runGeneratedDriver(t *testing.T, fixture, driverFile, destName string, goTestArgs ...string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping a generated-module test under -short: it shells out to `go test`")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("no go toolchain on PATH: %v", err)
	}

	modulePath := compileModule + "/" + fixture
	dir := t.TempDir()
	writeTempModule(t, dir)

	files, err := Generate(loadFixture(t, fixture), modulePath)
	if err != nil {
		t.Fatalf("Generate %s: %v", fixture, err)
	}
	for p, src := range files {
		dst := filepath.Join(dir, fixture, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, src, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	driver, err := os.ReadFile(filepath.Join("testdata", "drivers", driverFile))
	if err != nil {
		t.Fatal(err)
	}
	// A placeholder, not fmt.Sprintf: the driver is Go source full of format
	// verbs of its own.
	driver = []byte(strings.ReplaceAll(string(driver), modelImportPlaceholder, modelImportPath(modulePath)))
	storeDir := filepath.Join(dir, fixture, filepath.FromSlash(genRoot), packageStore)
	if err := os.WriteFile(filepath.Join(storeDir, destName), driver, 0o644); err != nil {
		t.Fatal(err)
	}

	args := append([]string{"test", "-count=1", "-v"}, goTestArgs...)
	args = append(args, "./"+fixture+"/"+genRoot+"/"+packageStore+"/")
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	// Same environment as the compile tier: -mod=mod because the copied go.mod
	// carries requires the generated packages do not all use, and GOPROXY=off
	// because a test whose result depends on the network is not a test of this
	// repository.
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off")

	out, err := cmd.CombinedOutput()
	t.Logf("go test in the generated module:\n%s", out)
	if err != nil {
		t.Fatalf("the generated cursor codec fails its driver: %v", err)
	}
	return string(out)
}
