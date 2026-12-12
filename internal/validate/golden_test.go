package validate

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/parse"
	"github.com/cdhdt/lapigo/internal/source"
)

// update regenerates every golden .diag file from the diagnostics Validate
// actually produces, rather than comparing against what is already on disk.
// `go test ./internal/validate/... -run TestValidate_Golden -update` after a
// deliberate wording change; the resulting diff to testdata/ is what gets
// reviewed (CLAUDE.md's golden-file testing convention; internal/parse's
// golden_test.go does the same thing).
var update = flag.Bool("update", false, "update golden .diag files")

// goldenCases lists every table-driven diagnostic fixture: a .yaml file
// under testdata/ that internal/parse must accept cleanly (a non-nil
// *ir.Schema, zero parse diagnostics -- if it doesn't, the fixture is
// testing internal/parse, not this package), and the .diag file holding the
// exact text Validate's diagnostics are expected to render to. One entry per
// rule this package enforces, so a rule tested only by its own success case
// is not silently trusted to also reject what it should.
var goldenCases = []string{
	"sort_key_not_unique", // spec §4.1's worked example, reproduced byte for byte

	// The fixed_* fixtures are spec §5.6's collision class against the fixed
	// declarations and files of the generated model package (Optional,
	// ValidationError; optional.go, validate.go), which a schema-derived
	// name must never take: entity validation_error and entity validation's
	// enum field "error" both produce ValidationError; entities validate
	// and Validate are written to validate.go / Validate.go; entity optional
	// does both at once (Optional and optional.go), one diagnostic for each.
	"fixed_name_entity",
	"fixed_name_enum_type",
	"fixed_file_validate",
	"fixed_file_case_insensitive",
	"fixed_name_and_file_optional",
	// fixed_name_hint_json_member is issue #110: the same collision as the
	// fixture above, on an entity that also has a json member, which makes the
	// model package declare the conditional helpers jsonbNumberFits,
	// jsonbRefusal and jsonbUnit. No schema can take one of those names (they
	// are unexported; a schema-derived name is not), so the hint of a
	// collision with Optional must be the one the fixture above renders, not
	// one that changes because of an unrelated json field.
	"fixed_name_hint_json_member",
	"sort_key_nullable",
	"sort_key_decimal",
	"sort_key_json",

	// sort_key_float is issue #72's decision: NaN and Infinity are legal
	// double precision values the JSON cursor cannot carry, so a float is not
	// a sort key (spec §3.3 rule 4). sort_key_nullable_float pins the order,
	// as sort_key_nullable_decimal does: nullability is reported first.
	"sort_key_float",
	"sort_key_nullable_float",

	// The primary-key rule of spec §3.2/§6.5: an entity that declares `create`
	// needs a plain uuid key, the only kind the generator can mint. One
	// fixture per way to break it; pk_bigint_no_create_ok in successFixtures
	// is the counterpart that keeps the rule from firing on entities without
	// `create`.
	"pk_bigint_create",
	"pk_string_create",
	"pk_belongs_to_create",

	// Issue #86: the survivors of the mutation review of the rule above. The
	// three fixtures before these break it with a bigint, a string and a
	// belongsTo onto a uuid, and a mutant that only knew those still passed.
	// pk_int_create and pk_enum_create keep `pk.Type != uuid` from being
	// narrowed to "bigint or string"; pk_belongs_to_bigint_create is the one
	// fixture where the relation case and the type case are both true, so it
	// alone tells which of the two the rule reports.
	"pk_int_create",
	"pk_enum_create",
	"pk_belongs_to_bigint_create",

	// Issue #114: a belongsTo whose target has an enum primary key is
	// rejected at the relation's `target:` (spec §13, 2026-12-12). One
	// fixture per way to reach it: the key being itself the relation (the
	// issue's schema), an ordinary foreign key of an entity that creates, and
	// a chain, where the enum type reaches the second relation through the
	// first one's key. belongs_to_string_key_ok in successFixtures is the
	// counterpart that keeps the rule from firing on a key of another type.
	"belongs_to_enum_key",
	"belongs_to_enum_key_create",
	"belongs_to_enum_key_chain",
	// Three levels: kind <- mid <- mid2 <- leaf. The hint of leaf.mid2 must
	// say that mid2's key is a relation onto mid (the next hop), not onto
	// kind (the end of the chain), and still name kind as the owner to fix.
	// It also kills an enumKeyOwner that stops after one hop, which no
	// two-level fixture can.
	"belongs_to_enum_key_chain3",

	// Spec §13, 2026-12-12 (plan decision D.11, issue #29): a primary key
	// travels in the path of `get`, `update` and `delete` (§6.9.1) and §6.9.4
	// gives a json value no form outside a request body, so a json key on an
	// entity that declares any of the three is rejected at the key. One
	// fixture per endpoint (a rule that tested `get` alone would pass with
	// `update` or `delete` dropped from it); pk_json_get_delete and
	// pk_json_get_update_delete pin that the hint names exactly the endpoints
	// the entity declares, in the two- and three-item forms; the belongsTo one
	// names the key the type comes from (as #103 does for the sort rule), and
	// pk_json_belongs_to_chain_get_update pins that it is the ROOT key of a
	// chain of belongsTo primary keys (`top.mid` <- `mid.blob` <- `blob.id`),
	// not the immediate target's, which a single hop cannot tell apart.
	// pk_json_create pins that the rule is independent of the uuid rule:
	// `create` carries no key in its path, so a json key with `create` alone
	// gets the uuid diagnostic and nothing from this rule.
	// pk_json_create_get is the other direction of that independence: a json
	// key with `create` AND `get` breaks both rules and holds both
	// diagnostics, at the same span. pk_json_list_get and
	// pk_json_list_get_default_sort pin that `list` does not switch the path
	// rule off, which is the commonest case (an entity declares `list` and
	// `get` together): with an explicit `sort:` the .diag is the path rule's
	// alone, without it the sort rule's and the path rule's.
	// pk_json_no_endpoint_ok and pk_json_list_explicit_sort_ok in
	// successFixtures keep the rule from firing on an entity that declares
	// none of the three.
	"pk_json_get",
	"pk_json_update",
	"pk_json_delete",
	"pk_json_get_delete",
	"pk_json_get_update_delete",
	"pk_json_belongs_to_get",
	"pk_json_belongs_to_chain_get_update",
	"pk_json_create",
	"pk_json_create_get",
	"pk_json_list_get",
	"pk_json_list_get_default_sort",

	// Issue #85: when `sort:` is omitted the parser synthesizes `[-<pk>]`
	// (spec §3.3), so a primary key whose type may not be a sort key is
	// rejected at the key's own declaration -- the only place anything was
	// written -- with a hint naming the real fixes, not "remove it from
	// `sort`". pk_float_explicit_sort_no_list pins that a `sort:` the author
	// did write is still checked where it was written, even with no `list`;
	// pk_float_create_default_sort is the default-endpoints case, which also
	// trips the `create` rule of spec §3.2.
	"pk_float_default_sort",
	"pk_decimal_default_sort",
	"pk_json_default_sort",
	"pk_float_create_default_sort",
	"pk_float_explicit_sort_no_list",

	// Issue #103: when the primary key is a belongsTo, its Type is the
	// target's (internal/parse resolves it), so the diagnostic above named a
	// type the author never wrote and told them to change the wrong field.
	// It now names the primary key the type comes from -- through a chain of
	// belongsTo primary keys for pk_belongs_to_chain_decimal_default_sort --
	// and drops "give it a sortable type" for the belongsTo itself. float and
	// json are the two reasons whose citation differs (rule 4 and §3.4).
	"pk_belongs_to_float_default_sort",
	"pk_belongs_to_json_default_sort",
	"pk_belongs_to_chain_decimal_default_sort",
	"sort_key_mutable_warning", // a warning, not an error -- see TestValidate_WarningDoesNotBlockGeneration

	// version_sort_key_mutable_warning is issue #46's trap check: a
	// version column the server bumps on every write is the worst possible
	// sort key, so validateSortKeyMutability must keep warning on it even
	// after resolveVersion (internal/parse/schema.go) starts requiring
	// `required: true` and rejecting a nullable/wrong-typed/PK version
	// field. The fix for issue #46 must NOT synthesize ReadOnly on the
	// version field or add a Version case to validateSortKeyMutability's
	// exemption list -- either would make this fixture stop warning
	// silently. Only "version" warns here; "id" is the PK and stays exempt.
	"version_sort_key_mutable_warning",
	// sort_key_readonly_exempt_default_warns is issue #45's regression: a
	// `default:` field is settable on update (spec §3.1/§6.5, decided in
	// #16) and so is exactly what rule 5 exists to catch -- it must warn
	// like any other mutable sort key, not be exempted. This fixture (née
	// sort_key_default_and_readonly_exempt, when `default:` alone was still
	// exempt and it lived in successFixtures) keeps both non-last keys from
	// that original case: "created_at" carries only `default: now` and now
	// expects the warning, while "slug" carries `readonly: true` and stays
	// silent, so the ReadOnly exemption -- untouched by this issue, and
	// otherwise untested outside of valid.yaml's non-sort-key "slug" -- is
	// still proven to hold on a non-last key. The last key, "id", is the pk
	// tiebreaker and stays silent via the PK exemption.
	//
	// "slug" also carries `default: pending` since issue #52 (spec §6.5's
	// "combination the validator rejects"): `required: true` plus
	// `readonly: true` with no `default:` is now a parse-time schema error
	// on its own, before Validate ever runs, and this fixture's "slug" must
	// stay `required: true` (a sort key may not be nullable, spec §3.3 rule
	// 3) to keep testing what it always tested. The added `default:` does
	// not touch validateSortKeyMutability's exemption, which looks at
	// PK/ReadOnly/Immutable only, never Default.
	"sort_key_readonly_exempt_default_warns",

	"filter_json",

	// The `default:` rules of issue #68: a default the column cannot hold
	// applies cleanly and then fails every create that leaves the field out,
	// so each is refused where it is written, with the caret on the value.
	// One fixture per kind of refusal; defaults_corpus_test.go holds the
	// breadth, these pin the exact wording. default_valid in successFixtures
	// is the counterpart, and default_second_entity is the mutation-gap
	// regression for validateDefaults' per-entity loop: both faults sit on
	// "zzz_widget", the second entity, behind a clean "article".
	"default_enum_not_a_member",
	"default_string_too_long",
	"default_string_too_long_runes",
	"default_int_out_of_range",
	"default_int_not_an_integer",
	"default_bigint_out_of_range",
	"default_bigint_not_an_integer", // "a bigint", where int reads "an int": the article is part of the contract
	"default_float_out_of_range",
	"default_float_not_a_number",
	"default_decimal_out_of_range",
	"default_decimal_not_a_number",
	"default_bool_invalid",
	"default_date_invalid",
	"default_timestamp_no_offset",
	"default_uuid_malformed",
	// Issue #94: a quoted `now` or `uuid` is text; the hint must not tell the
	// author to write what they wrote.
	"default_timestamp_quoted_now",
	"default_date_quoted_now",
	"default_uuid_quoted_uuid",
	"default_json_invalid",
	"default_json_lone_surrogate",
	"default_nul",
	// default_nul_json and default_nul_int are issue #86: the NUL rule runs
	// before the type is looked at, so the NUL message -- not "not a valid
	// json value", not "not a valid int" -- is what a NUL in a json or int
	// default reports. defaults_corpus_test.go only holds the verdict, which
	// the later check of either type reaches as well; the message is what
	// tells the two apart.
	"default_nul_json",
	"default_nul_int",
	"default_now_on_int",
	"default_uuid_on_int",
	"default_uuid_on_short_string",
	"default_second_entity",

	// filter_reserved_limit and filter_reserved_after are issue #53: spec
	// §6.9.4 reserves the query-parameter names "limit" and "after" for
	// pagination, so a filter whose wire name (Field.Column, per §6.9.2) is
	// either would be silently shadowed by pagination -- the request would
	// either filter on nothing or break pagination, depending on parse
	// order. Both fixtures declare a *scalar* field named "limit"/"after",
	// whose column equals the field name (internal/parse/field.go), so the
	// collision is direct. filter_reserved_belongs_to_ok in successFixtures
	// below is the counterpart this rule needs: a belongsTo relation named
	// "limit" is legal, because its column is "limit_id", not "limit".
	"filter_reserved_limit",
	"filter_reserved_after",

	// filter_list_member_* are issue #115: a filter becomes a member of the
	// entity's <E>ListQuery named after the field's Go name, and Limit and
	// After are the two members the query has of its own. The wire-name rule
	// above compares "limit" and "after" literally and cannot see `limit_`
	// (Go name Limit) or `Limit`; Generate used to be the only thing that
	// refused them, without a position. filter_list_member_no_list_ok and
	// filter_list_member_near_misses_ok in successFixtures are the
	// counterparts.
	"filter_list_member_limit_underscore",
	"filter_list_member_limit_capital",
	"filter_list_member_after_capital",

	"field_method_collision",
	"relation_field_collision",
	"entity_name_collision",
	"enum_type_collision",

	// entity_order_field_method_collision is the mutation-gap regression for
	// Validate's per-entity loop (`for _, e := range schema.Entities`): the
	// violation lives on "zzz_widget", the *second* entity in sorted order,
	// with "article" clean ahead of it. A mutant that clips the loop to only
	// the first entity (e.g. schema.Entities[:1]) produces zero diagnostics
	// here, unlike every older fixture in this list, which all put their
	// fault in "article" -- the first entity -- and so cannot tell a full
	// scan from a truncated one.
	"entity_order_field_method_collision",

	// sort_key_nonlast_violation is the mutation-gap regression for
	// validateSort's per-key loop: both validateSortKeyEligibility and
	// validateSortKeyMutability must run for every key, not only the last
	// one (only validateSortKeyUniqueness is legitimately restricted to the
	// last key, per spec §3.3 rule 2). `sort: [col, id]` puts a nullable,
	// mutable field first and a clean pk tiebreaker last; a mutant that
	// restricts either check to the last key only drops one of the two
	// diagnostics this fixture expects on "col".
	"sort_key_nonlast_violation",

	// enum_field_collision is the mutation-gap regression for
	// schemaPackageDecls' enum-field packageDecl: it is the second ("later")
	// declaration of the pair here, unlike the older enum_type_collision
	// fixture where the enum field is always the earlier declaration and the
	// entity is always the later one. validatePackageNames only ever renders
	// the later declaration's own Pos/EndColumn, so this is the only fixture
	// that exercises the enum field's own span as the one actually rendered
	// in a diagnostic.
	//
	// Since schemaPackageDecls also emits one packageDecl per enum value
	// (packageDecl's own doc comment, review finding F1 on PR #39), the two
	// fields' identical EnumGoType collision here also drags every one of
	// their values into collision with each other -- "draft" against
	// "draft", "published" against "published" -- so this fixture's .diag
	// carries three diagnostics, not one.
	"enum_field_collision",

	// relation_method_collision is the mutation-gap regression for spec
	// §5.6's reserved-name check on the *relation* path through
	// entityMembers: field_method_collision only ever exercised a plain
	// field named "validate"; this fixture is a `belongsTo` relation named
	// "validate" instead.
	"relation_method_collision",

	// sort_key_nullable_decimal is the mutation-gap regression for
	// validateSortKeyEligibility's switch order: "price" is both nullable
	// and decimal, so IsSortEligible's own nullability-first check and this
	// function's switch must agree on which reason wins. A mutant that
	// checks the decimal case before nullability would render the wrong
	// message/hint for this fixture without IsSortEligible's return value
	// itself changing.
	"sort_key_nullable_decimal",

	// The declared-index rules of spec §3.5/§7.2: a column that is not a
	// declared filter, an entry naming one filter (the derived set already
	// covers single filters), a column named twice, and two entries naming
	// the same combination. declared_indexes_valid.yaml is the success
	// counterpart, including two entries over the same filters in different
	// orders -- genuinely different indexes, so both are legal.
	"index_column_not_a_filter",
	"index_single_filter",
	"index_duplicate_column",
	"index_duplicate_entry",

	// set_null_on_required is the DDL-driven relation rule: NOT NULL plus
	// ON DELETE SET NULL applies cleanly and then fails on every delete of
	// a referenced row. nullable_set_null in successFixtures is the legal
	// counterpart.
	"set_null_on_required",

	// entity_triple_collision is the mutation-gap regression for
	// validatePackageNames' own `seen` map: three entities named a_x, aX and
	// a__x (sorted by ir.Schema.Freeze into aX, a__x, a_x) all produce Go
	// identifier "AX" (goName strips underscores). The correct behaviour
	// keeps the *first* declared member ("aX", first in sorted order) as
	// "prior" for every subsequent collision; a mutant that overwrites
	// seen[goName] on every hit would instead report "a__x" as prior for the
	// third entity's diagnostic.
	//
	// validateEntityStructNames' own `seen` map (fields+relations within one
	// entity) has the identical pattern but no three-way collision can ever
	// reach it through parse.Parse: any two plain fields with a colliding
	// GoName are already rejected by internal/parse's own
	// checkFieldCollisions before an *ir.Schema exists, and two `belongsTo`
	// relations with a colliding GoName always also collide on their own
	// underlying FK field's GoName (goName(name)+"ID"), which
	// checkFieldCollisions catches for the same reason. The only pairing
	// that reaches validateEntityStructNames at all is exactly one plain
	// field against exactly one relation (relation_field_collision.yaml) --
	// there is no third member to add. TestValidateEntityStructNames_KeepsFirstPriorAcrossThreeWayCollision
	// in names_test.go covers this by calling validateEntityStructNames
	// directly on a hand-built *ir.Entity, the same way
	// TestValidateSortKeyEligibility_UnknownFieldType in sort_test.go
	// bypasses parse.Parse to reach a state parse.Parse itself would refuse
	// to construct.
	"entity_triple_collision",

	// enum_value_collision is issue #24's own fixture: two values of the
	// same enum field ("in-progress" and "in_progress") whose computed Go
	// identifiers collide on "InProgress". Before this fixture existed
	// (and before ir.Field.EnumValues carried a computed GoName at all),
	// this schema parsed and validated with zero diagnostics and would
	// have reached the generator as two colliding constant declarations --
	// exactly the defect spec §5.6 says must be rejected, never mangled.
	"enum_value_collision",

	// enum_constant_cross_field_collision is review finding F1 on PR #39:
	// validateEnumValueNames' own doc comment claimed "an enum field's
	// generated constants live under that field's own EnumGoType and are
	// never mixed with another field's" -- false. A generated constant's
	// name is EnumGoType + GoName, and EnumGoType is itself
	// entityGoName + goName(fieldName) (internal/parse/field.go): field
	// "state" with value "x_y" produces "Task"+"State"+"XY" = "TaskStateXY",
	// and field "state_x" with value "y" produces "Task"+"StateX"+"Y" =
	// the same "TaskStateXY". Concatenating two variable-length prefixes is
	// ambiguous, so two different fields' constants collide freely -- this
	// rendered zero diagnostics before schemaPackageDecls grew one
	// packageDecl per enum constant.
	"enum_constant_cross_field_collision",

	// The leading_digit_* fixtures are issue #78: the identifier grammar
	// accepts `_1x`, goName drops the underscore, and the Go name `1x` made
	// the generator emit `type 1x struct` -- a schema that validated clean
	// and failed Generate with "rendered output is not valid Go". One
	// fixture per declaration that carries the name: an entity, a field, and
	// a belongsTo (whose FK field is `1xID`). An enum field is a field, so
	// field covers it.
	//
	// leading_digit_entity_with_enum is the cascade check: every enum type
	// and constant of entity `_1x` is `1x...` too, and reporting each would
	// bury the one name to rename under its own consequences, so the entity
	// is the only diagnostic. leading_digit_not_a_collision is the same
	// restraint for collisions: `_1x` and `__1x` both give `1x`, each is
	// already rejected, and a third diagnostic blaming one for the other
	// would be §13 2026-09-09's F2 again.
	// leading_digit_enum_not_a_collision gives each of those two entities
	// an enum field: the enum types are both `1xStatus` and the constants
	// both `1xStatusDraft` and `1xStatusPublished`, and a type or constant
	// built on a rejected entity is left out of the comparison along with
	// the entity itself, so the two entity diagnostics are all there is.
	// A comparison that skipped only the entity's own declaration would add
	// an enum type and two constant collisions here.
	//
	// An enum *value* has no fixture here, on purpose: its identifier is
	// EnumGoType + GoName, so a value `1x` is `ArticleStatus1x`, valid Go,
	// and stays legal (leading_digit_ok in successFixtures). The constant's
	// own rule is tested on a hand-built IR in leadingdigit_test.go.
	"leading_digit_entity",
	"leading_digit_field",
	"leading_digit_relation",
	"leading_digit_entity_with_enum",
	"leading_digit_not_a_collision",
	"leading_digit_enum_not_a_collision",

	// leading_digit_hooks_not_a_collision is the same restraint in the hooks
	// package, where the entity's Go name sits in the middle of the
	// identifier: `_1x` is `Noop1xHooks` there, a name that does not begin
	// with a digit, and `noop_1x`'s interface is `Noop1xHooks` too. `_1x` is
	// already rejected, so `noop_1x`, a legal name, must not be blamed for it.
	"leading_digit_hooks_not_a_collision",

	// leading_digit_member_not_a_collision is the entity-level version: a
	// plain field `_1x` and a belongsTo `__1x` both have the Go name `1x`
	// (the relation's; its foreign-key field is `1xID`), a pair parse does
	// not reject and validateEntityStructNames would otherwise report.
	"leading_digit_member_not_a_collision",

	// Issue #75: the derived names the validator did not compare. An input
	// type is `<E>CreateInput` / `<E>UpdateInput` and exists only for an
	// entity that declares create / update, so it is blamed on the entity or
	// enum value that takes the same identifier, never on the entity it was
	// derived from. input_type_not_emitted_ok in successFixtures is the
	// counterpart: the same names, with the endpoint absent, are legal.
	"input_type_entity_collision",
	"input_type_update_entity_collision",
	"input_type_enum_value_collision",

	// file_name_case_only is the other half of issue #75: two entities whose
	// files differ only in case, which `go build` refuses on every OS.
	"file_name_case_only",

	// Issue #70: hooks has its own identifier namespace. Noop<E>Hooks of
	// `article` is <E>Hooks of `noop_article`; the two entities have
	// distinct Go names and distinct files, so only a hooks comparison sees
	// it. hooks_fixed_file_error is the hooks row of the fixed-name table:
	// error.go. The _ok fixtures are the same names without a write
	// operation, where hooks has nothing for the entity.
	"hooks_noop_collision",
	"hooks_fixed_file_error",

	// Issue #73: file names the Go toolchain gives a meaning to. A name that
	// is the whole of a platform or test word has no underscore and is not
	// affected (file_name_near_misses_ok in successFixtures).
	"file_name_test_suffix",
	"file_name_goos_suffix",
	"file_name_goarch_suffix",
	"file_name_goos_goarch_suffix",
	"file_name_leading_underscore",

	// Issue #98. file_name_case_only_same_go_name: `abc` and `Abc` have one
	// Go name and files that differ only in case, and renaming either fixes
	// both, so there is one diagnostic (the identifier's), not two on one
	// span. file_name_leading_underscore_then_test pins the decision on the
	// other half: `_x_test` is told about its leading underscore only (one
	// diagnostic per name, spec §13 2026-12-12), and `x_test`, the rename the
	// hint leads to, is then refused for its `_test` suffix in a second round.
	"file_name_case_only_same_go_name",
	"file_name_leading_underscore_then_test",
}

