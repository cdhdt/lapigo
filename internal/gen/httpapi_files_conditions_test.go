package gen

import (
	"fmt"
	"strings"
	"testing"
)

// httpapiEndpointKinds is every endpoint a schema can declare, in the order the
// plan lists them.
var httpapiEndpointKinds = []string{"list", "get", "create", "update", "delete"}

// httpapiShapeSchema is a schema of one entity `a` declaring the endpoints
// named, with a version column when versioned and a filter on a string field
// when filtered.
func httpapiShapeSchema(endpoints []string, versioned, filtered bool) string {
	var b strings.Builder
	b.WriteString("entities:\n  a:\n    fields:\n      id: { type: uuid, pk: true }\n")
	if versioned {
		b.WriteString("      rev: { type: int, required: true, version: true }\n")
	}
	if filtered {
		b.WriteString("      s: { type: string }\n")
		b.WriteString("    filters: [s]\n")
	}
	fmt.Fprintf(&b, "    endpoints: [%s]\n", strings.Join(endpoints, ", "))
	return b.String()
}

// TestHTTPAPIFixedFiles_PlannedIffTheConcernPredictsAName is the file half of
// plan A.2's contract, held over the whole space of one-entity shapes instead of
// over the five fixtures: for every subset of the five endpoints, versioned or
// not, filtered or not, each fixed file of the helper concerns (query, values,
// body, ifmatch) is planned if and only if its concern predicts at least one
// declaration for the schema.
//
// Both directions matter. A file planned with no name predicted is an empty
// file; a name predicted with no file planned is a handler that calls a
// function no file declares, and the generated package does not compile. The
// fixtures cannot see either, because each of them meets every condition
// through more than one branch (a mutant that keeps only one branch of a
// condition still plans the same files on all five).
func TestHTTPAPIFixedFiles_PlannedIffTheConcernPredictsAName(t *testing.T) {
	concerns := []httpapiConcern{
		httpapiQueryConcern,
		httpapiValuesConcern,
		httpapiBodyConcern,
		httpapiIfMatchConcern,
	}

	schemas := 0
	for mask := 0; mask < 1<<len(httpapiEndpointKinds); mask++ {
		var endpoints []string
		for i, k := range httpapiEndpointKinds {
			if mask&(1<<i) != 0 {
				endpoints = append(endpoints, k)
			}
		}
		for _, versioned := range []bool{false, true} {
			for _, filtered := range []bool{false, true} {
				src := httpapiShapeSchema(endpoints, versioned, filtered)
				schema := loadSchemaFromYAML(t, src)
				schemas++

				for _, c := range concerns {
					files, err := c.PlanFixed(schema, testModulePath)
					if err != nil {
						t.Fatalf("%s PlanFixed: %v\n%s", c.Name, err, src)
					}
					var names []string
					names = append(names, c.Declared(schema)...)
					names = append(names, c.Pending(schema)...)

					wantPath := httpapiFixedFilePath(c.Name)
					var gotPaths []string
					for _, f := range files {
						gotPaths = append(gotPaths, f.Path)
					}
					switch {
					case len(names) != 0 && (len(gotPaths) != 1 || gotPaths[0] != wantPath):
						t.Errorf("endpoints [%s], versioned %v, filtered %v: %s predicts %v but plans %v, want [%s]",
							strings.Join(endpoints, ", "), versioned, filtered, c.Name, names, gotPaths, wantPath)
					case len(names) == 0 && len(gotPaths) != 0:
						t.Errorf("endpoints [%s], versioned %v, filtered %v: %s predicts no name but plans %v",
							strings.Join(endpoints, ", "), versioned, filtered, c.Name, gotPaths)
					}
				}
			}
		}
	}
	if want := 128; schemas != want {
		t.Errorf("checked %d schemas, want %d: the enumeration is not the whole space", schemas, want)
	}
}
