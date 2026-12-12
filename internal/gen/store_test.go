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

	return storePathsOfSchema(t, loadFixture(t, fixture))
}

// storePathsOfSchema is storePathsOf for a schema already in hand.
func storePathsOfSchema(t *testing.T, schema *ir.Schema) []string {
	t.Helper()

	files, err := plan(schema, testModulePath)
	if err != nil {
		t.Fatalf("plan: %v", err)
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

// storeEndpointsSchema is an inline schema with one entity, "thing", that
// declares exactly the endpoints listed (the body of a YAML flow sequence,
// such as "get, update", or ""). Every fixture declares all of create, update
// and delete or none of them, which is what lets a wrong emission condition
// (a file planned for `update || create` instead of `create`) pass them all;
// these one-endpoint schemas are the inputs that tell the conditions apart.
func storeEndpointsSchema(endpoints string) string {
	return "entities:\n" +
		"  thing:\n" +
		"    fields:\n" +
		"      id: { type: uuid, pk: true }\n" +
		"      title: { type: string, required: true }\n" +
		"    sort: [id]\n" +
		"    endpoints: [" + endpoints + "]\n"
}

// storeEntityEndpoints is one entity of storeEntitiesSchema.
type storeEntityEndpoints struct {
	name      string
	endpoints string
}

// storeEntitiesSchema is an inline schema of several entities, in the order
// given, each declaring exactly its own endpoints (the body of a YAML flow
// sequence, as in storeEndpointsSchema).
//
// It is the input the single-entity schemas cannot be: every fixed file of the
// store package, and every fixed pending declaration, is decided over ALL the
// entities (anyEntity), and a decision taken over the first entity only, or
// over every entity instead of some, gives the same answer on a schema of one
// entity or of several identical ones. Putting the entity that needs a file
// second, and then first, is what tells "some" from "the first" and from "all".
func storeEntitiesSchema(entities ...storeEntityEndpoints) string {
	var b strings.Builder
	b.WriteString("entities:\n")
	for _, e := range entities {
		fmt.Fprintf(&b, "  %s:\n", e.name)
		b.WriteString("    fields:\n")
		b.WriteString("      id: { type: uuid, pk: true }\n")
		b.WriteString("      title: { type: string, required: true }\n")
		b.WriteString("    sort: [id]\n")
		fmt.Fprintf(&b, "    endpoints: [%s]\n", e.endpoints)
	}
	return b.String()
}

// concatStrings returns the concatenation of lists in a fresh slice.
func concatStrings(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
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
		// endpoints, when fixture is empty, is the endpoint list of the one
		// entity of an inline schema (storeEndpointsSchema).
		endpoints string
		// entities, when set, is an inline schema of several entities in
		// schema order (storeEntitiesSchema); name is then the subtest's.
		entities []storeEntityEndpoints
		name     string
		want     []string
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
				"kinded_store.go", "stamp_store.go", "stamp_create.go", "task_store.go", "task_list.go", "task_create.go", "task_update.go", "task_delete.go",
			},
		},
		{
			// get alone scans a row and writes nothing: store.go and the
			// entity's own file, no sql.go, no write.go.
			endpoints: "get",
			want:      []string{"store.go", "thing_store.go"},
		},
		{
			// update builds its statement at run time (sql.go) and writes
			// (write.go), but mints no uuid: no uuid.go, no create or
			// delete file, no list.go, no cursor.go.
			endpoints: "get, update",
			want:      []string{"store.go", "sql.go", "write.go", "thing_store.go", "thing_update.go"},
		},
		{
			// delete writes but builds nothing at run time: write.go, no
			// sql.go.
			endpoints: "delete",
			want:      []string{"store.go", "write.go", "thing_store.go", "thing_delete.go"},
		},
		{
			// create builds its INSERT (sql.go), writes (write.go) and
			// mints uuids (uuid.go).
			endpoints: "create",
			want:      []string{"store.go", "sql.go", "write.go", "uuid.go", "thing_store.go", "thing_create.go"},
		},
		{
			// An entity with no endpoint still gets store.go and its own
			// <name>_store.go: B.3 says "always" for both.
			endpoints: "",
			want:      []string{"store.go", "thing_store.go"},
		},
		{
			// The entity that needs each fixed file comes second: sql.go,
			// write.go, list.go, cursor.go and uuid.go are all decided over
			// every entity, not the first.
			name:     "alpha_get__beta_list_create",
			entities: []storeEntityEndpoints{{"alpha", "get"}, {"beta", "list, create"}},
			want: []string{
				"cursor.go", "store.go", "sql.go", "write.go", "list.go", "uuid.go",
				"alpha_store.go", "beta_store.go", "beta_list.go", "beta_create.go",
			},
		},
		{
			// The same entities the other way round: the fixed files are
			// still there when the first entity needs them and the second
			// does not (a condition over "every" entity drops them here).
			name:     "alpha_list_create__beta_get",
			entities: []storeEntityEndpoints{{"alpha", "list, create"}, {"beta", "get"}},
			want: []string{
				"cursor.go", "store.go", "sql.go", "write.go", "list.go", "uuid.go",
				"alpha_store.go", "alpha_list.go", "alpha_create.go", "beta_store.go",
			},
		},
		{
			// delete first, update second: update alone brings sql.go.
			name:     "alpha_delete__beta_update",
			entities: []storeEntityEndpoints{{"alpha", "delete"}, {"beta", "update"}},
			want: []string{
				"store.go", "sql.go", "write.go",
				"alpha_store.go", "alpha_delete.go", "beta_store.go", "beta_update.go",
			},
		},
		{
			// update first, delete second: the second entity adds nothing.
			name:     "alpha_update__beta_delete",
			entities: []storeEntityEndpoints{{"alpha", "update"}, {"beta", "delete"}},
			want: []string{
				"store.go", "sql.go", "write.go",
				"alpha_store.go", "alpha_update.go", "beta_store.go", "beta_delete.go",
			},
		},
		{
			// get first, delete second: write.go from the second entity, and
			// still no sql.go.
			name:     "alpha_get__beta_delete",
			entities: []storeEntityEndpoints{{"alpha", "get"}, {"beta", "delete"}},
			want:     []string{"store.go", "write.go", "alpha_store.go", "beta_store.go", "beta_delete.go"},
		},
		{
			// delete first, get second: write.go from the first entity only.
			name:     "alpha_delete__beta_get",
			entities: []storeEntityEndpoints{{"alpha", "delete"}, {"beta", "get"}},
			want:     []string{"store.go", "write.go", "alpha_store.go", "alpha_delete.go", "beta_store.go"},
		},
		{
			// An entity with no endpoint first, a listing one second.
			name:     "alpha_none__beta_list",
			entities: []storeEntityEndpoints{{"alpha", ""}, {"beta", "list"}},
			want: []string{
				"cursor.go", "store.go", "sql.go", "list.go",
				"alpha_store.go", "beta_store.go", "beta_list.go",
			},
		},
	}
	for _, c := range cases {
		name := c.fixture
		if name == "" {
			name = c.name
		}
		if name == "" {
			name = "endpoints_" + strings.ReplaceAll(c.endpoints, ", ", "_")
		}
		t.Run(name, func(t *testing.T) {
			var got []string
			switch {
			case c.fixture != "":
				got = storePathsOf(t, c.fixture)
			case c.entities != nil:
				got = storePathsOfSchema(t, loadSchemaFromYAML(t, storeEntitiesSchema(c.entities...)))
			default:
				got = storePathsOfSchema(t, loadSchemaFromYAML(t, storeEndpointsSchema(c.endpoints)))
			}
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
	// Not validated: the validator now rejects note_windows, item_test and
	// blob_arm64 outright (issue #73), because the model and hooks packages
	// name their files after the entity alone. What this test pins is that the
	// store's naming does not depend on that rejection, so it plans the names
	// the validator refuses as well.
	schema := parseUnvalidated(t, b.String())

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

// storeConcernDeclarations is every declaration the concerns own for s, those
// their templates emit (Declared) and those still pending: the whole of what
// spec §5.6, as completed by the step 7 plan (B.3), predicts for the store
// package apart from the cursor codec.
//
// A declaration moves from Pending to Declared in the commit that writes its
// template, and the equality and absence tests of names_test.go are what force
// that move. Pinning the union keeps TestStoreConcernDeclarations_ExactSets
// true across the move, so the five concerns, written in parallel, never edit
// this shared test to say so.
func storeConcernDeclarations(s *ir.Schema) []string {
	var out []string
	for _, c := range storeConcerns {
		if c.Declared != nil {
			out = append(out, c.Declared(s)...)
		}
		if c.Pending != nil {
			out = append(out, c.Pending(s)...)
		}
	}
	return out
}

// TestStoreConcernDeclarations_ExactSets pins, whole, what spec §5.6 (as
// completed by the step 7 plan, B.3) predicts for the store package: per
// concern, under that concern's own emission condition. The sets are
// literals, not recomputed from the conditions they test.
//
// The "an entity with no endpoint" case is the one B.3 corrects §5.6 on: an
// entity with no endpoint has no row to scan, so scan<E> would be a dead
// declaration there.
func TestStoreConcernDeclarations_ExactSets(t *testing.T) {
	sqlBuilder := []string{"sqlBuilder", "sqlBuilder.bind", "sqlBuilder.lit", "sqlBuilder.query"}
	const inert = "entities:\n  inert:\n    fields:\n      id: { type: uuid, pk: true }\n    endpoints: []\n"
	writeErrors := []string{"ErrConflict", "ErrVersionConflict", "ErrInvalidValue", "mapWriteError"}
	cases := []struct {
		name    string
		fixture string // "" means an inline schema: inline, else endpoints
		// inline is a whole schema; endpoints is the endpoint list of the one
		// entity "thing" of storeEndpointsSchema.
		inline    string
		endpoints string
		// entities is an inline schema of several entities in schema order
		// (storeEntitiesSchema).
		entities []storeEntityEndpoints
		want     []string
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
			name:   "an entity with no endpoint",
			inline: inert,
			want:   []string{"DB", "ErrNotFound", "queryTimeout", "InertStore", "InertStore.conn"},
		},
		{
			// get alone: a row to scan, nothing written, no statement built.
			name:      "get only",
			endpoints: "get",
			want: []string{
				"DB", "ErrNotFound", "queryTimeout",
				"ThingStore", "ThingStore.conn", "scanThing", "ThingStore.Get",
			},
		},
		{
			// update alone: sqlBuilder, the write errors and the hooks
			// accessor, but no newUUID.
			name:      "update only",
			endpoints: "update",
			want: append(append([]string{
				"DB", "ErrNotFound", "queryTimeout",
				"ThingStore", "ThingStore.conn", "scanThing", "ThingStore.hooksOrNoop", "ThingStore.Update",
			}, sqlBuilder...), writeErrors...),
		},
		{
			// delete alone: the write errors and the hooks accessor, but
			// neither sqlBuilder nor newUUID.
			name:      "delete only",
			endpoints: "delete",
			want: append([]string{
				"DB", "ErrNotFound", "queryTimeout",
				"ThingStore", "ThingStore.conn", "scanThing", "ThingStore.hooksOrNoop", "ThingStore.Delete",
			}, writeErrors...),
		},
		{
			// create alone: newUUID appears here and in no other
			// single-write case.
			name:      "create only",
			endpoints: "create",
			want: append(append([]string{
				"DB", "ErrNotFound", "queryTimeout", "newUUID",
				"ThingStore", "ThingStore.conn", "scanThing", "ThingStore.hooksOrNoop", "ThingStore.Create",
			}, sqlBuilder...), writeErrors...),
		},
		{
			// The entity that needs each fixed declaration comes second.
			name:     "alpha get, beta list and create",
			entities: []storeEntityEndpoints{{"alpha", "get"}, {"beta", "list, create"}},
			want: concatStrings(
				[]string{"DB", "ErrNotFound", "queryTimeout", "DefaultLimit", "MaxLimit", "ErrInvalidQuery", "newUUID"},
				sqlBuilder, writeErrors,
				[]string{"AlphaStore", "AlphaStore.conn", "scanAlpha", "AlphaStore.Get"},
				[]string{
					"BetaStore", "BetaStore.conn", "scanBeta", "BetaStore.hooksOrNoop",
					"BetaListQuery", "BetaStore.List", "BetaStore.Create",
				},
			),
		},
		{
			// ... and first, the second entity adding nothing.
			name:     "alpha list and create, beta get",
			entities: []storeEntityEndpoints{{"alpha", "list, create"}, {"beta", "get"}},
			want: concatStrings(
				[]string{"DB", "ErrNotFound", "queryTimeout", "DefaultLimit", "MaxLimit", "ErrInvalidQuery", "newUUID"},
				sqlBuilder, writeErrors,
				[]string{
					"AlphaStore", "AlphaStore.conn", "scanAlpha", "AlphaStore.hooksOrNoop",
					"AlphaListQuery", "AlphaStore.List", "AlphaStore.Create",
				},
				[]string{"BetaStore", "BetaStore.conn", "scanBeta", "BetaStore.Get"},
			),
		},
		{
			name:     "alpha delete, beta update",
			entities: []storeEntityEndpoints{{"alpha", "delete"}, {"beta", "update"}},
			want: concatStrings(
				[]string{"DB", "ErrNotFound", "queryTimeout"},
				sqlBuilder, writeErrors,
				[]string{"AlphaStore", "AlphaStore.conn", "scanAlpha", "AlphaStore.hooksOrNoop", "AlphaStore.Delete"},
				[]string{"BetaStore", "BetaStore.conn", "scanBeta", "BetaStore.hooksOrNoop", "BetaStore.Update"},
			),
		},
		{
			name:     "alpha update, beta delete",
			entities: []storeEntityEndpoints{{"alpha", "update"}, {"beta", "delete"}},
			want: concatStrings(
				[]string{"DB", "ErrNotFound", "queryTimeout"},
				sqlBuilder, writeErrors,
				[]string{"AlphaStore", "AlphaStore.conn", "scanAlpha", "AlphaStore.hooksOrNoop", "AlphaStore.Update"},
				[]string{"BetaStore", "BetaStore.conn", "scanBeta", "BetaStore.hooksOrNoop", "BetaStore.Delete"},
			),
		},
		{
			// An entity with no endpoint first: its own loop iteration adds
			// no scan<E>, and must not end the loop.
			name:     "alpha none, beta every endpoint",
			entities: []storeEntityEndpoints{{"alpha", ""}, {"beta", "list, get, create, update, delete"}},
			want: concatStrings(
				[]string{"DB", "ErrNotFound", "queryTimeout", "DefaultLimit", "MaxLimit", "ErrInvalidQuery", "newUUID"},
				sqlBuilder, writeErrors,
				[]string{"AlphaStore", "AlphaStore.conn"},
				[]string{
					"BetaStore", "BetaStore.conn", "scanBeta", "BetaStore.hooksOrNoop", "BetaStore.Get",
					"BetaListQuery", "BetaStore.List", "BetaStore.Create", "BetaStore.Update", "BetaStore.Delete",
				},
			),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var schema *ir.Schema
			switch {
			case c.entities != nil:
				schema = loadSchemaFromYAML(t, storeEntitiesSchema(c.entities...))
			case c.fixture != "":
				schema = loadFixture(t, c.fixture)
			case c.inline != "":
				schema = loadSchemaFromYAML(t, c.inline)
			default:
				schema = loadSchemaFromYAML(t, storeEndpointsSchema(c.endpoints))
			}
			assertStringSetsEqual(t, "the store concerns' declarations", storeConcernDeclarations(schema), c.want)
		})
	}
}

// TestStorePendingDeclarations_EmptySchema pins that a schema with no entity
// has nothing pending in the store package: DB, ErrNotFound and queryTimeout
// are "always" only once there is an entity for store.go to serve, the same
// guard planStoreFiles has (TestPlanStoreFiles_EmptySchemaPlansNothing).
func TestStorePendingDeclarations_EmptySchema(t *testing.T) {
	if got := storePendingDeclarations(&ir.Schema{}); got != nil {
		t.Errorf("storePendingDeclarations on an empty schema = %v, want nil", got)
	}
}