// successFixtures are the .yaml files under testdata/ that both
// internal/parse and this package accept with zero diagnostics -- the
// passing counterpart every error-severity rule in goldenCases needs
// (CLAUDE.md: "a test that cannot fail on the bug it exists to catch is
// worse than no test"). "valid" is the shared, multi-entity counterpart
// exercising most rules at once.
var successFixtures = map[string]bool{
	"valid": true,

	// pk_json_no_endpoint_ok is the success counterpart of the pk_json_get,
	// _update, _delete fixtures: a json primary key on an entity with no
	// endpoint at all is nothing the path rule applies to. It is the json
	// counterpart of pk_float_no_list_ok's "no `list`, nothing is paginated"
	// (it replaces pk_json_no_list_ok, which kept `get`, `update` and
	// `delete`).
	"pk_json_no_endpoint_ok": true,

	// pk_json_list_explicit_sort_ok is the other json-keyed entity that
	// validates: with `list` and an explicit `sort:` that ends in another
	// unique field (`slug`), no rule looks at the json key -- the sort rule
	// only blames it when `sort:` is omitted and the parser synthesizes
	// `[-<pk>]` (spec §3.3), `create` is absent, and so are the three
	// endpoints that put the key in a path. `endpoints: []` is therefore NOT
	// the only json-keyed entity that is valid; this fixture is what keeps
	// that sentence from being written down without being checked.
	"pk_json_list_explicit_sort_ok": true,

	// fixed_names_near_miss is the success counterpart of the fixed_*
	// fixtures: names that merely share a prefix with a fixed one (optionals,
	// validator, and an enum "errors" on entity validation) must stay legal.
	// A check that matched on a prefix, or on a plural, would reject them.
	"fixed_names_near_miss": true,

	// default_valid is the success counterpart of every default_* fixture
	// above: one field of each type carrying a default at the edge of what
	// its column holds (the smallest int, a three-character name that is six
	// bytes, a denormal float), plus both keywords where they fit. The
	// scalars are written unquoted wherever YAML allows, so the literal that
	// reaches the validator is what a user's file produces, not what a
	// test helper quoted.
	"default_valid": true,

	// pk_bigint_no_create_ok is the counterpart of the pk_*_create fixtures:
	// the same bigint key, but the entity lists no `create`, so nothing needs
	// to mint the key and the schema stays legal.
	"pk_bigint_no_create_ok": true,

	// The success counterparts of the pk_*_default_sort fixtures: with no
	// `list` nothing is paginated, so the synthesized sort is not checked
	// (issue #85), and with an explicit `sort:` on a unique, sortable field
	// the key's own type no longer matters.
	"pk_float_no_list_ok":       true,
	"pk_decimal_no_list_ok":     true,
	"pk_float_explicit_sort_ok": true,
	// There is no pk_json_no_list_ok: a json key with `get`, `update` or
	// `delete` and no `list` was legal until the path rule above (pk_json_get
	// and its siblings). A json key is still valid with no endpoint at all
	// (pk_json_no_endpoint_ok) and with `list` alone provided `sort:` is
	// explicit and ends in a unique field (pk_json_list_explicit_sort_ok),
	// both at the top of this list.

	// Issue #103's counterpart: a belongsTo key onto an unsortable key is
	// only rejected where `list` could page by it.
	"pk_belongs_to_float_no_list_ok": true,

	// declared_indexes_valid is the success counterpart of the four index
	// fixtures above: two declared entries over the same filter pair in
	// different orders, both legal (they are different indexes), zero
	// diagnostics.
	"declared_indexes_valid": true,

	// nullable_set_null is the success counterpart of set_null_on_required:
	// an optional relation may null out when its target is deleted.
	"nullable_set_null": true,

	// enum_value_same_raw_across_fields is the success counterpart of
	// enum_value_collision and enum_constant_cross_field_collision: two
	// enum fields named "status" on two different entities ("article" and
	// "task"), each with the exact same raw values ([draft, published]),
	// must not be reported as colliding with each other. Their generated
	// constants don't collide because EnumGoType already carries the
	// entity's own name ("ArticleStatus" vs "TaskStatus" -- see
	// packageDecl's doc comment), not because of any per-field scoping in
	// the check itself; validatePackageNames compares every enum constant
	// against every other one in the whole schema.
	"enum_value_same_raw_across_fields": true,

	// filter_reserved_belongs_to_ok is the false-positive check for issue
	// #53's rule: a belongsTo relation named "limit" resolves to the field
	// Column "limit_id" (internal/parse/relation.go's
	// `Column: name.Value + "_id"`), not "limit", so filtering on it must
	// stay legal even though the reserved check now exists.
	"filter_reserved_belongs_to_ok": true,

	// store_names_near_misses_ok is the counterpart of the store's name
	// comparison (plan T11): every pair of entities whose prefix and suffix
	// forms could have met in the store package, none of which does. It is
	// also compiled, by internal/gen's TestGenerate_StoreNamesNeverCollide.
	"store_names_near_misses_ok": true,

	// The counterparts of issue #115's fixtures: the same Go names as filters
	// of an entity with no `list` (which has no ListQuery to collide in), and
	// the names next to Limit and After that are not members.
	"filter_list_member_no_list_ok":     true,
	"filter_list_member_near_misses_ok": true,

	// leading_digit_ok is the false-positive check for issue #78's rule. A
	// name whose first character after its underscores is a letter is fine
	// (`a_1`, `_b_2`, `c_3`), and so is an enum value that begins with a
	// digit or an underscore and a digit: the generated constant is
	// EnumGoType + GoName (A1S1x, A1S2fa, A1S3D, A1S4), which begins with a
	// letter. Rejecting such a value would refuse values like `2fa` and
	// `4k` that compile.
	"leading_digit_ok": true,

	// The counterparts of the issue #70, #73 and #75 fixtures above: each
	// uses the names the rule is about, in the situation where the generator
	// emits nothing that could collide or be ignored.
	"input_type_not_emitted_ok":           true,
	"hooks_noop_read_only_ok":             true,
	"hooks_fixed_file_error_read_only_ok": true,
	"file_name_near_misses_ok":            true,
	"belongs_to_string_key_ok":            true,
}

