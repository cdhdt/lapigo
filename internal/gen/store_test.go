package gen

import (
	"fmt"
	"go/build"
	"io"
	"path"
	"reflect"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// storePathsOf returns the store package's planned file paths for fixture,
// in plan order, with the "internal/gen/store/" prefix stripped.
func storePathsOf(t *testing.T, fixture string) []string {
	t.Helper()

	files, err := plan(loadFixture(t, fixture), testModulePath)
	if err != nil {
		t.Fatalf("plan(%s): %v", fixture, err)
	}
	var out []string
	for _, f := range files {
		if f.Package != packageStore {
			continue
		}
		out = append(out, strings.TrimPrefix(f.Path, genRoot+"/"+packageStore+"/"))
	}
	return out
}

// TestPlanStoreFiles_Paths pins the store package's whole file set, in plan
// order, for every fixture (step 7 plan, A.2): the fixed files first, each
// under its own emission condition, then up to five per-entity files per
// entity, each under its own endpoint condition.
//
// The order is part of the contract: it is the order the generated tree reads
// in, and an unstable one makes unstable diagnostics (spec §5.3).
func TestPlanStoreFiles_Paths(t *testing.T) {
	cases := []struct {
		fixture string
		want    []string
	}{
		{
			fixture: "full",
			want: []string{
				"cursor.go", "store.go", "sql.go", "write.go", "list.go", "uuid.go",
				"article_store.go", "article_list.go", "article_create.go", "article_update.go", "article_delete.go",
				"user_store.go", "user_list.go", "user_create.go", "user_update.go", "user_delete.go",
			},
		},
		{
			// list and get only: no write.go, no uuid.go, and no
			// create/update/delete file for the entity.
			fixture: "list_only",
			want: []string{
				"cursor.go", "store.go", "sql.go", "list.go",
				"note_store.go", "note_list.go",
			},
		},
		{
			// no list: no cursor.go, no list.go, no list file; sql.go stays
			// because create and update build their statements with it.
			fixture: "no_list",
			want: []string{
				"store.go", "sql.go", "write.go", "uuid.go",
				"event_store.go", "event_create.go", "event_update.go", "event_delete.go",
			},
		},
		{
			fixture: "blog",
			want: []string{
				"cursor.go", "store.go", "sql.go", "list.go",
				"blog_post_store.go", "blog_post_list.go",
			},
		},
		{
			fixture: "store_shapes",
			want: []string{
				"cursor.go", "store.go", "sql.go", "write.go", "list.go", "uuid.go",
				"task_store.go", "task_list.go", "task_create.go", "task_update.go", "task_delete.go",
			},
		},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			got := storePathsOf(t, c.fixture)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("store files for %s =\n  %v\nwant\n  %v", c.fixture, got, c.want)
			}
		})
	}
}

// TestPlanStoreFiles_EmptySchemaPlansNothing pins that a schema with no
// entity produces no store file at all: store.go is "always", but only once
// there is an entity for it to serve, and an empty project's tree must stay
// what internal/validate's fixed-name table says it is.
func TestPlanStoreFiles_EmptySchemaPlansNothing(t *testing.T) {
	files, err := planStoreFiles(&ir.Schema{}, testModulePath)
	if err != nil {
		t.Fatalf("planStoreFiles: %v", err)
	}
	if files != nil {
		t.Errorf("planStoreFiles on an empty schema = %v, want nil", files)
	}
}

