package validate

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/source"
)

// storeEntity is an entity written as name, with Go name goName, the endpoints
// given and a sort over one key of each type in keyTypes, its name span on the
// given line at column 3. Built by hand: a lower-case Go name cannot come out
// of internal/parse (TestGoNameShape_HoldsForEveryIdentifier, internal/gen),
// which is exactly why a guard over it has to be shown refusing on an IR the
// parser cannot reach.
func storeEntity(name, goName string, line int, keyTypes []ir.FieldType, kinds ...ir.EndpointKind) *ir.Entity {
	e := &ir.Entity{
		Name: name, GoName: goName,
		NameSpan: source.Span{
			Start: source.Pos{Line: line, Column: 3},
			End:   source.Pos{Line: line, Column: 3 + len(name)},
		},
	}
	for _, k := range kinds {
		e.Endpoints = append(e.Endpoints, ir.Endpoint{Kind: k})
	}
	for _, ft := range keyTypes {
		e.Sort.Keys = append(e.Sort.Keys, ir.SortKey{Field: &ir.Field{Type: ft}})
	}
	return e
}

// TestStoreFixedNames_FollowTheEndpoints pins the "Only when" column of the
// store row: which fixed identifiers and files exist for which endpoint sets
// and sort key types, in the validator's words. internal/gen's
// TestStoreFixedNames_EqualWhatTheTemplatesRender holds the same conditions to
// the generator's output; this is what each condition says, exactly, so a
// condition that drifted to a neighbour's (sql.go for `get`, uuid.go for
// `update`) fails by name.
func TestStoreFixedNames_FollowTheEndpoints(t *testing.T) {
	const (
		list   = ir.EndpointList
		get    = ir.EndpointGet
		create = ir.EndpointCreate
		update = ir.EndpointUpdate
		del    = ir.EndpointDelete
	)
	uuid, timestamp, date, integer := ir.FieldTypeUUID, ir.FieldTypeTimestamp, ir.FieldTypeDate, ir.FieldTypeInt

	always := []string{"DB", "ErrNotFound", "queryTimeout"}
	write := []string{"ErrConflict", "ErrInvalidValue", "ErrVersionConflict", "mapWriteError"}
	listing := []string{"DefaultLimit", "ErrInvalidCursor", "ErrInvalidQuery", "MaxLimit",
		"cursorEnvelope", "cursorFormatVersion", "decodeCursorKeys", "encodeCursor"}
	cat := func(parts ...[]string) []string {
		var out []string
		for _, p := range parts {
			out = append(out, p...)
		}
		return out
	}
	sorted := func(names ...string) []string {
		out := append([]string(nil), names...)
		// The table's own order is byte order.
		sort.Strings(out)
		return out
	}

	cases := []struct {
		name      string
		entities  []*ir.Entity
		wantIdent []string
		wantFiles []string
	}{
		{"no entity", nil, nil, nil},
		{"no endpoint", []*ir.Entity{storeEntity("x", "X", 2, nil)},
			always, []string{"store.go"}},
		{"get only: no statement is built, nothing is written", []*ir.Entity{storeEntity("x", "X", 2, nil, get)},
			always, []string{"store.go"}},
		{"delete only: write.go, no sql.go", []*ir.Entity{storeEntity("x", "X", 2, nil, del)},
			sorted(cat(always, write)...), []string{"store.go", "write.go"}},
		{"update: sql.go and write.go, no uuid.go", []*ir.Entity{storeEntity("x", "X", 2, nil, update)},
			sorted(cat(always, write, []string{"sqlBuilder"})...), []string{"sql.go", "store.go", "write.go"}},
		{"create: sql.go, write.go and uuid.go", []*ir.Entity{storeEntity("x", "X", 2, nil, create)},
			sorted(cat(always, write, []string{"sqlBuilder", "newUUID"})...), []string{"sql.go", "store.go", "uuid.go", "write.go"}},
		{"list on an int key: the codec, no strict wire type", []*ir.Entity{storeEntity("x", "X", 2, []ir.FieldType{integer}, list)},
			sorted(cat(always, listing, []string{"sqlBuilder"})...), []string{"cursor.go", "list.go", "sql.go", "store.go"}},
		{"list on a uuid key: cursorUUID", []*ir.Entity{storeEntity("x", "X", 2, []ir.FieldType{uuid}, list)},
			sorted(cat(always, listing, []string{"sqlBuilder", "cursorUUID"})...), []string{"cursor.go", "list.go", "sql.go", "store.go"}},
		{"list on a timestamp key: cursorTime", []*ir.Entity{storeEntity("x", "X", 2, []ir.FieldType{timestamp}, list)},
			sorted(cat(always, listing, []string{"sqlBuilder", "cursorTime"})...), []string{"cursor.go", "list.go", "sql.go", "store.go"}},
		{"list on a date key: cursorTime", []*ir.Entity{storeEntity("x", "X", 2, []ir.FieldType{date}, list)},
			sorted(cat(always, listing, []string{"sqlBuilder", "cursorTime"})...), []string{"cursor.go", "list.go", "sql.go", "store.go"}},
		{"list on a date key and a uuid key: both", []*ir.Entity{storeEntity("x", "X", 2, []ir.FieldType{date, uuid}, list)},
			sorted(cat(always, listing, []string{"sqlBuilder", "cursorTime", "cursorUUID"})...), []string{"cursor.go", "list.go", "sql.go", "store.go"}},
		{"a sort key of an entity that does not list declares no wire type", []*ir.Entity{storeEntity("x", "X", 2, []ir.FieldType{uuid, timestamp}, get)},
			always, []string{"store.go"}},
		{"one entity lists and another deletes: their names add up",
			[]*ir.Entity{storeEntity("x", "X", 2, []ir.FieldType{integer}, list), storeEntity("y", "Y", 3, nil, del)},
			sorted(cat(always, listing, write, []string{"sqlBuilder"})...), []string{"cursor.go", "list.go", "sql.go", "store.go", "write.go"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			schema := &ir.Schema{Entities: c.entities}
			if got := ConditionalFixedIdents("store", schema); !reflect.DeepEqual(got, c.wantIdent) {
				t.Errorf("ConditionalFixedIdents(store) = %q, want %q", got, c.wantIdent)
			}
			if got := ConditionalFixedFiles("store", schema); !reflect.DeepEqual(got, c.wantFiles) {
				t.Errorf("ConditionalFixedFiles(store) = %q, want %q", got, c.wantFiles)
			}
		})
	}
}

