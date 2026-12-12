package gen

import (
	"reflect"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// TestPlan_Full pins the whole plan for the full fixture: every path, the
// package each file declares, the template that renders it and -- the part
// that matters most -- the exact import set.
//
// The import set is compared whole because it is authoritative. The
// formatter runs with FormatOnly and will not correct it (spec §5.2), so a
// wrong set here is a generated file that does not compile, and the only
// thing standing between the two is this assertion and spec §8's compile
// tier.
func TestPlan_Full(t *testing.T) {
	files, err := plan(loadFixture(t, "full"), testModulePath)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}

	hooksImports := []string{
		"context",
		modelImportPath(testModulePath),
		pgxImport,
		pgtypeImport,
	}
	want := []OutputFile{
		{
			Path:     "internal/gen/model/optional.go",
			Package:  "model",
			Imports:  []string{"encoding/json"},
			Template: "model/optional.go",
		},
		{
			// Declares jsonbRefusal, because article has a json member.
			Path:     "internal/gen/model/validate.go",
			Package:  "model",
			Imports:  []string{"encoding/json", "strconv", "strings", "unicode/utf8"},
			Template: "model/validate.go",
		},
		{
			Path:     "internal/gen/model/article.go",
			Package:  "model",
			Imports:  []string{"encoding/json", "github.com/jackc/pgx/v5/pgtype", "strings", "time", "unicode/utf8"},
			Template: "model/entity.go",
		},
		{
			Path:     "internal/gen/model/user.go",
			Package:  "model",
			Imports:  []string{"github.com/jackc/pgx/v5/pgtype", "strings"},
			Template: "model/entity.go",
		},
		{
			Path:     "internal/gen/hooks/error.go",
			Package:  "hooks",
			Imports:  []string{"fmt", "net/http"},
			Template: "hooks/error.go",
		},
		{
			Path:     "internal/gen/hooks/article.go",
			Package:  "hooks",
			Imports:  hooksImports,
			Template: "hooks/entity.go",
		},
		{
			Path:     "internal/gen/hooks/user.go",
			Package:  "hooks",
			Imports:  hooksImports,
			Template: "hooks/entity.go",
		},
		{
			// One file for every listing entity's cursor codec, so its
			// import set is the union of what their sort keys need:
			// article sorts on a timestamp and a uuid, user on a uuid
			// (spec §7.4). TestPlan_StoreCursorFile is what pins the
			// per-fixture variation of that set.
			Path:    "internal/gen/store/cursor.go",
			Package: "store",
			Imports: []string{
				"bytes",
				"encoding/base64",
				"encoding/json",
				"errors",
				modelImportPath(testModulePath),
				"fmt",
				pgtypeImport,
				"io",
				"strings",
				"time",
			},
			Template: "store/cursor.go",
		},
	}
	// The rest of the store package, at its final paths: no template is a stub
	// any more. A file's import set is its concern's to state
	// (wantStoreImports), so a template that changes edits that concern's test
	// file and not this one.
	for _, sf := range []struct{ file, template string }{
		{"store.go", "store/store.go"},
		{"sql.go", "store/sql.go"},
		{"write.go", "store/write.go"},
		{"list.go", "store/list.go"},
		{"uuid.go", "store/uuid.go"},
		{"article_store.go", "store/entity_store.go"},
		{"article_list.go", "store/entity_list.go"},
		{"article_create.go", "store/entity_create.go"},
		{"article_update.go", "store/entity_update.go"},
		{"article_delete.go", "store/entity_delete.go"},
		{"user_store.go", "store/entity_store.go"},
		{"user_list.go", "store/entity_list.go"},
		{"user_create.go", "store/entity_create.go"},
		{"user_update.go", "store/entity_update.go"},
		{"user_delete.go", "store/entity_delete.go"},
	} {
		path := "internal/gen/store/" + sf.file
		want = append(want, OutputFile{
			Path:     path,
			Package:  "store",
			Imports:  wantStoreImports(t, path, testModulePath),
			Template: sf.template,
		})
	}

	// The httpapi package, last: stubs at their final paths, like the store's.
	// A file's import set is its concern's to state (wantHTTPAPIImports).
	for _, hf := range []struct{ file, template string }{
		{"router.go", "httpapi/router.go"},
		{"errors.go", "httpapi/errors.go"},
		{"respond.go", "httpapi/respond.go"},
		{"requestid.go", "httpapi/requestid.go"},
		{"query.go", "httpapi/query.go"},
		{"values.go", "httpapi/values.go"},
		{"body.go", "httpapi/body.go"},
		{"ifmatch.go", "httpapi/ifmatch.go"},
		{"article_list.go", "httpapi/entity_list.go"},
		{"article_get.go", "httpapi/entity_get.go"},
		{"article_create.go", "httpapi/entity_create.go"},
		{"article_update.go", "httpapi/entity_update.go"},
		{"article_delete.go", "httpapi/entity_delete.go"},
		{"user_list.go", "httpapi/entity_list.go"},
		{"user_get.go", "httpapi/entity_get.go"},
		{"user_create.go", "httpapi/entity_create.go"},
		{"user_update.go", "httpapi/entity_update.go"},
		{"user_delete.go", "httpapi/entity_delete.go"},
	} {
		path := "internal/gen/httpapi/" + hf.file
		want = append(want, OutputFile{
			Path:     path,
			Package:  "httpapi",
			Imports:  wantHTTPAPIImports(t, loadFixture(t, "full"), path, testModulePath),
			Template: hf.template,
		})
	}

	if len(files) != len(want) {
		t.Fatalf("plan returned %d files, want %d (%v): %v", len(files), len(want), want, files)
	}
	for i, got := range files {
		w := want[i]
		if got.Path != w.Path {
			t.Errorf("file %d: Path = %q, want %q", i, got.Path, w.Path)
		}
		if got.Package != w.Package {
			t.Errorf("file %d (%s): Package = %q, want %q", i, w.Path, got.Package, w.Package)
		}
		if got.Template != w.Template {
			t.Errorf("file %d (%s): Template = %q, want %q", i, w.Path, got.Template, w.Template)
		}
		if !reflect.DeepEqual(got.Imports, w.Imports) {
			t.Errorf("file %d (%s): Imports = %v, want %v", i, w.Path, got.Imports, w.Imports)
		}
	}
}