// TestStorePlan_TemplatesAndImports pins, for the full fixture, each store
// file's package and template name, and that its import set is the one its
// owning concern's want<Concern>Imports states. A task that fills a template
// in changes that function, never this table.
func TestStorePlan_TemplatesAndImports(t *testing.T) {
	wantTemplate := map[string]string{
		"cursor.go":         "store/cursor.go",
		"store.go":          "store/store.go",
		"sql.go":            "store/sql.go",
		"write.go":          "store/write.go",
		"list.go":           "store/list.go",
		"uuid.go":           "store/uuid.go",
		"article_store.go":  "store/entity_store.go",
		"article_list.go":   "store/entity_list.go",
		"article_create.go": "store/entity_create.go",
		"article_update.go": "store/entity_update.go",
		"article_delete.go": "store/entity_delete.go",
		"user_store.go":     "store/entity_store.go",
		"user_list.go":      "store/entity_list.go",
		"user_create.go":    "store/entity_create.go",
		"user_update.go":    "store/entity_update.go",
		"user_delete.go":    "store/entity_delete.go",
	}
	files, err := plan(loadFixture(t, "full"), testModulePath)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	n := 0
	for _, f := range files {
		if !strings.HasPrefix(f.Path, genRoot+"/"+packageStore+"/") {
			continue
		}
		n++
		base := path.Base(f.Path)
		if f.Package != packageStore {
			t.Errorf("%s: Package = %q, want %q", f.Path, f.Package, packageStore)
		}
		if want := wantTemplate[base]; f.Template != want {
			t.Errorf("%s: Template = %q, want %q", f.Path, f.Template, want)
		}
		if base == "cursor.go" {
			continue // TestPlan_StoreCursorFile pins the cursor file's set.
		}
		if want := wantStoreImports(t, f.Path, testModulePath); !reflect.DeepEqual(f.Imports, want) {
			t.Errorf("%s: Imports = %v, want %v", f.Path, f.Imports, want)
		}
	}
	if n != len(wantTemplate) {
		t.Errorf("full plans %d store files, want %d", n, len(wantTemplate))
	}
}

// TestStoreFilePaths_NoBuildConstraintSuffix pins the first review focus of
// the step 7 plan. go/build reads the last "_" segment of a file name as a
// GOOS, a GOARCH or "test": `note_windows.go` is silently left out of a Linux
// build and `item_test.go` is a test file, so naming the store's per-entity
// files after the entity alone would drop those entities from the compiled
// package. The per-entity files end in a fixed concern instead, and the fixed
// files carry no underscore, so no entity name can make two paths equal.
//
// The check is go/build's own MatchFile, not a re-implementation of its rule.
func TestStoreFilePaths_NoBuildConstraintSuffix(t *testing.T) {
	const entity = `
    fields:
      id: { type: uuid, pk: true }
      title: { type: string, required: true }
    sort: [id]
    endpoints: [list, get, create, update, delete]
`
	names := []string{"note_windows", "item_test", "blob_arm64", "cursor", "store", "a", "a_list", "list", "uuid"}
	var b strings.Builder
	b.WriteString("entities:\n")
	for _, name := range names {
		fmt.Fprintf(&b, "  %s:%s", name, entity)
	}
	schema := loadSchemaFromYAML(t, b.String())

	files, err := planStoreFiles(schema, testModulePath)
	if err != nil {
		t.Fatalf("planStoreFiles: %v", err)
	}
	// cursor.go and the five other fixed files, then five per entity.
	if want := 6 + 5*len(names); len(files) != want {
		t.Fatalf("planStoreFiles returned %d files, want %d", len(files), want)
	}

	ctxt := build.Default
	ctxt.GOOS, ctxt.GOARCH = "linux", "amd64"
	ctxt.OpenFile = func(string) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("package store\n")), nil
	}
	seen := map[string]bool{}
	for _, f := range files {
		dir, base := path.Split(f.Path)
		if want := genRoot + "/" + packageStore + "/"; dir != want {
			t.Errorf("%s is not directly under %s", f.Path, want)
		}
		if strings.HasSuffix(base, "_test.go") {
			t.Errorf("%s would be compiled as a test file", f.Path)
		}
		ok, err := ctxt.MatchFile(dir, base)
		if err != nil {
			t.Fatalf("MatchFile(%s): %v", f.Path, err)
		}
		if !ok {
			t.Errorf("%s is excluded from a linux/amd64 build by its name alone", f.Path)
		}
		if seen[f.Path] {
			t.Errorf("%s is planned twice", f.Path)
		}
		seen[f.Path] = true
	}
}

