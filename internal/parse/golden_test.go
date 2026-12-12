package parse

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/source"
)

// update regenerates every golden .diag file from the diagnostics Parse
// actually produces, rather than comparing against what is already on disk.
// `go test ./internal/parse/... -run TestParse_Golden -update` after a
// deliberate diagnostic wording change; the resulting diff to testdata/ is
// what gets reviewed, per CLAUDE.md's golden-file testing convention.
var update = flag.Bool("update", false, "update golden .diag files")

// goldenCases lists every table-driven diagnostic fixture: a .yaml file
// under testdata/ and the .diag file holding the exact text
// Diagnostics.Render is expected to produce for it. Success-path fixtures
// (parses with zero diagnostics) are asserted directly against the IR
// elsewhere (canonical_test.go, entity_test.go, ...); this table is for the
// diagnostic text itself, which spec §4 and CLAUDE.md both call a public
// contract to be asserted on exactly, never by substring.
var goldenCases = []string{
	"empty_file",
	"missing_entities_key",
	"entities_not_a_mapping",
	"entities_no_children",
	"entity_not_a_mapping",
	"entity_unknown_key",
	"entity_missing_fields",
	"fields_not_a_mapping",
	"field_not_a_mapping",
	"field_unknown_key",
	"field_missing_type",
	"field_unknown_type",
	"field_max_not_an_integer",
	"sort_not_a_sequence",
	"sort_empty_sequence",
	"sort_mixed_direction",
	"sort_unknown_field",
	"filters_unknown_field",
	"endpoints_unknown_value",
	"belongs_to_missing_target_key",
	"belongs_to_empty_target",
	"belongs_to_target_not_found",
	"no_pk",
	"two_pk",

	// version_wrong_type, version_not_required and version_is_pk are issue
	// #46's three rules for a `version: true` field, each in isolation:
	// wrong type (text, not int/bigint), nullable (no `required: true`),
	// and the field also being the entity's `pk: true`. version_is_pk is
	// the issue's own trap example, `id: { type: uuid, pk: true, version:
	// true }`, which fails two of the three rules at once (wrong type and
	// PK) -- its .diag pins both diagnostics, in the order the checks run.
	"version_wrong_type",
	"version_not_required",
	"version_is_pk",
	"duplicate_entity_name",
	"duplicate_field_name",
	"non_ascii_and_quoted_keys",
	"multiple_errors_sorted_by_position",
	"belongs_to_unknown_on_delete",
	"belongs_to_field_options",
	"indexes_unknown_key",
	"indexes_missing_filters",
	"indexes_unknown_field",
	"indexes_filters_empty",
	"enum_empty_value",
	"enum_control_char_value",

	// enum_unexportable_value pins the full rendered output of
	// buildEnumValues' empty-Go-identifier check (issue #24, review finding
	// F4 on PR #39): "---" is legal by enum_empty_value's and
	// enum_control_char_value's own rules (non-empty, no control character)
	// but every character is a separator, so goName has nothing left to
	// capitalize. TestBuildEnumValues_UnexportableValueIsDiagnostic
	// (coverage_test.go) already pins the Message text alone; this fixture
	// is this rule's sibling-style golden test, exact like its two
	// neighbours above -- a mutant that corrupts only the Hint (e.g. to
	// "BOGUS") survives the message-only unit test but fails this one.
	"enum_unexportable_value",
	"identifier_too_long",

	// readonly_required_no_default is issue #52 / spec §6.5's "combination
	// the validator rejects": a field that is `required: true`, `readonly:
	// true`, and carries no `default:` can never be filled by any insert --
	// every request omits the field (readonly: takes it off the wire), so
	// Postgres sees NULL against a NOT NULL column on every create.
	// Reproduced verbatim from the issue's own trap example
	// (`tag: { type: string, required: true, readonly: true }`), which a
	// throwaway pre-implementation test proved merged code accepted with
	// zero diagnostics before checkUnfillableFields existed.
	"readonly_required_no_default",
	// readonly_required_no_default_belongs_to is the same rule on a
	// belongsTo FK column instead of a plain scalar field: buildRelationField
	// builds a *ir.Field indistinguishable, as far as checkUnfillableFields
	// can tell, from one buildField builds, and both land in e.Fields before
	// checkUnfillableFields runs (see its own doc comment). Without this
	// fixture that claim is only a comment, not a checked fact.
	"readonly_required_no_default_belongs_to",

	// The default_* fixtures are issue #84: buildDefault used to read the
	// source token of a `default:` value instead of the value, so a block
	// scalar became the literal `|` / `>-` (which Postgres accepts for a
	// varchar(3)), and a tag became `!!str`. The decision (spec §13,
	// 2026-12-12) is to reject each form rather than interpret it; every
	// fixture below was a silent wrong default before.
	"default_block_literal",
	"default_block_folded_strip",
	"default_tag_str",
	"default_anchor",
	// Issue #94: `default: null` on a json field was the JSON null before
	// #84; it is refused now, and the hint names the quoted form.
	"default_null_json",

	// Issue #95. Everything below was either goccy's raw "unexpected scalar
	// value type" with the caret one past the value, or a caret one column
	// wide under an anchor or alias.
	//
	// A tag with no value, or a verbatim tag in a flow mapping, makes goccy
	// fail before lapigo sees a node, so those are translated from the
	// syntax error (tagDiagnostic); a verbatim tag in a block mapping parses,
	// and reaches buildDefault like `!!str abcd` does. All three word the
	// refusal the same way. default_tag_non_ascii pins the column in runes,
	// and default_tag_empty_comment that a comment between the tag and what
	// follows does not hide the tag.
	"default_tag_empty",
	"default_tag_null",
	"default_tag_verbatim_flow",
	"default_tag_verbatim_block",
	"default_tag_empty_block",
	"default_tag_empty_comment",
	"default_tag_non_ascii",
	// The key a refused tag sits on is named whichever way it is quoted.
	"default_tag_double_quoted_key",
	"default_tag_single_quoted_key",
	// default_alias is default_anchor's sibling: the caret now spans `*c`,
	// not only the `*`.
	"default_alias",
	// The same raw error was reachable from every value position, not only
	// `default:`: a number, a sequence entry, a relation's target.
	"tag_empty_max",
	"tag_empty_sequence_entry",
	"tag_verbatim_target",
	// A tag with no value written right against a closing bracket. goccy
	// reports these as an invalid tag character, as a flow sequence it
	// cannot close, or glues the bracket to the tag token; none of them
	// leaves a tag token in front of the error token.
	"default_tag_empty_flow_close",
	"default_tag_null_flow_close",
	"default_tag_custom_flow_close",
	"tag_empty_max_flow_close",
	"tag_empty_flow_seq_in_flow_map",
	"tag_empty_sort_flow_seq",
	"tag_empty_values_flow_seq",
	// The `]` is glued to the tag and a `}` follows it: goccy's error is the
	// Invalid token of a tag ended by a brace, and its text still holds the `]`.
	"tag_empty_flow_seq_then_close",
	// The other side of the contract in spec §3.1.1: a tag goccy does parse,
	// off a `default:`, is not worded as a tag. It is here so that the day
	// that changes, the spec sentence that says so changes with it.
	"tag_max_with_value",
}