// TestPlan_OrderFollowsTheSortedEntities pins that the plan's order is the
// schema's entity order, which ir.Schema.Freeze guarantees is sorted by
// name. Generate returns a map, so this order does not reach the output on
// its own -- but the plan is what a later step iterates to write files, and
// an unstable plan makes unstable diagnostics (spec §5.3).
func TestPlan_OrderFollowsTheSortedEntities(t *testing.T) {
	files, err := plan(loadFixture(t, "full"), testModulePath)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}

	got := make([]string, len(files))
	for i, f := range files {
		got[i] = f.Path
	}
	want := []string{
		"internal/gen/model/optional.go",
		"internal/gen/model/validate.go",
		"internal/gen/model/article.go",
		"internal/gen/model/user.go",
		"internal/gen/hooks/error.go",
		"internal/gen/hooks/article.go",
		"internal/gen/hooks/user.go",
		"internal/gen/store/cursor.go",
		"internal/gen/store/store.go",
		"internal/gen/store/sql.go",
		"internal/gen/store/write.go",
		"internal/gen/store/list.go",
		"internal/gen/store/uuid.go",
		"internal/gen/store/article_store.go",
		"internal/gen/store/article_list.go",
		"internal/gen/store/article_create.go",
		"internal/gen/store/article_update.go",
		"internal/gen/store/article_delete.go",
		"internal/gen/store/user_store.go",
		"internal/gen/store/user_list.go",
		"internal/gen/store/user_create.go",
		"internal/gen/store/user_update.go",
		"internal/gen/store/user_delete.go",
		"internal/gen/httpapi/router.go",
		"internal/gen/httpapi/errors.go",
		"internal/gen/httpapi/respond.go",
		"internal/gen/httpapi/requestid.go",
		"internal/gen/httpapi/query.go",
		"internal/gen/httpapi/values.go",
		"internal/gen/httpapi/body.go",
		"internal/gen/httpapi/ifmatch.go",
		"internal/gen/httpapi/article_list.go",
		"internal/gen/httpapi/article_get.go",
		"internal/gen/httpapi/article_create.go",
		"internal/gen/httpapi/article_update.go",
		"internal/gen/httpapi/article_delete.go",
		"internal/gen/httpapi/user_list.go",
		"internal/gen/httpapi/user_get.go",
		"internal/gen/httpapi/user_create.go",
		"internal/gen/httpapi/user_update.go",
		"internal/gen/httpapi/user_delete.go",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("plan order = %v, want %v", got, want)
	}
}

// TestPlan_NilSchema pins the error text for a nil schema reaching plan
// directly. Generate rejects nil before it gets here, so this is the
// belt-and-braces half: an error string is part of the contract (CLAUDE.md).
func TestPlan_NilSchema(t *testing.T) {
	files, err := plan(nil, testModulePath)
	if files != nil {
		t.Errorf("plan(nil, testModulePath) returned %d files, want none", len(files))
	}
	if err == nil {
		t.Fatal("plan(nil, testModulePath) returned a nil error, want one")
	}
	const want = "gen: plan called on a nil schema"
	if err.Error() != want {
		t.Errorf("plan(nil, testModulePath) error = %q, want %q", err.Error(), want)
	}
}

