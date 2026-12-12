package gen

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/parse"
	"github.com/cdhdt/lapigo/internal/source"
	"github.com/cdhdt/lapigo/internal/validate"
)

// widgetEntityForValidateTests is a hand-built IR entity (not a testdata
// fixture) exercising every shape validateMembersFor has to distinguish:
//
//   - name: required, max: 5 -- mandatory AND a length check.
//   - status: required enum -- mandatory AND an enum-membership check.
//   - category: required with a default -- NOT mandatory (the default
//     supplies it), but the column is still NOT NULL, so an explicit null
//     must still be rejected (spec §3.1, §6.5's "default: means supplied at
//     insert, not never settable").
//   - code: required AND immutable -- mandatory on CreateInput, absent
//     from UpdateInput altogether (spec §6.5's UpdateInputPresence row for
//     immutable). The one shape on which the two accessors give different
//     answers, so the one that tells createValidateMembers asking
//     UpdateInputPresence from asking CreateInputPresence.
//   - label: required with a default, max: 4 -- NullCheck (null rejected, the
//     default supplies absence) AND a length check: the value check in the
//     null-rejecting branch.
//   - mode: required enum with a default -- NullCheck AND an enum check.
//   - note: optional (nullable), max: 3 -- a length check with no
//     mandatory or null-rejection test at all: null is a legitimate value.
//   - body: optional (nullable) text, no max, not enum -- the NUL check
//     alone (issue #67).
//   - meta: optional (nullable) json -- the NUL check on a document's
//     strings and keys (issue #67).
//   - views: optional (nullable) int -- nothing to check, and therefore
//     absent from the returned slice entirely.
//   - slug: optional (nullable) readonly string -- Hidden, off the wire
//     entirely, but a hook can set it, and the store validates again after
//     the hook (spec §6.5, §13, issue #96): the NUL check alone, never a
//     mandatory test, since a request cannot carry it.
//   - id: pk, version: the version column -- both Absent.
//
// The same Fields slice is reused for CreateInput and UpdateInput. They
// project the same visible set except for code, which is immutable, so
// beyond that the differences the two accessors must produce are IsCreate
// (spec §6.5's differing "missing" test) and the entity's HasCreate/
// HasUpdate gating, which is plan.go's concern, not this function's.
func widgetEntityForValidateTests() *ir.Entity {
	maxName := 5
	maxNote := 3
	maxLabel := 4
	return &ir.Entity{
		Name:   "widget",
		GoName: "Widget",
		Table:  "widgets",
		Fields: []*ir.Field{
			{Name: at("id"), GoName: "ID", Column: "id", Type: ir.FieldTypeUUID, PK: true},
			{Name: at("name"), GoName: "Name", Column: "name", Type: ir.FieldTypeString, Nullable: false, Max: &maxName},
			{Name: at("status"), GoName: "Status", Column: "status", Type: ir.FieldTypeEnum, Nullable: false,
				EnumGoType: "WidgetStatus",
				EnumValues: []ir.EnumValue{
					{Name: at("draft"), GoName: "Draft"},
					{Name: at("published"), GoName: "Published"},
				},
			},
			{Name: at("category"), GoName: "Category", Column: "category", Type: ir.FieldTypeString, Nullable: false,
				Default: &ir.DefaultValue{Kind: ir.DefaultLiteral, Literal: "general"}},
			{Name: at("code"), GoName: "Code", Column: "code", Type: ir.FieldTypeString, Nullable: false, Immutable: true},
			{Name: at("label"), GoName: "Label", Column: "label", Type: ir.FieldTypeString, Nullable: false, Max: &maxLabel,
				Default: &ir.DefaultValue{Kind: ir.DefaultLiteral, Literal: "x"}},
			{Name: at("mode"), GoName: "Mode", Column: "mode", Type: ir.FieldTypeEnum, Nullable: false,
				EnumGoType: "WidgetMode",
				EnumValues: []ir.EnumValue{
					{Name: at("auto"), GoName: "Auto"},
					{Name: at("manual"), GoName: "Manual"},
				},
				Default: &ir.DefaultValue{Kind: ir.DefaultLiteral, Literal: "auto"}},
			{Name: at("note"), GoName: "Note", Column: "note", Type: ir.FieldTypeString, Nullable: true, Max: &maxNote},
			{Name: at("body"), GoName: "Body", Column: "body", Type: ir.FieldTypeText, Nullable: true},
			{Name: at("meta"), GoName: "Meta", Column: "meta", Type: ir.FieldTypeJSON, Nullable: true},
			{Name: at("views"), GoName: "Views", Column: "views", Type: ir.FieldTypeInt, Nullable: true},
			{Name: at("slug"), GoName: "Slug", Column: "slug", Type: ir.FieldTypeString, ReadOnly: true, Nullable: true},
			{Name: at("version"), GoName: "Version", Column: "version", Type: ir.FieldTypeInt, Version: true, Nullable: false},
		},
		Endpoints: []ir.Endpoint{{Kind: ir.EndpointCreate}, {Kind: ir.EndpointUpdate}},
	}
}