// successFixtures are the .yaml files under testdata/ that parse cleanly and
// are asserted against the resulting IR elsewhere, so they carry no .diag.
//
// Every fixture must appear either here or in goldenCases; TestParse_NoOrphanFixtures
// enforces it. A hardcoded list that a new fixture can silently fall outside of
// is a fixture that never runs — which is exactly how belongs_to_unknown_on_delete
// sat untested with its error path uncovered.
var successFixtures = map[string]bool{
	"canonical": true,
	// declared_indexes carries the `indexes:` key of spec §3.5; its resolved
	// IR is asserted in index_test.go, including column pointer identity and
	// the exact spans of both declared columns.
	"declared_indexes": true,
	// unfillable_exemptions proves the two exemptions spec §6.5 names for
	// checkUnfillableFields hold: a `pk: true` field and a `version: true`
	// field are both `required: true` in effect (Field.Nullable is false for
	// either) and both absent from CreateInput, yet neither may be rejected
	// -- lapigo supplies both values on every insert itself (spec §3.2,
	// §6.6). Both fields here also carry `readonly: true` and no `default:`,
	// the exact shape that trips the rule on any other field, so this
	// fixture is a false-positive trap for the rule, not just a happy path.
	"unfillable_exemptions": true,
}

// TestParse_NoOrphanFixtures fails when a testdata/*.yaml file is classified
// neither as a diagnostic fixture nor as a success fixture. Adding a fixture
// and forgetting to register it should be a test failure, not silence.
func TestParse_NoOrphanFixtures(t *testing.T) {
	inGolden := make(map[string]bool, len(goldenCases))
	for _, name := range goldenCases {
		inGolden[name] = true
	}

	paths, err := filepath.Glob(filepath.Join("testdata", "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("no fixtures found under testdata/: the glob is wrong, not the corpus")
	}

	for _, p := range paths {
		name := strings.TrimSuffix(filepath.Base(p), ".yaml")
		if !inGolden[name] && !successFixtures[name] {
			t.Errorf("fixture %s.yaml is in neither goldenCases nor successFixtures, so nothing runs it: "+
				"add it to goldenCases (and create %s.diag with -update), or to successFixtures if it parses cleanly "+
				"and is asserted against the IR elsewhere", name, name)
		}
	}
}

func TestParse_Golden(t *testing.T) {
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			yamlPath := filepath.Join("testdata", name+".yaml")
			diagPath := filepath.Join("testdata", name+".diag")

			src, err := os.ReadFile(yamlPath)
			if err != nil {
				t.Fatal(err)
			}

			f := source.File{Name: "lapigo.yaml", Src: src}
			schema, diags := Parse(f)

			got := diags.Render(f)

			if *update {
				if err := os.WriteFile(diagPath, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			want, err := os.ReadFile(diagPath)
			if err != nil {
				t.Fatal(err)
			}

			if got != string(want) {
				t.Errorf("rendered diagnostics mismatch for %s.\n got:\n%s\nwant:\n%s", name, got, string(want))
			}

			if len(diags) == 0 && schema == nil {
				t.Errorf("%s: no diagnostics but schema is nil", name)
			}
			if diags.HasErrors() && schema != nil {
				t.Errorf("%s: has error diagnostics but schema is non-nil", name)
			}
		})
	}
}