// TestValidate_NoOrphanFixtures fails when a testdata/*.yaml file is
// classified neither as a diagnostic fixture nor as a success fixture.
// Copied from internal/parse/golden_test.go's TestParse_NoOrphanFixtures:
// adding a fixture and forgetting to register it should be a test failure,
// not silence.
func TestValidate_NoOrphanFixtures(t *testing.T) {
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
				"add it to goldenCases (and create %s.diag with -update), or to successFixtures if it parses "+
				"and validates cleanly", name, name)
		}
	}
}

// warningOnlyGoldenCases lists the goldenCases fixtures whose diagnostics are
// warnings alone, by design (spec §3.3 rule 5: a mutable sort key warns and
// does not block generation). Every other entry of goldenCases must render at
// least one error: see TestValidate_Golden.
var warningOnlyGoldenCases = map[string]bool{
	"sort_key_mutable_warning":               true,
	"version_sort_key_mutable_warning":       true,
	"sort_key_readonly_exempt_default_warns": true,
}

// TestValidate_Golden compares Validate's rendering of every goldenCases
// fixture to its .diag file, and holds each fixture to refusing something.
func TestValidate_Golden(t *testing.T) {
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			f := readFixture(t, name)

			schema, parseDiags := parse.Parse(f)
			if len(parseDiags) != 0 {
				t.Fatalf("fixture %s.yaml must parse cleanly (it tests Validate, not Parse); got parse diagnostics:\n%s",
					name, parseDiags.Render(f))
			}
			if schema == nil {
				t.Fatalf("fixture %s.yaml: parse.Parse returned a nil schema with no diagnostics", name)
			}

			diags := Validate(schema, f.Name)
			got := diags.Render(f)

			// A fixture in goldenCases is a schema Validate must refuse. The
			// .diag comparison below cannot say so: `-update` writes whatever
			// Validate produced, and a rule that stopped firing leaves an
			// empty (or warning-only) .diag that then matches itself. Issue
			// #140: with the call to validateFilterListQueryMembers removed,
			// the three filter_list_member_* fixtures regenerated to empty
			// files and the whole test stayed green.
			if wantsOnlyWarnings := warningOnlyGoldenCases[name]; !wantsOnlyWarnings && !diags.HasErrors() {
				t.Errorf("fixture %s.yaml renders no error-severity diagnostic, so it proves no rule refuses anything:\n%q", name, got)
			} else if wantsOnlyWarnings && diags.HasErrors() {
				t.Errorf("fixture %s.yaml is listed in warningOnlyGoldenCases but renders an error:\n%s", name, got)
			}

			diagPath := filepath.Join("testdata", name+".diag")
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
		})
	}
}

// TestValidate_SuccessFixtures asserts that every fixture in successFixtures
// parses and validates with zero diagnostics -- the passing counterpart
// CLAUDE.md's testing section requires alongside every failure case: "a rule
// tested only by its failure does not prove it accepts what it should."
func TestValidate_SuccessFixtures(t *testing.T) {
	for name := range successFixtures {
		t.Run(name, func(t *testing.T) {
			f := readFixture(t, name)

			schema, parseDiags := parse.Parse(f)
			if len(parseDiags) != 0 {
				t.Fatalf("fixture %s.yaml must parse cleanly; got parse diagnostics:\n%s", name, parseDiags.Render(f))
			}
			if schema == nil {
				t.Fatalf("fixture %s.yaml: parse.Parse returned a nil schema with no diagnostics", name)
			}

			diags := Validate(schema, f.Name)
			if len(diags) != 0 {
				t.Errorf("fixture %s.yaml: want zero diagnostics, got:\n%s", name, diags.Render(f))
			}
		})
	}
}

func readFixture(t *testing.T, name string) source.File {
	t.Helper()
	src, err := os.ReadFile(filepath.Join("testdata", name+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return source.File{Name: "lapigo.yaml", Src: src}
}
