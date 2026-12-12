package gen

import (
	"path"
	"reflect"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// wantIfMatchHTTPImports is the exact import set the plan must carry for
// httpapi/ifmatch.go (see wantHTTPAPIImports), stated per fixture because it
// depends on which of the file's three functions the fixture's schema calls
// for: every one names net/http; parseIfMatch and setETag read or format the
// version with strconv, refuseIfMatch does not.
//
// The fixture is the last element of the subtest's name, which is how
// TestPlanHTTPAPIFiles_PackageAndTemplates names its subtests; a call from a
// test that does not name a fixture that way fails, it does not guess.
func wantIfMatchHTTPImports(t *testing.T, p, _ string) []string {
	t.Helper()

	if path.Base(p) != "ifmatch.go" {
		t.Fatalf("wantIfMatchHTTPImports: %s is not the If-Match concern's file", p)
	}
	switch fixture := path.Base(t.Name()); fixture {
	case "full", "http_shapes":
		// A versioned entity that updates (parseIfMatch, setETag) and an
		// unversioned one that does (refuseIfMatch).
		return []string{"net/http", "strconv"}
	case "no_list", "store_times":
		// Only unversioned entities: refuseIfMatch alone.
		return []string{"net/http"}
	default:
		t.Fatalf("wantIfMatchHTTPImports: no expectation for fixture %q (from subtest %q)", fixture, t.Name())
		return nil
	}
}

// TestVersionFor pins what the concern knows about an entity's version: whether
// it has one and the Go type it has, which is the type parameter the handlers
// instantiate parseIfMatch and setETag with (spec §3.6: int is int32, bigint is
// int64).
func TestVersionFor(t *testing.T) {
	cases := []struct {
		fixture, entity string
		want            versionData
	}{
		{"full", "article", versionData{Versioned: true, GoType: "int32"}},
		{"full", "user", versionData{}},
		{"store_shapes", "task", versionData{Versioned: true, GoType: "int64"}},
		{"http_shapes", "item", versionData{Versioned: true, GoType: "int64"}},
		{"http_shapes", "page", versionData{}},
	}
	for _, c := range cases {
		t.Run(c.fixture+"/"+c.entity, func(t *testing.T) {
			var e *ir.Entity
			for _, candidate := range loadFixture(t, c.fixture).Entities {
				if candidate.Name == c.entity {
					e = candidate
				}
			}
			if e == nil {
				t.Fatalf("fixture %s has no entity %q", c.fixture, c.entity)
			}
			if got := versionFor(e); got != c.want {
				t.Errorf("versionFor(%s) = %+v, want %+v", c.entity, got, c.want)
			}
		})
	}
}

// TestIfMatchData_PerFixture pins which of the file's three functions each
// fixture's template is told to emit, and the exact import set that goes with
// them. The imports are what keeps the file compiling: an import for a function
// that is not emitted is an unused import.
func TestIfMatchData_PerFixture(t *testing.T) {
	cases := []struct {
		fixture string
		want    *ifMatchData // nil: no ifmatch.go
		imports []string
	}{
		{"list_only", nil, nil},
		{"full", &ifMatchData{Parse: true, Refuse: true, ETag: true}, []string{"net/http", "strconv"}},
		{"http_shapes", &ifMatchData{Parse: true, Refuse: true, ETag: true}, []string{"net/http", "strconv"}},
		{"no_list", &ifMatchData{Refuse: true}, []string{"net/http"}},
		{"store_times", &ifMatchData{Refuse: true}, []string{"net/http"}},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			files, err := planHTTPAPIIfMatchFixed(loadFixture(t, c.fixture), testModulePath)
			if err != nil {
				t.Fatalf("planHTTPAPIIfMatchFixed: %v", err)
			}
			if c.want == nil {
				if files != nil {
					t.Fatalf("planHTTPAPIIfMatchFixed = %v, want no file", files)
				}
				return
			}
			if len(files) != 1 {
				t.Fatalf("planHTTPAPIIfMatchFixed returned %d files, want 1", len(files))
			}
			data, ok := files[0].Data.(ifMatchData)
			if !ok {
				t.Fatalf("Data is a %T, want ifMatchData", files[0].Data)
			}
			if data.Parse != c.want.Parse || data.Refuse != c.want.Refuse || data.ETag != c.want.ETag {
				t.Errorf("flags = {Parse: %v, Refuse: %v, ETag: %v}, want {Parse: %v, Refuse: %v, ETag: %v}",
					data.Parse, data.Refuse, data.ETag, c.want.Parse, c.want.Refuse, c.want.ETag)
			}
			if !reflect.DeepEqual(files[0].Imports, c.imports) {
				t.Errorf("Imports = %v, want %v", files[0].Imports, c.imports)
			}
			if !reflect.DeepEqual(data.Imports, c.imports) {
				t.Errorf("Data.Imports = %v, want %v", data.Imports, c.imports)
			}
		})
	}
}

// TestHTTPAPIIfMatchDeclarations_AreEmitted pins that the three names have left
// Pending for Declared, the move the declaration-set test forces from the other
// side.
func TestHTTPAPIIfMatchDeclarations_AreEmitted(t *testing.T) {
	schema := loadFixture(t, "full")
	assertStringSetsEqual(t, "declared", httpapiIfMatchDeclared(schema), []string{"parseIfMatch", "refuseIfMatch", "setETag"})
	if got := httpapiIfMatchPending(schema); len(got) != 0 {
		t.Errorf("pending = %v, want none", got)
	}
}

// httpapiVersionedSchema declares two entities, `v` with a version column and
// `u` without, each with the endpoints named.
func httpapiVersionedSchema(versioned, unversioned string) string {
	return `entities:
  v:
    fields:
      id:  { type: uuid, pk: true }
      rev: { type: int, required: true, version: true }
    endpoints: [` + versioned + `]
  u:
    fields:
      id: { type: uuid, pk: true }
    endpoints: [` + unversioned + `]
`
}

// TestHTTPAPIIfMatchDeclarations_Conditions pins plan A.3's three rows, which
// is what makes `version:` a declaration-changing option (plan D.13):
// parseIfMatch for a versioned entity that updates or deletes, refuseIfMatch
// for an unversioned one, setETag for a versioned one that gets, creates or
// updates.
func TestHTTPAPIIfMatchDeclarations_Conditions(t *testing.T) {
	cases := []struct {
		name                   string
		versioned, unversioned string
		want                   []string
	}{
		{"nothing writes", "list", "list", nil},
		{"a versioned get tags its answer", "get", "list", []string{"setETag"}},
		{"a versioned create tags its answer", "create", "list", []string{"setETag"}},
		{"a versioned delete reads If-Match and tags nothing", "delete", "list", []string{"parseIfMatch"}},
		{"a versioned update does both", "update", "list", []string{"parseIfMatch", "setETag"}},
		{"an unversioned delete refuses a tag", "list", "delete", []string{"refuseIfMatch"}},
		{"an unversioned update refuses a tag", "list", "update", []string{"refuseIfMatch"}},
		{"an unversioned get or create has no If-Match at all", "list", "get, create", nil},
		{"both", "update", "delete", []string{"parseIfMatch", "setETag", "refuseIfMatch"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			schema := loadSchemaFromYAML(t, httpapiVersionedSchema(c.versioned, c.unversioned))
			assertStringSetsEqual(t, "the ifmatch concern's declarations",
				concatStrings(httpapiIfMatchDeclared(schema), httpapiIfMatchPending(schema)), c.want)
		})
	}
}
