package validate

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/cdhdt/lapigo/internal/parse"
)

// validateFixture parses the testdata fixture name, requires it to parse
// cleanly, and returns what Validate says about it as one "line:col message"
// string per diagnostic, in order.
func validateFixture(t *testing.T, name string) []string {
	t.Helper()
	f := readFixture(t, name)
	schema, parseDiags := parse.Parse(f)
	if len(parseDiags) != 0 || schema == nil {
		t.Fatalf("fixture %s.yaml must parse cleanly; got:\n%s", name, parseDiags.Render(f))
	}
	var got []string
	for _, d := range Validate(schema, f.Name) {
		got = append(got, fmt.Sprintf("%d:%d %s", d.Pos.Line, d.Pos.Column, d.Message))
	}
	return got
}

// TestValidate_OneDiagnosticPerName is the "one diagnostic per name" rule of
// spec §5.6 as a behaviour, not as a golden: for each schema below, the whole
// list of diagnostics Validate returns, so that a second diagnostic on a name
// already reported fails here with its own text. The goldens (testdata/*.diag)
// pin the same text, but `make golden` rewrites them from whatever Validate
// returns, and a guard removed from the validator survives that (issue #102:
// the two leading-digit skips did). This table is not regenerated.
//
// Every case is a pair of names where more than one rule could speak, and the
// rule that must speak alone is the one that names the fix:
//   - a name whose Go name begins with a digit is rejected for that and not
//     again for the file it is written to (`_1x.go` is also an ignored file),
//     nor as the cause of a collision of the declarations built on it;
//   - two entities with one Go name are one identifier collision, not that
//     and a case-only file name as well (issue #98).
func TestValidate_OneDiagnosticPerName(t *testing.T) {
	const (
		entity1x    = `entity "_1x" has Go name "1x", which begins with a digit`
		entityUU1x  = `entity "__1x" has Go name "1x", which begins with a digit`
		field1x     = `field "_1x" of entity "article" has Go name "1x", which begins with a digit`
		field1xID   = `field "_1x" of entity "article" has Go name "1xID", which begins with a digit`
		fieldUU1xID = `field "__1x" of entity "article" has Go name "1xID", which begins with a digit`
	)
	tests := []struct {
		fixture string
		want    []string
	}{
		// The entity is rejected for its digit, and neither for its file
		// `_1x.go` (validateEntityFileNames' skip) ...
		{"leading_digit_entity", []string{"2:3 " + entity1x}},
		// ... nor for the enum type and constants built on it.
		{"leading_digit_entity_with_enum", []string{"2:3 " + entity1x}},
		// A sibling whose Go name is `Noop1x` is not blamed for `_1x`'s
		// `Noop1xHooks` (reportDeclCollisions' skip on a name built on a
		// digit-leading one).
		{"leading_digit_hooks_not_a_collision", []string{"2:3 " + entity1x}},
		{"leading_digit_not_a_collision", []string{"2:3 " + entity1x, "5:3 " + entityUU1x}},
		{"leading_digit_enum_not_a_collision", []string{"2:3 " + entity1x, "6:3 " + entityUU1x}},
		{"leading_digit_field", []string{"5:7 " + field1x}},
		{"leading_digit_relation", []string{"5:7 " + field1xID}},
		{"leading_digit_member_not_a_collision", []string{"5:7 " + field1x, "6:7 " + fieldUU1xID}},

		// Issue #98: `abc` and `Abc` are one Go name, and the case-only file
		// name collision is the same pair seen through the filesystem.
		{"file_name_case_only_same_go_name", []string{`2:3 entity "Abc" and entity "abc" both produce Go identifier "Abc"`}},
		// `abc` and `aBc` have two Go names, so the file is all there is.
		{"file_name_case_only", []string{`2:3 entity "abc" is written to file "abc.go", which differs only in case from file "aBc.go" of entity "aBc" in the generated model package`}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			if got := validateFixture(t, tt.fixture); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("diagnostics of %s.yaml =\n%q\nwant exactly:\n%q", tt.fixture, got, tt.want)
			}
		})
	}
}