// TestCreateValidateMembers pins the exact member list createValidateMembers
// produces for widgetEntityForValidateTests, field by field. Asserted whole,
// not with a length check or a substring: CLAUDE.md's "assert on exact
// values" rule exists precisely because a relational or partial assertion
// here would pass with the mandatory/nullcheck table silently swapped.
func TestCreateValidateMembers(t *testing.T) {
	got := createValidateMembers(widgetEntityForValidateTests())

	want := []validateMember{
		{
			GoName: "Name", Column: "name", IsCreate: true, Mandatory: true,
			HasMax: true, Max: 5, MaxMessage: "must be at most 5 characters",
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
		{
			GoName: "Status", Column: "status", IsCreate: true, Mandatory: true,
			IsEnum: true, EnumGoType: "WidgetStatus",
			EnumValues: []ir.EnumValue{
				{Name: at("draft"), GoName: "Draft"},
				{Name: at("published"), GoName: "Published"},
			},
			EnumMessage: "must be one of: draft, published",
		},
		{
			GoName: "Category", Column: "category", IsCreate: true, Mandatory: false, NullCheck: true,
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
		{
			GoName: "Code", Column: "code", IsCreate: true, Mandatory: true,
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
		{
			GoName: "Label", Column: "label", IsCreate: true, Mandatory: false, NullCheck: true,
			HasMax: true, Max: 4, MaxMessage: "must be at most 4 characters",
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
		{
			GoName: "Mode", Column: "mode", IsCreate: true, Mandatory: false, NullCheck: true,
			IsEnum: true, EnumGoType: "WidgetMode",
			EnumValues: []ir.EnumValue{
				{Name: at("auto"), GoName: "Auto"},
				{Name: at("manual"), GoName: "Manual"},
			},
			EnumMessage: "must be one of: auto, manual",
		},
		{
			GoName: "Note", Column: "note", IsCreate: true, Mandatory: false, NullCheck: false,
			HasMax: true, Max: 3, MaxMessage: "must be at most 3 characters",
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
		{
			GoName: "Body", Column: "body", IsCreate: true,
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
		{
			GoName: "Meta", Column: "meta", IsCreate: true,
			CheckJSON: true,
		},
		{
			GoName: "Slug", Column: "slug", IsCreate: true,
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("createValidateMembers = %#v, want %#v", got, want)
	}
}

// TestUpdateValidateMembers pins the same matrix for UpdateInput, whose
// differences from Create's are IsCreate -- the "missing" test's shape, spec
// §6.5's "!Present() || IsNull() on CreateInput; IsNull() alone on
// UpdateInput" -- and the absence of code, which is immutable and therefore
// has no UpdateInput member to check.
func TestUpdateValidateMembers(t *testing.T) {
	got := updateValidateMembers(widgetEntityForValidateTests())

	want := []validateMember{
		{
			GoName: "Name", Column: "name", IsCreate: false, Mandatory: true,
			HasMax: true, Max: 5, MaxMessage: "must be at most 5 characters",
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
		{
			GoName: "Status", Column: "status", IsCreate: false, Mandatory: true,
			IsEnum: true, EnumGoType: "WidgetStatus",
			EnumValues: []ir.EnumValue{
				{Name: at("draft"), GoName: "Draft"},
				{Name: at("published"), GoName: "Published"},
			},
			EnumMessage: "must be one of: draft, published",
		},
		{
			GoName: "Category", Column: "category", IsCreate: false, Mandatory: false, NullCheck: true,
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
		{
			GoName: "Label", Column: "label", IsCreate: false, Mandatory: false, NullCheck: true,
			HasMax: true, Max: 4, MaxMessage: "must be at most 4 characters",
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
		{
			GoName: "Mode", Column: "mode", IsCreate: false, Mandatory: false, NullCheck: true,
			IsEnum: true, EnumGoType: "WidgetMode",
			EnumValues: []ir.EnumValue{
				{Name: at("auto"), GoName: "Auto"},
				{Name: at("manual"), GoName: "Manual"},
			},
			EnumMessage: "must be one of: auto, manual",
		},
		{
			GoName: "Note", Column: "note", IsCreate: false, Mandatory: false, NullCheck: false,
			HasMax: true, Max: 3, MaxMessage: "must be at most 3 characters",
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
		{
			GoName: "Body", Column: "body", IsCreate: false,
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
		{
			GoName: "Meta", Column: "meta", IsCreate: false,
			CheckJSON: true,
		},
		{
			GoName: "Slug", Column: "slug", IsCreate: false,
			CheckNUL: true, NULMessage: "must not contain a NUL character",
		},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("updateValidateMembers = %#v, want %#v", got, want)
	}
}

// TestValidateMembersFor_SkipsAbsentMembers pins that pk and version never
// reach the returned slice at all -- not even as a no-op entry: they have no
// member on either input type.
func TestValidateMembersFor_SkipsAbsentMembers(t *testing.T) {
	e := widgetEntityForValidateTests()
	for _, members := range [][]validateMember{createValidateMembers(e), updateValidateMembers(e)} {
		for _, m := range members {
			if m.GoName == "ID" || m.GoName == "Version" {
				t.Errorf("validateMembersFor produced a member for %q, which has no input member", m.GoName)
			}
		}
	}
}

// TestValidateMembersFor_HiddenMembers pins issue #96's rule: a readonly
// member is off the wire, but a hook can set it after the handler's Validate,
// and the store validates again once the hook has run, so Validate holds its
// value to the checks a visible member's gets -- and never to mandatoriness,
// which would reject every request before the hook could supply it. The
// readonly member here is the shape that reaches NullCheck: required, with a
// default, as `created_at` is in the spec's own example.
func TestValidateMembersFor_HiddenMembers(t *testing.T) {
	max := 3
	e := &ir.Entity{
		Name: "gadget", GoName: "Gadget", Table: "gadgets",
		Fields: []*ir.Field{
			{Name: at("id"), GoName: "ID", Column: "id", Type: ir.FieldTypeUUID, PK: true},
			{Name: at("stamp"), GoName: "Stamp", Column: "stamp", Type: ir.FieldTypeString, Nullable: false, ReadOnly: true, Max: &max,
				Default: &ir.DefaultValue{Kind: ir.DefaultLiteral, Literal: "x"}},
			{Name: at("doc"), GoName: "Doc", Column: "doc", Type: ir.FieldTypeJSON, Nullable: true, ReadOnly: true},
			{Name: at("rank"), GoName: "Rank", Column: "rank", Type: ir.FieldTypeInt, Nullable: true, ReadOnly: true},
			// A readonly enum with a default: the shape a hook can write an
			// undeclared value into, and the one that must stay membership-
			// checked or the value reaches the CHECK constraint (23514,
			// unmapped, a 500: issue #96 closed exactly that).
			{Name: at("tier"), GoName: "Tier", Column: "tier", Type: ir.FieldTypeEnum, Nullable: false, ReadOnly: true,
				EnumGoType: "GadgetTier",
				EnumValues: []ir.EnumValue{
					{Name: at("basic"), GoName: "Basic"},
					{Name: at("pro"), GoName: "Pro"},
				},
				Default: &ir.DefaultValue{Kind: ir.DefaultLiteral, Literal: "basic"}},
		},
		Endpoints: []ir.Endpoint{{Kind: ir.EndpointCreate}, {Kind: ir.EndpointUpdate}},
	}
	for _, isCreate := range []bool{true, false} {
		members := updateValidateMembers(e)
		if isCreate {
			members = createValidateMembers(e)
		}
		want := []validateMember{
			{
				GoName: "Stamp", Column: "stamp", IsCreate: isCreate, Mandatory: false, NullCheck: true,
				HasMax: true, Max: 3, MaxMessage: "must be at most 3 characters",
				CheckNUL: true, NULMessage: "must not contain a NUL character",
			},
			{GoName: "Doc", Column: "doc", IsCreate: isCreate, CheckJSON: true},
			{
				GoName: "Tier", Column: "tier", IsCreate: isCreate, Mandatory: false, NullCheck: true,
				IsEnum: true, EnumGoType: "GadgetTier",
				EnumValues: []ir.EnumValue{
					{Name: at("basic"), GoName: "Basic"},
					{Name: at("pro"), GoName: "Pro"},
				},
				EnumMessage: "must be one of: basic, pro",
			},
		}
		if !reflect.DeepEqual(members, want) {
			t.Errorf("validate members (create = %v) = %#v, want %#v", isCreate, members, want)
		}
	}
}

// TestValidateMembersFor_ExcludesFieldsWithNoCheckAtAll pins that "views" --
// optional, nullable, an int -- contributes no entry: there is nothing
// Validate could ever say about it, so the member list, and therefore the
// generated method, carries no dead branch for it. (It used to be "body", an
// optional text; issue #67 gave every string, text and json member a NUL
// check, so body is a member now.)
func TestValidateMembersFor_ExcludesFieldsWithNoCheckAtAll(t *testing.T) {
	e := widgetEntityForValidateTests()
	for _, members := range [][]validateMember{createValidateMembers(e), updateValidateMembers(e)} {
		for _, m := range members {
			if m.GoName == "Views" {
				t.Errorf("validateMembersFor produced a member for \"Views\", which has nothing to check")
			}
		}
	}
}

// validateRunSchema is the schema TestGeneratedValidate_Runs compiles and
// executes for real, chosen to reach every check Validate emits through a
// real json.Unmarshal, not a hand-built Optional[T]:
//
//   - name: required, max: 5 -- mandatory member AND a length check.
//   - status: required enum -- mandatory member AND an enum-membership check.
//   - category: required with a default -- optional (the default supplies
//     it at insert), but the column is NOT NULL, so an explicit null must
//     still be rejected (spec §3.1, §6.5).
//   - code: required AND immutable -- mandatory on create, not a member of
//     the update input at all.
//   - label: required with a default, max: 4 -- the null-rejecting branch
//     must still check the value it is given.
//   - mode: required enum with a default -- same, for an enum.
//   - note: optional (nullable), max: 3 -- a length check where a null is a
//     legitimate value.
//   - body: optional (nullable) text with no max -- before issue #67 it
//     had nothing to check; now it carries the NUL check alone.
//   - meta: optional (nullable) json -- the NUL check on the strings and
//     keys of a document (jsonb refuses \u0000, SQLSTATE 22P05).
//
// and a second entity, gadget, for the two json shapes widget's optional
// meta does not reach -- the two branches of validate_member that the NUL
// check had to be added to, and where the template's condition and
// usesBytes/usesStrings (plan.go) must agree for the file to compile:
//
//   - doc: required json -- the Mandatory branch (`required` / value check).
//   - extra: required json with a default -- the NullCheck branch (`must not be
//     null` / value check).
//
// It is parsed from inline YAML with the real pipeline (parse.Parse,
// validate.Validate, Schema.Freeze) rather than a testdata/*.yaml fixture,
// so it needs no entry in goldenCases and is invisible to
// TestGolden_NoOrphanFixtures -- this schema's output is never compared
// byte for byte, only compiled and run.
func validateRunSchema(t *testing.T) *ir.Schema {
	t.Helper()

	const yaml = `entities:
  widget:
    fields:
      id:       { type: uuid, pk: true }
      name:     { type: string, required: true, max: 5 }
      status:   { type: enum, values: [draft, published], required: true }
      category: { type: string, required: true, default: general }
      code:     { type: string, required: true, immutable: true }
      label:    { type: string, required: true, default: x, max: 4 }
      mode:     { type: enum, values: [auto, manual], required: true, default: auto }
      note:     { type: string, max: 3 }
      body:     { type: text }
      meta:     { type: json }
    endpoints: [create, update]
  gadget:
    fields:
      id:    { type: uuid, pk: true }
      doc:   { type: json, required: true }
      extra: { type: json, required: true, default: "{}" }
    endpoints: [create, update]
`
	f := source.File{Name: "lapigo.yaml", Src: []byte(yaml)}
	schema, diags := parse.Parse(f)
	if len(diags) != 0 {
		t.Fatalf("validateRunSchema must parse cleanly; got:\n%s", diags.Render(f))
	}
	vdiags := validate.Validate(schema, f.Name)
	if err := vdiags.Err(); err != nil {
		t.Fatalf("validateRunSchema must carry no error-severity diagnostics; got:\n%s", vdiags.Render(f))
	}
	if err := schema.Freeze(); err != nil {
		t.Fatalf("validateRunSchema must freeze: %v", err)
	}
	return schema
}

// harnessSrc is a small hand-written program, not generated by this
// package, that decodes real JSON request bodies into the generated
// WidgetCreateInput/WidgetUpdateInput, calls the generated Validate, and
// prints one line per case. It is the "run it" half of issue #28's
// requirement: a rendered template that type-checks is not evidence that
// Validate does what spec §6.5 says, only that it compiles.
//
// %[1]s is the generated model package's full import path, which depends on
// the module path TestGeneratedValidate_Runs generates under.
const harnessSrc = `package main

import (
	"encoding/json"
	"fmt"
	"os"

	"%[1]s"
)

var ok = true

// check runs in.Validate and compares it against wantErr: "" for a nil
// error, or fmt's own (deterministically key-sorted) %%v rendering of a
// *model.ValidationError's Fields for anything else.
func check(name string, in interface{ Validate() error }, wantErr string) {
	err := in.Validate()
	switch {
	case wantErr == "" && err == nil:
		fmt.Printf("%%s: ok, Validate() = nil\n", name)
	case wantErr == "" && err != nil:
		fmt.Printf("%%s: Validate() = %%v, want nil\n", name, err)
		ok = false
	case wantErr != "" && err == nil:
		fmt.Printf("%%s: Validate() = nil, want an error\n", name)
		ok = false
	default:
		ve, isVE := err.(*model.ValidationError)
		if !isVE {
			fmt.Printf("%%s: error type = %%T, want *model.ValidationError\n", name, err)
			ok = false
			return
		}
		got := fmt.Sprintf("%%v", ve.Fields)
		if got != wantErr {
			fmt.Printf("%%s: Fields = %%s, want %%s\n", name, got, wantErr)
			ok = false
			return
		}
		fmt.Printf("%%s: ok, Fields = %%s\n", name, got)
	}
}

func decodeCreate(body string) *model.WidgetCreateInput {
	var in model.WidgetCreateInput
	if err := json.Unmarshal([]byte(body), &in); err != nil {
		panic(err)
	}
	return &in
}

func decodeUpdate(body string) *model.WidgetUpdateInput {
	var in model.WidgetUpdateInput
	if err := json.Unmarshal([]byte(body), &in); err != nil {
		panic(err)
	}
	return &in
}

func decodeGadgetCreate(body string) *model.GadgetCreateInput {
	var in model.GadgetCreateInput
	if err := json.Unmarshal([]byte(body), &in); err != nil {
		panic(err)
	}
	return &in
}

func decodeGadgetUpdate(body string) *model.GadgetUpdateInput {
	var in model.GadgetUpdateInput
	if err := json.Unmarshal([]byte(body), &in); err != nil {
		panic(err)
	}
	return &in
}

func main() {
	check("missing mandatory member",
		decodeCreate(` + "`" + `{"status":"published","code":"c"}` + "`" + `),
		"map[name:required]")

	check("missing mandatory member that is required and immutable",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft"}` + "`" + `),
		"map[code:required]")

	check("explicit null on a mandatory member",
		decodeCreate(` + "`" + `{"name":null,"status":"draft","code":"c"}` + "`" + `),
		"map[name:required]")

	check("explicit null on a mandatory enum member",
		decodeCreate(` + "`" + `{"name":"ok","status":null,"code":"c"}` + "`" + `),
		"map[status:required]")

	check("over-length string",
		decodeCreate(` + "`" + `{"name":"toolong","status":"draft","code":"c"}` + "`" + `),
		"map[name:must be at most 5 characters]")

	check("enum value outside the set",
		decodeCreate(` + "`" + `{"name":"ok","status":"bogus","code":"c"}` + "`" + `),
		"map[status:must be one of: draft, published]")

	check("explicit null on a non-nullable member",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","category":null}` + "`" + `),
		"map[category:must not be null]")

	check("over-length string on a member with a default",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","label":"toolong"}` + "`" + `),
		"map[label:must be at most 4 characters]")

	check("explicit null on a member with a default and a max",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","label":null}` + "`" + `),
		"map[label:must not be null]")

	check("enum value outside the set on a member with a default",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","mode":"bogus"}` + "`" + `),
		"map[mode:must be one of: auto, manual]")

	check("explicit null on a member with a default and an enum",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","mode":null}` + "`" + `),
		"map[mode:must not be null]")

	check("over-length string on an optional nullable member",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","note":"toolong"}` + "`" + `),
		"map[note:must be at most 3 characters]")

	check("explicit null on an optional nullable member",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","note":null}` + "`" + `),
		"")

	check("optional nullable member at its limit",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","note":"abc"}` + "`" + `),
		"")

	// A max counts characters, not bytes: varchar(n) limits characters
	// (internal/ddl), and "é" is one character in two bytes. Five é is at the
	// limit of 5 and must pass; six is over it and must not.
	check("multi-byte string at the limit",
		decodeCreate(` + "`" + `{"name":"ééééé","status":"draft","code":"c"}` + "`" + `),
		"")

	check("multi-byte string over the limit",
		decodeCreate(` + "`" + `{"name":"éééééé","status":"draft","code":"c"}` + "`" + `),
		"map[name:must be at most 5 characters]")

	check("fully valid input",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","label":"abcd","mode":"manual"}` + "`" + `),
		"")

	check("update: absence of a mandatory member is unchanged, not an error",
		decodeUpdate(` + "`" + `{}` + "`" + `),
		"")

	check("update: explicit null on a mandatory member is rejected",
		decodeUpdate(` + "`" + `{"name":null}` + "`" + `),
		"map[name:required]")

	check("update: explicit null on a mandatory enum member is rejected",
		decodeUpdate(` + "`" + `{"status":null}` + "`" + `),
		"map[status:required]")

	check("update: over-length string",
		decodeUpdate(` + "`" + `{"name":"toolong"}` + "`" + `),
		"map[name:must be at most 5 characters]")

	check("update: multi-byte string at the limit",
		decodeUpdate(` + "`" + `{"name":"ééééé"}` + "`" + `),
		"")

	check("update: enum value outside the set",
		decodeUpdate(` + "`" + `{"status":"bogus"}` + "`" + `),
		"map[status:must be one of: draft, published]")

	check("update: explicit null on a non-nullable member",
		decodeUpdate(` + "`" + `{"category":null}` + "`" + `),
		"map[category:must not be null]")

	check("update: explicit null on a non-nullable enum member",
		decodeUpdate(` + "`" + `{"mode":null}` + "`" + `),
		"map[mode:must not be null]")

	check("update: over-length string on a member with a default",
		decodeUpdate(` + "`" + `{"label":"toolong"}` + "`" + `),
		"map[label:must be at most 4 characters]")

	check("update: enum value outside the set on a member with a default",
		decodeUpdate(` + "`" + `{"mode":"bogus"}` + "`" + `),
		"map[mode:must be one of: auto, manual]")

	check("update: over-length string on an optional nullable member",
		decodeUpdate(` + "`" + `{"note":"toolong"}` + "`" + `),
		"map[note:must be at most 3 characters]")

	check("update: explicit null on an optional nullable member",
		decodeUpdate(` + "`" + `{"note":null}` + "`" + `),
		"")

	check("NUL in a mandatory string with a max",
		decodeCreate(` + "`" + `{"name":"a\u0000b","status":"draft","code":"c"}` + "`" + `),
		"map[name:must not contain a NUL character]")

	check("NUL in a string that is also over its max",
		decodeCreate(` + "`" + `{"name":"toolong\u0000","status":"draft","code":"c"}` + "`" + `),
		"map[name:must not contain a NUL character]")

	check("NUL in a mandatory string with no max",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c\u0000"}` + "`" + `),
		"map[code:must not contain a NUL character]")

	check("NUL in a string with a default",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","category":"a\u0000"}` + "`" + `),
		"map[category:must not contain a NUL character]")

	check("NUL in a string with a default and a max",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","label":"a\u0000"}` + "`" + `),
		"map[label:must not contain a NUL character]")

	check("NUL in an optional nullable string with a max",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","note":"a\u0000"}` + "`" + `),
		"map[note:must not contain a NUL character]")

	check("NUL in an optional text",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","body":"a\u0000b"}` + "`" + `),
		"map[body:must not contain a NUL character]")

	check("NUL at the very start of a text",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","body":"\u0000"}` + "`" + `),
		"map[body:must not contain a NUL character]")

	check("NUL in an enum value is reported as an enum error",
		decodeCreate(` + "`" + `{"name":"ok","status":"dra\u0000ft","code":"c"}` + "`" + `),
		"map[status:must be one of: draft, published]")

	check("NULs in two members are both reported",
		decodeCreate(` + "`" + `{"name":"a\u0000","status":"draft","code":"c","body":"b\u0000"}` + "`" + `),
		"map[body:must not contain a NUL character name:must not contain a NUL character]")

	check("an escaped backslash before u0000 is not a NUL in a text",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","body":"a\\u0000b"}` + "`" + `),
		"")

	check("json: NUL in a string value",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","meta":{"a":"x\u0000y"}}` + "`" + `),
		"map[meta:must not contain a NUL character]")

	check("json: NUL in an object key",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","meta":{"x\u0000y":1}}` + "`" + `),
		"map[meta:must not contain a NUL character]")

	check("json: NUL in a string nested in arrays and objects",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","meta":[{"a":["ok","\u0000"]}]}` + "`" + `),
		"map[meta:must not contain a NUL character]")

	check("json: NUL in a top-level string",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","meta":"\u0000"}` + "`" + `),
		"map[meta:must not contain a NUL character]")

	check("json: an escaped backslash before u0000 is not a NUL",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","meta":{"a":"x\\u0000y"}}` + "`" + `),
		"")

	check("json: other control escapes and plain values are fine",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","meta":{"a":"\u0001\n","b":[1,2.5,true,null]}}` + "`" + `),
		"")

	check("json: an explicit null is not a document",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","meta":null}` + "`" + `),
		"")

	check("update: NUL in a mandatory string with a max",
		decodeUpdate(` + "`" + `{"name":"a\u0000b"}` + "`" + `),
		"map[name:must not contain a NUL character]")

	check("update: NUL in a string with a default",
		decodeUpdate(` + "`" + `{"category":"a\u0000"}` + "`" + `),
		"map[category:must not contain a NUL character]")

	check("update: NUL in a string with a default and a max",
		decodeUpdate(` + "`" + `{"label":"a\u0000"}` + "`" + `),
		"map[label:must not contain a NUL character]")

	check("update: NUL in an optional nullable string with a max",
		decodeUpdate(` + "`" + `{"note":"a\u0000"}` + "`" + `),
		"map[note:must not contain a NUL character]")

	check("update: NUL in an optional text",
		decodeUpdate(` + "`" + `{"body":"a\u0000b"}` + "`" + `),
		"map[body:must not contain a NUL character]")

	check("update: NUL in an enum value is reported as an enum error",
		decodeUpdate(` + "`" + `{"status":"dra\u0000ft"}` + "`" + `),
		"map[status:must be one of: draft, published]")

	check("update: json NUL in a string value",
		decodeUpdate(` + "`" + `{"meta":{"a":"x\u0000y"}}` + "`" + `),
		"map[meta:must not contain a NUL character]")

	check("update: json NUL in an object key",
		decodeUpdate(` + "`" + `{"meta":{"x\u0000y":1}}` + "`" + `),
		"map[meta:must not contain a NUL character]")

	check("update: an escaped backslash before u0000 is not a NUL",
		decodeUpdate(` + "`" + `{"body":"a\\u0000b","meta":{"a":"x\\u0000y"}}` + "`" + `),
		"")

	check("update: a text without NUL is fine",
		decodeUpdate(` + "`" + `{"body":"fine"}` + "`" + `),
		"")

	check("json: an out-of-range number does not hide a later NUL",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","meta":{"a":1e400,"b":"\u0000"}}` + "`" + `),
		"map[meta:must not contain a NUL character]")

	check("json: a negative out-of-range number does not hide a later NUL key",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","meta":[-1e309,{"k\u0000":1}]}` + "`" + `),
		"map[meta:must not contain a NUL character]")

	check("json: an out-of-range number alone is fine",
		decodeCreate(` + "`" + `{"name":"ok","status":"draft","code":"c","meta":{"a":1e400}}` + "`" + `),
		"")

	check("update: json: an out-of-range number does not hide a later NUL",
		decodeUpdate(` + "`" + `{"meta":{"a":1e400,"b":"\u0000"}}` + "`" + `),
		"map[meta:must not contain a NUL character]")

	check("gadget: missing mandatory json",
		decodeGadgetCreate(` + "`" + `{}` + "`" + `),
		"map[doc:required]")

	check("gadget: explicit null on a mandatory json",
		decodeGadgetCreate(` + "`" + `{"doc":null}` + "`" + `),
		"map[doc:required]")

	check("gadget: mandatory json, NUL in a string value",
		decodeGadgetCreate(` + "`" + `{"doc":{"a":"x\u0000y"}}` + "`" + `),
		"map[doc:must not contain a NUL character]")

	check("gadget: mandatory json, NUL in an object key",
		decodeGadgetCreate(` + "`" + `{"doc":{"x\u0000y":1}}` + "`" + `),
		"map[doc:must not contain a NUL character]")

	check("gadget: mandatory json, NUL after an out-of-range number",
		decodeGadgetCreate(` + "`" + `{"doc":[1e400,"\u0000"]}` + "`" + `),
		"map[doc:must not contain a NUL character]")

	check("gadget: mandatory json, an escaped backslash before u0000 is not a NUL",
		decodeGadgetCreate(` + "`" + `{"doc":{"a":"x\\u0000y"}}` + "`" + `),
		"")

	check("gadget: json with a default, explicit null",
		decodeGadgetCreate(` + "`" + `{"doc":{},"extra":null}` + "`" + `),
		"map[extra:must not be null]")

	check("gadget: json with a default, NUL in a string value",
		decodeGadgetCreate(` + "`" + `{"doc":{},"extra":{"a":"\u0000"}}` + "`" + `),
		"map[extra:must not contain a NUL character]")

	check("gadget: json with a default, NUL in an object key",
		decodeGadgetCreate(` + "`" + `{"doc":{},"extra":{"\u0000":1}}` + "`" + `),
		"map[extra:must not contain a NUL character]")

	check("gadget: json with a default, NUL after an out-of-range number",
		decodeGadgetCreate(` + "`" + `{"doc":{},"extra":[-1e309,"\u0000"]}` + "`" + `),
		"map[extra:must not contain a NUL character]")

	check("gadget: json with a default, absent is fine",
		decodeGadgetCreate(` + "`" + `{"doc":{}}` + "`" + `),
		"")

	check("gadget: both json members carry a NUL",
		decodeGadgetCreate(` + "`" + `{"doc":"\u0000","extra":"\u0000"}` + "`" + `),
		"map[doc:must not contain a NUL character extra:must not contain a NUL character]")

	check("gadget update: absence is unchanged",
		decodeGadgetUpdate(` + "`" + `{}` + "`" + `),
		"")

	check("gadget update: explicit null on a mandatory json",
		decodeGadgetUpdate(` + "`" + `{"doc":null}` + "`" + `),
		"map[doc:required]")

	check("gadget update: explicit null on a json with a default",
		decodeGadgetUpdate(` + "`" + `{"extra":null}` + "`" + `),
		"map[extra:must not be null]")

	check("gadget update: mandatory json, NUL in a string value",
		decodeGadgetUpdate(` + "`" + `{"doc":{"a":"\u0000"}}` + "`" + `),
		"map[doc:must not contain a NUL character]")

	check("gadget update: json with a default, NUL in an object key",
		decodeGadgetUpdate(` + "`" + `{"extra":{"x\u0000":1}}` + "`" + `),
		"map[extra:must not contain a NUL character]")

	check("gadget update: json with a default, NUL after an out-of-range number",
		decodeGadgetUpdate(` + "`" + `{"extra":[1e400,"\u0000"]}` + "`" + `),
		"map[extra:must not contain a NUL character]")

	check("gadget update: valid documents",
		decodeGadgetUpdate(` + "`" + `{"doc":{"a":[1,"b"]},"extra":{}}` + "`" + `),
		"")

	if !ok {
		os.Exit(1)
	}
}
`

// TestGeneratedValidate_Runs compiles validateRunSchema's generated model
// package for real and executes harnessSrc against it -- CLAUDE.md's "never
// claim work is complete without running the verification and reading the
// output", applied to a template rather than a hand-written function. It
// reuses compile_test.go's writeTempModule and compileModule so that the
// generated package resolves against the same pgx and the same go.sum this
// repository already builds with, and stays offline the same way that test
// does.
//
// Every one of the five checks issue #28 asks for is here: a missing
// mandatory member, an over-length string, an enum value outside the
// declared set, an explicit null on a non-nullable member, and a fully
// valid input -- plus two more exercising UpdateInput's differing "missing"
// semantics (spec §6.5, §6.6), which CreateInput's own shape cannot reach.
func TestGeneratedValidate_Runs(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping: it shells out to `go run`")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("no go toolchain on PATH: %v", err)
	}

	out := runGeneratedHarness(t, validateRunSchema(t), harnessSrc)

	want := strings.Join([]string{
		"missing mandatory member: ok, Fields = map[name:required]",
		"missing mandatory member that is required and immutable: ok, Fields = map[code:required]",
		"explicit null on a mandatory member: ok, Fields = map[name:required]",
		"explicit null on a mandatory enum member: ok, Fields = map[status:required]",
		"over-length string: ok, Fields = map[name:must be at most 5 characters]",
		"enum value outside the set: ok, Fields = map[status:must be one of: draft, published]",
		"explicit null on a non-nullable member: ok, Fields = map[category:must not be null]",
		"over-length string on a member with a default: ok, Fields = map[label:must be at most 4 characters]",
		"explicit null on a member with a default and a max: ok, Fields = map[label:must not be null]",
		"enum value outside the set on a member with a default: ok, Fields = map[mode:must be one of: auto, manual]",
		"explicit null on a member with a default and an enum: ok, Fields = map[mode:must not be null]",
		"over-length string on an optional nullable member: ok, Fields = map[note:must be at most 3 characters]",
		"explicit null on an optional nullable member: ok, Validate() = nil",
		"optional nullable member at its limit: ok, Validate() = nil",
		"multi-byte string at the limit: ok, Validate() = nil",
		"multi-byte string over the limit: ok, Fields = map[name:must be at most 5 characters]",
		"fully valid input: ok, Validate() = nil",
		"update: absence of a mandatory member is unchanged, not an error: ok, Validate() = nil",
		"update: explicit null on a mandatory member is rejected: ok, Fields = map[name:required]",
		"update: explicit null on a mandatory enum member is rejected: ok, Fields = map[status:required]",
		"update: over-length string: ok, Fields = map[name:must be at most 5 characters]",
		"update: multi-byte string at the limit: ok, Validate() = nil",
		"update: enum value outside the set: ok, Fields = map[status:must be one of: draft, published]",
		"update: explicit null on a non-nullable member: ok, Fields = map[category:must not be null]",
		"update: explicit null on a non-nullable enum member: ok, Fields = map[mode:must not be null]",
		"update: over-length string on a member with a default: ok, Fields = map[label:must be at most 4 characters]",
		"update: enum value outside the set on a member with a default: ok, Fields = map[mode:must be one of: auto, manual]",
		"update: over-length string on an optional nullable member: ok, Fields = map[note:must be at most 3 characters]",
		"update: explicit null on an optional nullable member: ok, Validate() = nil",
		"NUL in a mandatory string with a max: ok, Fields = map[name:must not contain a NUL character]",
		"NUL in a string that is also over its max: ok, Fields = map[name:must not contain a NUL character]",
		"NUL in a mandatory string with no max: ok, Fields = map[code:must not contain a NUL character]",
		"NUL in a string with a default: ok, Fields = map[category:must not contain a NUL character]",
		"NUL in a string with a default and a max: ok, Fields = map[label:must not contain a NUL character]",
		"NUL in an optional nullable string with a max: ok, Fields = map[note:must not contain a NUL character]",
		"NUL in an optional text: ok, Fields = map[body:must not contain a NUL character]",
		"NUL at the very start of a text: ok, Fields = map[body:must not contain a NUL character]",
		"NUL in an enum value is reported as an enum error: ok, Fields = map[status:must be one of: draft, published]",
		"NULs in two members are both reported: ok, Fields = map[body:must not contain a NUL character name:must not contain a NUL character]",
		"an escaped backslash before u0000 is not a NUL in a text: ok, Validate() = nil",
		"json: NUL in a string value: ok, Fields = map[meta:must not contain a NUL character]",
		"json: NUL in an object key: ok, Fields = map[meta:must not contain a NUL character]",
		"json: NUL in a string nested in arrays and objects: ok, Fields = map[meta:must not contain a NUL character]",
		"json: NUL in a top-level string: ok, Fields = map[meta:must not contain a NUL character]",
		"json: an escaped backslash before u0000 is not a NUL: ok, Validate() = nil",
		"json: other control escapes and plain values are fine: ok, Validate() = nil",
		"json: an explicit null is not a document: ok, Validate() = nil",
		"update: NUL in a mandatory string with a max: ok, Fields = map[name:must not contain a NUL character]",
		"update: NUL in a string with a default: ok, Fields = map[category:must not contain a NUL character]",
		"update: NUL in a string with a default and a max: ok, Fields = map[label:must not contain a NUL character]",
		"update: NUL in an optional nullable string with a max: ok, Fields = map[note:must not contain a NUL character]",
		"update: NUL in an optional text: ok, Fields = map[body:must not contain a NUL character]",
		"update: NUL in an enum value is reported as an enum error: ok, Fields = map[status:must be one of: draft, published]",
		"update: json NUL in a string value: ok, Fields = map[meta:must not contain a NUL character]",
		"update: json NUL in an object key: ok, Fields = map[meta:must not contain a NUL character]",
		"update: an escaped backslash before u0000 is not a NUL: ok, Validate() = nil",
		"update: a text without NUL is fine: ok, Validate() = nil",
		"json: an out-of-range number does not hide a later NUL: ok, Fields = map[meta:must not contain a NUL character]",
		"json: a negative out-of-range number does not hide a later NUL key: ok, Fields = map[meta:must not contain a NUL character]",
		"json: an out-of-range number alone is fine: ok, Validate() = nil",
		"update: json: an out-of-range number does not hide a later NUL: ok, Fields = map[meta:must not contain a NUL character]",
		"gadget: missing mandatory json: ok, Fields = map[doc:required]",
		"gadget: explicit null on a mandatory json: ok, Fields = map[doc:required]",
		"gadget: mandatory json, NUL in a string value: ok, Fields = map[doc:must not contain a NUL character]",
		"gadget: mandatory json, NUL in an object key: ok, Fields = map[doc:must not contain a NUL character]",
		"gadget: mandatory json, NUL after an out-of-range number: ok, Fields = map[doc:must not contain a NUL character]",
		"gadget: mandatory json, an escaped backslash before u0000 is not a NUL: ok, Validate() = nil",
		"gadget: json with a default, explicit null: ok, Fields = map[extra:must not be null]",
		"gadget: json with a default, NUL in a string value: ok, Fields = map[extra:must not contain a NUL character]",
		"gadget: json with a default, NUL in an object key: ok, Fields = map[extra:must not contain a NUL character]",
		"gadget: json with a default, NUL after an out-of-range number: ok, Fields = map[extra:must not contain a NUL character]",
		"gadget: json with a default, absent is fine: ok, Validate() = nil",
		"gadget: both json members carry a NUL: ok, Fields = map[doc:must not contain a NUL character extra:must not contain a NUL character]",
		"gadget update: absence is unchanged: ok, Validate() = nil",
		"gadget update: explicit null on a mandatory json: ok, Fields = map[doc:required]",
		"gadget update: explicit null on a json with a default: ok, Fields = map[extra:must not be null]",
		"gadget update: mandatory json, NUL in a string value: ok, Fields = map[doc:must not contain a NUL character]",
		"gadget update: json with a default, NUL in an object key: ok, Fields = map[extra:must not contain a NUL character]",
		"gadget update: json with a default, NUL after an out-of-range number: ok, Fields = map[extra:must not contain a NUL character]",
		"gadget update: valid documents: ok, Validate() = nil",
		"",
	}, "\n")
	if string(out) != want {
		t.Errorf("harness transcript =\n%s\nwant:\n%s", out, want)
	}
}

// runGeneratedHarness generates schema's code into a temp module and runs
// harness (a main package whose one %[1]s verb is the generated model
// package's import path) against it with `go run`, returning what it
// printed. A non-zero exit fails the test with that output.
//
// It reuses compile_test.go's writeTempModule and compileModule so that the
// generated package resolves against the same pgx and the same go.sum this
// repository already builds with, and stays offline the same way that test
// does. args are passed to the harness verbatim.
func runGeneratedHarness(t *testing.T, schema *ir.Schema, harness string, args ...string) []byte {
	t.Helper()

	dir := t.TempDir()
	writeTempModule(t, dir)

	const sub = "validaterun"
	files, err := Generate(schema, compileModule+"/"+sub)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for p, src := range files {
		dst := filepath.Join(dir, sub, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, src, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	modelImport := compileModule + "/" + sub + "/" + genRoot + "/" + packageModel
	harnessDir := filepath.Join(dir, sub, "cmd", "harness")
	if err := os.MkdirAll(harnessDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(harnessDir, "main.go"), []byte(fmt.Sprintf(harness, modelImport)), 0o644); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("go", append([]string{"run", "./" + sub + "/cmd/harness"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	t.Logf("harness transcript:\n%s", out)
	if err != nil {
		t.Fatalf("the generated validator failed one or more checks: %v\n%s", err, out)
	}
	return out
}

// TestJSONBHelperFor pins when model/validate.go declares jsonbRefusal and
// what it imports (issue #83): exactly when some entity has a json member that
// Validate checks, because an unexported function nothing calls is a
// staticcheck finding in the project that receives it, and because its imports
// are the file's whole import set. The helper's literals are the contract, so
// the whole struct is compared.
func TestJSONBHelperFor(t *testing.T) {
	id := &ir.Field{Name: at("id"), GoName: "ID", Column: "id", Type: ir.FieldTypeUUID, PK: true}
	doc := func(mod func(*ir.Field)) *ir.Field {
		f := &ir.Field{Name: at("doc"), GoName: "Doc", Column: "doc", Type: ir.FieldTypeJSON, Nullable: true}
		if mod != nil {
			mod(f)
		}
		return f
	}
	text := &ir.Field{Name: at("body"), GoName: "Body", Column: "body", Type: ir.FieldTypeText, Nullable: true}
	entity := func(name string, f *ir.Field, kinds ...ir.EndpointKind) *ir.Entity {
		e := &ir.Entity{Name: name, GoName: strings.ToUpper(name[:1]) + name[1:], Fields: []*ir.Field{id, f}}
		for _, k := range kinds {
			e.Endpoints = append(e.Endpoints, ir.Endpoint{Kind: k})
		}
		return e
	}

	want := &jsonbHelper{
		NUL:              "must not contain a NUL character",
		InvalidJSON:      "must be valid JSON",
		InvalidUTF8:      "must be valid UTF-8",
		Surrogate:        "must not contain an unpaired UTF-16 surrogate escape",
		Number:           "must not contain a number outside the supported range",
		MaxIntegerDigits: 131072,
		MaxScale:         16383,
		MaxExponent:      1073741823,
	}
	cases := []struct {
		name string
		s    *ir.Schema
		want *jsonbHelper
	}{
		{"no entity", &ir.Schema{}, nil},
		{"a text member only", &ir.Schema{Entities: []*ir.Entity{entity("a", text, ir.EndpointCreate)}}, nil},
		{"a json on an entity with neither create nor update", &ir.Schema{Entities: []*ir.Entity{entity("a", doc(nil), ir.EndpointList)}}, nil},
		{"a readonly json, which a hook can set and the store validates after it", &ir.Schema{Entities: []*ir.Entity{
			entity("a", doc(func(f *ir.Field) { f.ReadOnly = true }), ir.EndpointCreate, ir.EndpointUpdate)}}, want},
		{"a json on create", &ir.Schema{Entities: []*ir.Entity{entity("a", doc(nil), ir.EndpointCreate)}}, want},
		{"a json on update only", &ir.Schema{Entities: []*ir.Entity{entity("a", doc(nil), ir.EndpointUpdate)}}, want},
		{"a json on the second entity only", &ir.Schema{Entities: []*ir.Entity{
			entity("a", text, ir.EndpointCreate), entity("b", doc(nil), ir.EndpointCreate)}}, want},
		{"an immutable json on update only: absent from UpdateInput", &ir.Schema{Entities: []*ir.Entity{
			entity("a", doc(func(f *ir.Field) { f.Immutable = true }), ir.EndpointUpdate)}}, nil},
		{"an immutable json on create: still on CreateInput", &ir.Schema{Entities: []*ir.Entity{
			entity("a", doc(func(f *ir.Field) { f.Immutable = true }), ir.EndpointCreate)}}, want},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := jsonbHelperFor(c.s)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("jsonbHelperFor = %#v, want %#v", got, c.want)
			}
			// internal/validate restates this condition to know when the three
			// jsonb helpers are declared (its conditional fixed identifiers);
			// the two must agree on every case, in both directions.
			wantFixed := []string(nil)
			if c.want != nil {
				wantFixed = []string{"jsonbNumberFits", "jsonbRefusal", "jsonbUnit"}
			}
			if gotFixed := validate.ConditionalFixedIdents(packageModel, c.s); !reflect.DeepEqual(gotFixed, wantFixed) {
				t.Errorf("validate.ConditionalFixedIdents(model) = %q, want %q: the validator and the generator disagree on when the jsonb helpers are declared", gotFixed, wantFixed)
			}
			wantImports := []string(nil)
			if c.want != nil {
				wantImports = []string{"encoding/json", "strconv", "strings", "unicode/utf8"}
			}
			if gotImports := got.imports(); !reflect.DeepEqual(gotImports, wantImports) {
				t.Errorf("imports = %q, want %q", gotImports, wantImports)
			}
		})
	}
}