// everythingStoreSchema is a schema in which every conditional fixed name of
// the store is declared: one entity with all five endpoints and a sort over a
// timestamp and a uuid.
func everythingStoreSchema(goName string) *ir.Schema {
	return &ir.Schema{Entities: []*ir.Entity{storeEntity("x_"+goName, goName, 2,
		[]ir.FieldType{ir.FieldTypeTimestamp, ir.FieldTypeUUID},
		ir.EndpointList, ir.EndpointGet, ir.EndpointCreate, ir.EndpointUpdate, ir.EndpointDelete)}}
}

// TestStoreFixedNames_EveryNameIsRefused makes every row of the store's table
// refuse something. No schema the parser produces has a derived name equal to a
// fixed one -- that is the point of the construction -- so the check is made on
// checkFixedNames directly, with one derived declaration per fixed name and one
// derived file per fixed file, on a schema where all of them are declared. A
// misspelled row, or a comparison that read the wrong field, would pass every
// other test, which name the fixed values literally.
func TestStoreFixedNames_EveryNameIsRefused(t *testing.T) {
	schema := everythingStoreSchema("Probe")
	idents := ConditionalFixedIdents("store", schema)
	files := ConditionalFixedFiles("store", schema)
	if len(idents) != 19 || len(files) != 6 {
		t.Fatalf("the everything schema declares %d identifiers and %d files, want 19 and 6: %q %q", len(idents), len(files), idents, files)
	}

	for _, ident := range idents {
		t.Run("ident/"+ident, func(t *testing.T) {
			var diags diag.Diagnostics
			decls := []packageDecl{{goName: ident, kind: "store type", label: "probe",
				pos: source.Pos{Line: 2, Column: 3}, end: source.Pos{Line: 2, Column: 8}}}
			checkFixedNames(storeFixedRow, schema, decls, nil, "lapigo.yaml", &diags)
			want := diag.Diagnostics{{
				Severity:  diag.Error,
				File:      "lapigo.yaml",
				Pos:       source.Pos{Line: 2, Column: 3},
				EndColumn: 8,
				Message: fmt.Sprintf("store type %q produces Go identifier %q, which collides with the fixed declaration %q of the generated store package",
					"probe", ident, ident),
				Hint: fmt.Sprintf("rename it so its Go identifier is not one of the store package's fixed names: %s (spec §5.6)", ident),
			}}
			if !reflect.DeepEqual(diags, want) {
				t.Errorf("diagnostics = %+v, want %+v", diags, want)
			}
		})
	}

	for _, f := range files {
		t.Run("file/"+f, func(t *testing.T) {
			var diags diag.Diagnostics
			// The case differs: a path is not case-sensitive on every
			// filesystem the output may land on.
			fs := []packageFile{{name: strings.ToUpper(f), kind: "entity", label: "probe",
				pos: source.Pos{Line: 2, Column: 3}, end: source.Pos{Line: 2, Column: 8}}}
			checkFixedNames(storeFixedRow, schema, nil, fs, "lapigo.yaml", &diags)
			want := diag.Diagnostics{{
				Severity:  diag.Error,
				File:      "lapigo.yaml",
				Pos:       source.Pos{Line: 2, Column: 3},
				EndColumn: 8,
				Message: fmt.Sprintf("entity %q is written to file %q, which collides with the fixed file %q of the generated store package",
					"probe", strings.ToUpper(f), f),
				Hint: "rename it so its file name is not one of the store package's fixed files: cursor.go, list.go, sql.go, store.go, uuid.go, write.go (spec §5.6)",
			}}
			if !reflect.DeepEqual(diags, want) {
				t.Errorf("diagnostics = %+v, want %+v", diags, want)
			}
		})
	}
}

