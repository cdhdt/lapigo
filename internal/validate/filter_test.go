package validate

import (
	"testing"

	"github.com/cdhdt/lapigo/internal/parse"
)

// TestValidate_ReservedWireNameFilterIsReportedOnce pins the skip in
// validateFilterListQueryMembers (issue #140): a filter whose wire name is
// already reserved for pagination is refused by validateFilterReservedNames,
// and the list-query-member rule must not say it a second time -- `limit` is
// Limit, and the one rename that fixes the wire name fixes the member too.
//
// TestValidate_Golden cannot hold this: its .diag files are what `-update`
// writes, so dropping the skip rewrites them with the extra diagnostic and the
// comparison then agrees with it. The expected text is a literal here.
func TestValidate_ReservedWireNameFilterIsReportedOnce(t *testing.T) {
	cases := []struct {
		fixture string
		want    string
	}{
		{
			"filter_reserved_limit",
			"lapigo.yaml:6:15: filter \"limit\" has wire name \"limit\", which is reserved for pagination\n" +
				"   6 |     filters: [limit]\n" +
				"     |               ^^^^^\n" +
				"   `limit` and `after` are reserved query-parameter names for pagination (spec §6.9.4); remove `limit` from `filters`",
		},
		{
			"filter_reserved_after",
			"lapigo.yaml:6:15: filter \"after\" has wire name \"after\", which is reserved for pagination\n" +
				"   6 |     filters: [after]\n" +
				"     |               ^^^^^\n" +
				"   `limit` and `after` are reserved query-parameter names for pagination (spec §6.9.4); remove `after` from `filters`",
		},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			f := readFixture(t, c.fixture)
			schema, parseDiags := parse.Parse(f)
			if len(parseDiags) != 0 {
				t.Fatalf("fixture %s.yaml must parse cleanly; got:\n%s", c.fixture, parseDiags.Render(f))
			}
			diags := Validate(schema, f.Name)
			if got := diags.Render(f); got != c.want {
				t.Errorf("diagnostics =\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}