// TestImportsForFieldType covers every FieldType spec §3.2 defines, on both
// sides of the needs-an-import line, so that adding a type to internal/ir
// without deciding its import fails here.
func TestImportsForFieldType(t *testing.T) {
	cases := []struct {
		t    ir.FieldType
		want []string
	}{
		{ir.FieldTypeUUID, []string{"github.com/jackc/pgx/v5/pgtype"}},
		{ir.FieldTypeString, nil},
		{ir.FieldTypeText, nil},
		{ir.FieldTypeInt, nil},
		{ir.FieldTypeBigint, nil},
		{ir.FieldTypeFloat, nil},
		{ir.FieldTypeDecimal, []string{"github.com/jackc/pgx/v5/pgtype"}},
		{ir.FieldTypeBool, nil},
		{ir.FieldTypeTimestamp, []string{"time"}},
		{ir.FieldTypeDate, []string{"time"}},
		{ir.FieldTypeJSON, []string{"encoding/json"}},
		{ir.FieldTypeEnum, nil},
	}

	for _, c := range cases {
		t.Run(c.t.String(), func(t *testing.T) {
			got, err := importsForFieldType(c.t)
			if err != nil {
				t.Fatalf("importsForFieldType(%s): %v", c.t, err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("importsForFieldType(%s) = %v, want %v", c.t, got, c.want)
			}
		})
	}

	if len(cases) != int(ir.FieldTypeEnum)+1 {
		t.Errorf("this test covers %d FieldTypes but the enumeration has %d: a type was added to "+
			"internal/ir without an import rule", len(cases), int(ir.FieldTypeEnum)+1)
	}
}

// TestImportsForFieldType_Unknown pins that an out-of-range FieldType is an
// error and not an empty set.
//
// An empty set is what a CORRECT answer looks like for seven of the twelve
// types, so returning it for an unknown one would be a plausible-looking
// wrong answer -- a file silently missing an import, reported by the Go
// compiler at best and by a user at worst.
func TestImportsForFieldType_Unknown(t *testing.T) {
	got, err := importsForFieldType(ir.FieldType(99))
	if got != nil {
		t.Errorf("importsForFieldType(FieldType(99)) = %v, want no paths", got)
	}
	if err == nil {
		t.Fatal("importsForFieldType(FieldType(99)) returned a nil error, want one")
	}
	const want = "no import rule for FieldType(99)"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

// TestModelImports_NoImports pins that an entity needing nothing gets a nil
// import set, not an empty non-nil one -- importBlock renders nothing at all
// for it, and an "import ()" in a generated file is not something a user
// should ever be handed.
func TestModelImports_NoImports(t *testing.T) {
	e := &ir.Entity{
		Name:   "note",
		GoName: "Note",
		Table:  "notes",
		Fields: []*ir.Field{
			{Name: at("id"), GoName: "ID", Column: "id", Type: ir.FieldTypeBigint, PK: true},
			{Name: at("body"), GoName: "Body", Column: "body", Type: ir.FieldTypeText},
		},
	}

	got, err := modelImports(e)
	if err != nil {
		t.Fatalf("modelImports: %v", err)
	}
	if got != nil {
		t.Errorf("modelImports = %v, want nil", got)
	}
}

// TestModelImports_Deduplicates pins that two fields wanting the same
// package produce one import, and that the result is sorted -- it is derived
// from a map, whose iteration order Go randomises per process (spec §5.3).
func TestModelImports_Deduplicates(t *testing.T) {
	e := &ir.Entity{
		Name:   "thing",
		GoName: "Thing",
		Table:  "things",
		Fields: []*ir.Field{
			{Name: at("updated_at"), GoName: "UpdatedAt", Column: "updated_at", Type: ir.FieldTypeTimestamp},
			{Name: at("id"), GoName: "ID", Column: "id", Type: ir.FieldTypeUUID, PK: true},
			{Name: at("created_at"), GoName: "CreatedAt", Column: "created_at", Type: ir.FieldTypeTimestamp},
		},
	}

	got, err := modelImports(e)
	if err != nil {
		t.Fatalf("modelImports: %v", err)
	}
	want := []string{"github.com/jackc/pgx/v5/pgtype", "time"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("modelImports = %v, want %v", got, want)
	}
}

// TestModelImports_UnknownFieldTypeNamesTheField pins that an unknown type
// is reported with the entity and field it came from, not as a bare
// complaint about an integer.
func TestModelImports_UnknownFieldTypeNamesTheField(t *testing.T) {
	e := &ir.Entity{
		Name:   "thing",
		GoName: "Thing",
		Table:  "things",
		Fields: []*ir.Field{
			{Name: at("weird"), GoName: "Weird", Column: "weird", Type: ir.FieldType(99)},
		},
	}

	got, err := modelImports(e)
	if got != nil {
		t.Errorf("modelImports = %v, want nil", got)
	}
	if err == nil {
		t.Fatal("modelImports returned a nil error for an unknown field type, want one")
	}
	const want = `gen: entity "thing", field "weird": no import rule for FieldType(99)`
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

// TestModelImports_UTF8OnlyWhenAMaxIsChecked pins the one conditional import
// of the model package: unicode/utf8 is in a file's import set exactly when
// one of that file's Validate methods emits utf8.RuneCountInString, and not
// otherwise. The set is authoritative (spec §5.2, §13: goimports runs in
// FormatOnly), so a surplus entry is "imported and not used" and a missing one
// is "undefined: utf8" -- both a generated file that does not compile.
//
// The cases are the four ways the answer differs: a max on a member that
// create/update validates; a max that no validated member carries (the field
// is readonly, so its member is hidden and never checked); a max on an entity
// that has neither create nor update, so there is no Validate at all; and no
// max anywhere. Since issue #67 every validated string also imports strings
// (its NUL check), so the expected sets say so; the "strings" and "bytes"
// conditions have a test of their own, TestModelImports_NULCheckImports.
func TestModelImports_UTF8OnlyWhenAMaxIsChecked(t *testing.T) {
	max := 5
	str := func(name, goName string, mod func(*ir.Field)) *ir.Field {
		f := &ir.Field{Name: at(name), GoName: goName, Column: name, Type: ir.FieldTypeString, Max: &max}
		if mod != nil {
			mod(f)
		}
		return f
	}
	id := &ir.Field{Name: at("id"), GoName: "ID", Column: "id", Type: ir.FieldTypeUUID, PK: true}

	cases := []struct {
		name string
		e    *ir.Entity
		want []string
	}{
		{
			name: "a max on a validated member of create",
			e: &ir.Entity{Name: "w", GoName: "W", Fields: []*ir.Field{id, str("title", "Title", nil)},
				Endpoints: []ir.Endpoint{{Kind: ir.EndpointCreate}}},
			want: []string{"github.com/jackc/pgx/v5/pgtype", "strings", "unicode/utf8"},
		},
		{
			name: "a max on a validated member of update only",
			e: &ir.Entity{Name: "w", GoName: "W", Fields: []*ir.Field{id, str("title", "Title", nil)},
				Endpoints: []ir.Endpoint{{Kind: ir.EndpointUpdate}}},
			want: []string{"github.com/jackc/pgx/v5/pgtype", "strings", "unicode/utf8"},
		},
		{
			name: "a max on a readonly member: its input member is hidden, but a hook can set it and the store validates after the hook",
			e: &ir.Entity{Name: "w", GoName: "W", Fields: []*ir.Field{id, str("title", "Title", func(f *ir.Field) { f.ReadOnly = true })},
				Endpoints: []ir.Endpoint{{Kind: ir.EndpointCreate}, {Kind: ir.EndpointUpdate}}},
			want: []string{"github.com/jackc/pgx/v5/pgtype", "strings", "unicode/utf8"},
		},
		{
			name: "a max on an entity with neither create nor update, so no Validate",
			e: &ir.Entity{Name: "w", GoName: "W", Fields: []*ir.Field{id, str("title", "Title", nil)},
				Endpoints: []ir.Endpoint{{Kind: ir.EndpointList}}},
			want: []string{"github.com/jackc/pgx/v5/pgtype"},
		},
		{
			name: "no max anywhere: the string is still checked for a NUL (strings), but never measured (no utf8)",
			e: &ir.Entity{Name: "w", GoName: "W", Fields: []*ir.Field{id, str("title", "Title", func(f *ir.Field) { f.Max = nil })},
				Endpoints: []ir.Endpoint{{Kind: ir.EndpointCreate}, {Kind: ir.EndpointUpdate}}},
			want: []string{"github.com/jackc/pgx/v5/pgtype", "strings"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := modelImports(c.e)
			if err != nil {
				t.Fatalf("modelImports: %v", err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("modelImports = %q, want %q", got, c.want)
			}
		})
	}
}

// TestModelImports_NULCheckImports pins the import issue #67's NUL check
// adds to the model package, exactly when the rendered file uses it: strings,
// for strings.Contains on a string or text member -- and only for those. A
// json member's check is a call to jsonbRefusal, declared in model/validate.go
// with its own imports (issue #83), so it adds nothing to the entity file.
//
// The set is authoritative (spec §5.2, §13: goimports runs in FormatOnly), so
// a surplus entry is "imported and not used" and a missing one is
// "undefined: strings": a generated file that does not compile. The cases
// are the ways the answer differs, in both directions: a type that is never
// NUL-checked (int, enum, uuid) must add nothing; a member on an entity with
// no create or update is never validated and must add nothing; a hidden
// (readonly) member is validated like any other, because a hook can set it and
// the store validates again after the hook (spec §6.5, §13); and a json member
// adds nothing but the encoding/json its own Go type already needs.
func TestModelImports_NULCheckImports(t *testing.T) {
	id := &ir.Field{Name: at("id"), GoName: "ID", Column: "id", Type: ir.FieldTypeUUID, PK: true}
	field := func(typ ir.FieldType, mod func(*ir.Field)) *ir.Field {
		f := &ir.Field{Name: at("x"), GoName: "X", Column: "x", Type: typ}
		if typ == ir.FieldTypeEnum {
			f.EnumGoType = "WX"
			f.EnumValues = []ir.EnumValue{{Name: at("a"), GoName: "A"}}
		}
		if mod != nil {
			mod(f)
		}
		return f
	}
	readonly := func(f *ir.Field) { f.ReadOnly = true }
	entity := func(f *ir.Field, kinds ...ir.EndpointKind) *ir.Entity {
		e := &ir.Entity{Name: "w", GoName: "W", Fields: []*ir.Field{id, f}}
		for _, k := range kinds {
			e.Endpoints = append(e.Endpoints, ir.Endpoint{Kind: k})
		}
		return e
	}
	const pgtype = "github.com/jackc/pgx/v5/pgtype"

	cases := []struct {
		name string
		e    *ir.Entity
		want []string
	}{
		{"a string on create", entity(field(ir.FieldTypeString, nil), ir.EndpointCreate),
			[]string{pgtype, "strings"}},
		{"a text on update only", entity(field(ir.FieldTypeText, nil), ir.EndpointUpdate),
			[]string{pgtype, "strings"}},
		{"a readonly text: a hook can set it and the store validates after the hook", entity(field(ir.FieldTypeText, readonly), ir.EndpointCreate, ir.EndpointUpdate),
			[]string{pgtype, "strings"}},
		{"a text on an entity with neither create nor update", entity(field(ir.FieldTypeText, nil), ir.EndpointList, ir.EndpointGet),
			[]string{pgtype}},
		{"an int, which has no NUL to carry", entity(field(ir.FieldTypeInt, nil), ir.EndpointCreate, ir.EndpointUpdate),
			[]string{pgtype}},
		{"an enum, whose values exclude a NUL at parse time", entity(field(ir.FieldTypeEnum, nil), ir.EndpointCreate, ir.EndpointUpdate),
			[]string{pgtype}},
		{"a json on create", entity(field(ir.FieldTypeJSON, nil), ir.EndpointCreate),
			[]string{"encoding/json", pgtype}},
		{"a json on update only", entity(field(ir.FieldTypeJSON, nil), ir.EndpointUpdate),
			[]string{"encoding/json", pgtype}},
		{"a required json on create: the Mandatory branch carries the check", entity(field(ir.FieldTypeJSON, func(f *ir.Field) { f.Nullable = false }), ir.EndpointCreate),
			[]string{"encoding/json", pgtype}},
		{"a required json with a default on update: the NullCheck branch carries the check", entity(field(ir.FieldTypeJSON, func(f *ir.Field) {
			f.Nullable = false
			f.Default = &ir.DefaultValue{Kind: ir.DefaultLiteral, Literal: "{}"}
		}), ir.EndpointUpdate),
			[]string{"encoding/json", pgtype}},
		{"a readonly json: its type needs encoding/json, and its validation needs nothing more", entity(field(ir.FieldTypeJSON, readonly), ir.EndpointCreate, ir.EndpointUpdate),
			[]string{"encoding/json", pgtype}},
		{"a json on an entity with neither create nor update", entity(field(ir.FieldTypeJSON, nil), ir.EndpointList),
			[]string{"encoding/json", pgtype}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := modelImports(c.e)
			if err != nil {
				t.Fatalf("modelImports: %v", err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("modelImports = %q, want %q", got, c.want)
			}
		})
	}
}