// TestStoreFixedNames_AreFreeWhenUndeclared is the other side of the
// conditions: a derived name equal to a fixed one is a collision only when the
// generator declares that one. An entity that lists, with the lower-case Go
// name the parser cannot produce, gets `encodeCursor` from its cursor encoder;
// that is refused for an entity that lists and says nothing for one that does
// not, which has no encoder and no fixed codec to collide with.
func TestStoreFixedNames_AreFreeWhenUndeclared(t *testing.T) {
	var diags diag.Diagnostics
	listing := &ir.Schema{Entities: []*ir.Entity{storeEntity("empty", "", 2, nil, ir.EndpointList)}}
	validateFixedNames(listing, "lapigo.yaml", &diags)
	want := diag.Diagnostics{{
		Severity:  diag.Error,
		File:      "lapigo.yaml",
		Pos:       source.Pos{Line: 2, Column: 3},
		EndColumn: 8,
		Message:   `cursor encoder "empty" produces Go identifier "encodeCursor", which collides with the fixed declaration "encodeCursor" of the generated store package`,
		Hint:      "rename it so its Go identifier is not one of the store package's fixed names: encodeCursor (spec §5.6)",
	}}
	if !reflect.DeepEqual(diags, want) {
		t.Errorf("a listing entity with an empty Go name: diagnostics = %+v, want %+v", diags, want)
	}

	diags = nil
	// With no list the same entity derives only its store type and scanner,
	// "Store" and "scan"; neither is a fixed name.
	reading := &ir.Schema{Entities: []*ir.Entity{storeEntity("empty", "", 2, nil, ir.EndpointGet)}}
	validateFixedNames(reading, "lapigo.yaml", &diags)
	if len(diags) != 0 {
		t.Errorf("an entity with get only: diagnostics = %+v, want none", diags)
	}
}

// TestStorePackageDecls_AreWhatTheStoreEmits pins the forms and their
// conditions: the store type always, the scanner with an endpoint, the list
// query and the five cursor names with `list`, in the order they are compared.
func TestStorePackageDecls_AreWhatTheStoreEmits(t *testing.T) {
	names := func(e *ir.Entity) []string {
		var out []string
		for _, d := range storePackageDecls(&ir.Schema{Entities: []*ir.Entity{e}}) {
			out = append(out, d.kind+" "+d.goName)
		}
		return out
	}

	all := names(storeEntity("article", "Article", 2, nil,
		ir.EndpointList, ir.EndpointGet, ir.EndpointCreate, ir.EndpointUpdate, ir.EndpointDelete))
	wantAll := []string{
		"store type ArticleStore",
		"row scanner scanArticle",
		"list query type ArticleListQuery",
		"cursor fingerprint constant fingerprintArticleCursor",
		"cursor keys type keysArticleCursor",
		"decoded cursor type decodedArticleCursor",
		"cursor encoder encodeArticleCursor",
		"cursor decoder decodeArticleCursor",
	}
	if !reflect.DeepEqual(all, wantAll) {
		t.Errorf("all endpoints: %q, want %q", all, wantAll)
	}

	if got, want := names(storeEntity("article", "Article", 2, nil)), []string{"store type ArticleStore"}; !reflect.DeepEqual(got, want) {
		t.Errorf("no endpoint: %q, want %q: a store type is declared for every entity, a scanner only where there is a row to scan", got, want)
	}
	if got, want := names(storeEntity("article", "Article", 2, nil, ir.EndpointDelete)),
		[]string{"store type ArticleStore", "row scanner scanArticle"}; !reflect.DeepEqual(got, want) {
		t.Errorf("delete only: %q, want %q", got, want)
	}
	if got, want := names(storeEntity("article", "Article", 2, nil, ir.EndpointCreate, ir.EndpointUpdate, ir.EndpointGet)),
		[]string{"store type ArticleStore", "row scanner scanArticle"}; !reflect.DeepEqual(got, want) {
		t.Errorf("no list: %q, want %q: no list query and no cursor codec", got, want)
	}
}