// TestStoreFilePaths_Builders pins the two path builders' exact output.
func TestStoreFilePaths_Builders(t *testing.T) {
	if got, want := storeFixedFilePath("sql"), "internal/gen/store/sql.go"; got != want {
		t.Errorf("storeFixedFilePath(sql) = %q, want %q", got, want)
	}
	e := loadFixture(t, "full").Entities[0]
	if got, want := storeEntityFilePath(e, "create"), "internal/gen/store/article_create.go"; got != want {
		t.Errorf("storeEntityFilePath(article, create) = %q, want %q", got, want)
	}
}

// wantStoreImports is the exact import set the plan must carry for a store
// file other than cursor.go (whose set TestPlan_StoreCursorFile pins). It
// hands over to the function of the concern that owns p, so that a task fills
// in its own want<Concern>Imports and edits no shared test.
//
// A path no concern claims fails the test rather than answering nil: nil is
// what a correct answer looks like for a stub.
func wantStoreImports(t *testing.T, p, modulePath string) []string {
	t.Helper()

	base := strings.TrimSuffix(path.Base(p), ".go")
	concern := ""
	if i := strings.LastIndexByte(base, '_'); i >= 0 {
		// A per-entity file: the concern is the last segment.
		concern = base[i+1:]
	} else {
		// A fixed file, which carries no underscore.
		switch base {
		case "store", "sql", "write":
			concern = "core"
		case "list":
			concern = "list"
		case "uuid":
			concern = "create"
		}
	}
	switch concern {
	case "core", "store":
		return wantCoreImports(p, modulePath)
	case "list":
		return wantListImports(p, modulePath)
	case "create":
		return wantCreateImports(p, modulePath)
	case "update":
		return wantUpdateImports(p, modulePath)
	case "delete":
		return wantDeleteImports(p, modulePath)
	}
	t.Fatalf("wantStoreImports: no concern owns %s", p)
	return nil
}

// TestStorePendingDeclarations_ExactSets pins, whole, what spec §5.6 (as
// completed by the step 7 plan, B.3) predicts for the store package while its
// templates are stubs: per concern, under that concern's own emission
// condition. The sets are literals, not recomputed from the conditions they
// test.
//
// The last case is the one B.3 corrects §5.6 on: an entity with no endpoint
// has no row to scan, so scan<E> would be a dead declaration there.
func TestStorePendingDeclarations_ExactSets(t *testing.T) {
	sqlBuilder := []string{"sqlBuilder", "sqlBuilder.bind", "sqlBuilder.lit", "sqlBuilder.query"}
	const inert = "entities:\n  inert:\n    fields:\n      id: { type: uuid, pk: true }\n    endpoints: []\n"
	cases := []struct {
		name    string
		fixture string // "" means the inline schema above
		want    []string
	}{
		{
			name:    "list only",
			fixture: "list_only",
			want: append([]string{
				"DB", "ErrNotFound", "queryTimeout",
				"DefaultLimit", "MaxLimit", "ErrInvalidQuery",
				"NoteStore", "NoteStore.conn", "scanNote", "NoteListQuery", "NoteStore.List",
			}, sqlBuilder...),
		},
		{
			name:    "no list",
			fixture: "no_list",
			want: append([]string{
				"DB", "ErrNotFound", "queryTimeout",
				"ErrConflict", "ErrVersionConflict", "ErrInvalidValue", "mapWriteError",
				"newUUID",
				"EventStore", "EventStore.conn", "scanEvent", "EventStore.hooksOrNoop",
				"EventStore.Get", "EventStore.Create", "EventStore.Update", "EventStore.Delete",
			}, sqlBuilder...),
		},
		{
			name: "an entity with no endpoint",
			want: []string{"DB", "ErrNotFound", "queryTimeout", "InertStore", "InertStore.conn"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var schema = loadSchemaFromYAML(t, inert)
			if c.fixture != "" {
				schema = loadFixture(t, c.fixture)
			}
			assertStringSetsEqual(t, "pending store declarations", pendingDeclarations(schema)[packageStore], c.want)
		})
	}
}
