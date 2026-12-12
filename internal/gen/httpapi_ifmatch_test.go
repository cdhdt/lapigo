package gen

import "testing"

// wantIfMatchHTTPImports is the exact import set the plan must carry for
// httpapi/ifmatch.go (see wantHTTPAPIImports). A stub for now.
func wantIfMatchHTTPImports(path, modulePath string) []string {
	return nil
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