// TestValidateStoreNames_RefusesACollision is the guard shown refusing. No
// name the parser produces collides in the store (internal/gen's
// TestStoreDerivedNames_NeverCollide computes it over every join of hostile
// words), so the schema here is hand-built, with the lower-case Go name the
// parser cannot make: entity `y_store` (Go name YStore) scans its rows with
// `scanYStore`, and entity `scan_y` -- Go name `scanY` -- would declare its
// store type under the same identifier. It is the shape of the collision spec
// §5.6 rules out by construction for the Go names that exist, a prefix form
// meeting a suffix form, and the reason the comparison is kept: the day a form
// is added that breaks the construction, the exhaustive test is what fails
// first, and this is what a schema would meet.
func TestValidateStoreNames_RefusesACollision(t *testing.T) {
	schema := &ir.Schema{Entities: []*ir.Entity{
		storeEntity("y_store", "YStore", 2, nil, ir.EndpointGet),
		storeEntity("scan_y", "scanY", 3, nil, ir.EndpointGet),
	}}
	var diags diag.Diagnostics
	validateStoreNames(schema, "lapigo.yaml", &diags)
	want := diag.Diagnostics{{
		Severity:  diag.Error,
		File:      "lapigo.yaml",
		Pos:       source.Pos{Line: 3, Column: 3},
		EndColumn: 3 + len("scan_y"),
		Message:   `row scanner "y_store" and store type "scan_y" both produce Go identifier "scanYStore"`,
		Hint: "rename one of them so their generated Go identifiers don't collide: " +
			"the store package declares <Entity>Store and scan<Entity> for every entity with an endpoint, " +
			"and <Entity>ListQuery and the cursor codec's names for every entity that lists (spec §5.6)",
	}}
	if !reflect.DeepEqual(diags, want) {
		t.Errorf("diagnostics = %+v, want %+v", diags, want)
	}
}

// TestValidateStoreNames_OneReportPerPair pins the builtOn rule for the store:
// two entities with one Go name (`abc`, `Abc`) already collide as entities, and
// the eight store names built on that name must not repeat the report.
func TestValidateStoreNames_OneReportPerPair(t *testing.T) {
	schema := &ir.Schema{Entities: []*ir.Entity{
		storeEntity("abc", "Abc", 2, nil, ir.EndpointList, ir.EndpointCreate),
		storeEntity("Abc", "Abc", 3, nil, ir.EndpointList, ir.EndpointCreate),
	}}
	var diags diag.Diagnostics
	validateStoreNames(schema, "lapigo.yaml", &diags)
	if len(diags) != 0 {
		t.Errorf("diagnostics = %+v, want none: validatePackageNames reports the pair once, at the entity", diags)
	}
}

// TestValidateStoreNames_LeavesALeadingDigitToItsOwnRule: a name rejected for
// beginning with a digit is left out of the comparison, and so is every store
// name built on it. Entity `_1x_store` (Go name 1xStore) would scan its rows
// with `scan1xStore`, which does not begin with the digit and is the store type
// of a hand-built `scan1x`; the digit is the first entity's own defect
// (validateLeadingDigits), and blaming the second for it would be a report for
// a name that has to change anyway.
func TestValidateStoreNames_LeavesALeadingDigitToItsOwnRule(t *testing.T) {
	schema := &ir.Schema{Entities: []*ir.Entity{
		storeEntity("_1x_store", "1xStore", 2, nil, ir.EndpointGet),
		storeEntity("scan1x", "scan1x", 3, nil, ir.EndpointGet),
	}}
	var diags diag.Diagnostics
	validateStoreNames(schema, "lapigo.yaml", &diags)
	if len(diags) != 0 {
		t.Errorf("diagnostics = %+v, want none", diags)
	}
}

// TestValidate_ComparesTheStoreNames pins that Validate itself runs the store
// comparison, the way the golden fixtures pin it for hooks: no fixture can
// collide in the store (that is the construction's point), so the schema is the
// hand-built one of TestValidateStoreNames_RefusesACollision, run through
// Validate whole, and the store's diagnostic is the only one.
func TestValidate_ComparesTheStoreNames(t *testing.T) {
	schema := &ir.Schema{Entities: []*ir.Entity{
		storeEntity("y_store", "YStore", 2, nil, ir.EndpointGet),
		storeEntity("scan_y", "scanY", 3, nil, ir.EndpointGet),
	}}
	diags := Validate(schema, "lapigo.yaml")
	if len(diags) != 1 || diags[0].Message != `row scanner "y_store" and store type "scan_y" both produce Go identifier "scanYStore"` {
		t.Errorf("Validate = %+v, want exactly the store's collision", diags)
	}
}
