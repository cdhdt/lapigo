package gen

import (
	"reflect"
	"strings"
	"testing"
)

// wantCoreImports is the exact import set the plan must carry for each store
// file the core concern owns (see wantStoreImports).
//
// A per-entity <name>_store.go is answered for the entities of the full
// fixture, which declare every endpoint; the shapes that differ -- no
// endpoint, no get, a write only -- are pinned by
// TestStoreCoreEntityImports_Shapes against inline schemas.
func wantCoreImports(path, modulePath string) []string {
	const (
		pgx    = "github.com/jackc/pgx/v5"
		pgconn = "github.com/jackc/pgx/v5/pgconn"
		pgtype = "github.com/jackc/pgx/v5/pgtype"
	)
	// Each list is in the order sort.Strings gives, which is the order the
	// plan carries: byte order, so "errors" comes before "example.com/..."
	// and "fmt" after it.
	switch {
	case strings.HasSuffix(path, "/store/store.go"):
		return []string{"context", "errors", pgx, "time"}
	case strings.HasSuffix(path, "/store/sql.go"):
		return []string{"strconv", "strings"}
	case strings.HasSuffix(path, "/store/write.go"):
		return []string{"errors", modulePath + "/internal/gen/hooks", "fmt", pgconn, "strings"}
	case strings.HasSuffix(path, "_store.go"):
		return []string{
			"context", "errors",
			modulePath + "/internal/gen/hooks",
			modulePath + "/internal/gen/model",
			"fmt", pgx, pgtype,
		}
	}
	return nil
}

// TestSelectColumns_Full pins the column list every statement of the store
// selects and every scan reads in the same order: all of the entity's fields,
// in declaration order, as the quoted column names the migration created.
func TestSelectColumns_Full(t *testing.T) {
	e := loadFixture(t, "full").Lookup("article")
	if e == nil {
		t.Fatal(`the full fixture must declare an entity named "article"`)
	}

	const want = `"id", "title", "body", "summary", "status", "slug", "views", "rank", "score", ` +
		`"price", "featured", "lang", "visibility", "created_at", "due_on", "metadata", "author_id", "version"`
	if got := selectColumns(e); got != want {
		t.Errorf("selectColumns(article) =\n%s\nwant\n%s", got, want)
	}
}

// TestSelectColumns_QuotesReservedWords is the reason the identifiers go
// through ddl.QuoteIdent: `order` and `user` are legal schema names and
// reserved words in SQL, and a statement that named them bare would be a
// syntax error against a table the migration created without trouble.
func TestSelectColumns_QuotesReservedWords(t *testing.T) {
	schema := loadSchemaFromYAML(t, `
entities:
  order:
    table: order
    fields:
      id:     { type: uuid, pk: true }
      user:   { type: string, required: true }
      select: { type: int, required: true }
    endpoints: [get]
`)
	e := schema.Lookup("order")
	if e == nil {
		t.Fatal(`the schema must declare an entity named "order"`)
	}
	if got, want := selectColumns(e), `"id", "user", "select"`; got != want {
		t.Errorf("selectColumns(order) = %s, want %s", got, want)
	}
}

// TestSQLIdent pins the generator's one way to spell an identifier in SQL.
func TestSQLIdent(t *testing.T) {
	cases := []struct{ in, want string }{
		{"articles", `"articles"`},
		{"order", `"order"`},
		{`a"b`, `"a""b"`},
	}
	for _, c := range cases {
		if got := sqlIdent(c.in); got != c.want {
			t.Errorf("sqlIdent(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestGoRawString_RejectsBacktick is the guard behind the store's SQL text
// being a raw string literal: a backtick in it would end the literal and let
// whatever followed it into the file as code. The parser's identifier grammar
// cannot produce one; this is what stops the generator the day it can.
func TestGoRawString_RejectsBacktick(t *testing.T) {
	got, err := goRawString("SELECT `x`")
	if got != "" {
		t.Errorf("goRawString returned %q alongside its error, want the empty string", got)
	}
	if err == nil {
		t.Fatal("goRawString accepted a backtick")
	}
	const want = "gen: SQL text contains a backtick, which cannot appear in a raw string literal"
	if err.Error() != want {
		t.Errorf("error = %q, want %q", err.Error(), want)
	}
}

// TestGoRawString_Wraps pins the accepted case: the text, in backticks, and
// nothing else -- no escaping, because a raw string has none.
func TestGoRawString_Wraps(t *testing.T) {
	got, err := goRawString(`SELECT "id" FROM "t" WHERE "id" = $1`)
	if err != nil {
		t.Fatalf("goRawString: %v", err)
	}
	if want := "`SELECT \"id\" FROM \"t\" WHERE \"id\" = $1`"; got != want {
		t.Errorf("goRawString = %s, want %s", got, want)
	}
}

// TestStoreImportsFor pins the union: the base paths and what each field's
// type needs, sorted, once each. A string field adds nothing, a uuid and a
// decimal both add pgtype, a timestamp adds time.
func TestStoreImportsFor(t *testing.T) {
	e := loadFixture(t, "full").Lookup("article")
	if e == nil {
		t.Fatal(`the full fixture must declare an entity named "article"`)
	}

	got, err := storeImportsFor(e.Fields, "fmt", "context")
	if err != nil {
		t.Fatalf("storeImportsFor: %v", err)
	}
	want := []string{"context", "encoding/json", "fmt", "github.com/jackc/pgx/v5/pgtype", "time"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("storeImportsFor(article fields, fmt, context) = %v, want %v", got, want)
	}

	got, err = storeImportsFor(nil)
	if err != nil {
		t.Fatalf("storeImportsFor(nil): %v", err)
	}
	if got != nil {
		t.Errorf("storeImportsFor(nil) = %v, want nil", got)
	}
}

// TestStoreCoreEntityImports_Shapes pins <entity>_store.go's import set for
// the endpoint sets the full fixture does not reach, because each import is
// there for one declaration and an entity without it must not carry the
// import (a surplus import is a file that does not compile).
func TestStoreCoreEntityImports_Shapes(t *testing.T) {
	const (
		hooksImp = testModulePath + "/internal/gen/hooks"
		modelImp = testModulePath + "/internal/gen/model"
		pgx      = "github.com/jackc/pgx/v5"
		pgtype   = "github.com/jackc/pgx/v5/pgtype"
	)
	cases := []struct {
		endpoints string
		want      []string
	}{
		// No endpoint: the struct and conn, nothing is scanned.
		{"", []string{"errors"}},
		// A write that is not get: hooks for the field, a row to scan, no
		// Get so no context, fmt or key type.
		{"delete", []string{"errors", hooksImp, modelImp, pgx}},
		{"update", []string{"errors", hooksImp, modelImp, pgx}},
		// get alone: a row to scan and Get, no hooks.
		{"get", []string{"context", "errors", modelImp, "fmt", pgx, pgtype}},
		// list alone: a row to scan, no Get and no hooks.
		{"list", []string{"errors", modelImp, pgx}},
	}
	for _, c := range cases {
		t.Run("endpoints_"+c.endpoints, func(t *testing.T) {
			schema := loadSchemaFromYAML(t, storeEndpointsSchema(c.endpoints))
			files, err := plan(schema, testModulePath)
			if err != nil {
				t.Fatalf("plan: %v", err)
			}
			var got []string
			found := false
			for _, f := range files {
				if f.Path == "internal/gen/store/thing_store.go" {
					got, found = f.Imports, true
				}
			}
			if !found {
				t.Fatal("the plan carries no thing_store.go")
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("thing_store.go imports = %v, want %v", got, c.want)
			}
		})
	}
}

// TestStoreCoreDeclarations_Full pins, whole, what the core concern's
// templates emit for the full fixture (spec §5.6 as completed by the step 7
// plan, B.3): the fixed declarations of store.go, sql.go and write.go and,
// per entity, the store type, its conn, the row scanner, the hooks accessor
// and Get.
func TestStoreCoreDeclarations_Full(t *testing.T) {
	want := []string{
		"DB", "ErrNotFound", "queryTimeout",
		"sqlBuilder", "sqlBuilder.lit", "sqlBuilder.bind", "sqlBuilder.query",
		"ErrConflict", "ErrVersionConflict", "ErrInvalidValue", "mapWriteError",
		"ArticleStore", "ArticleStore.conn", "scanArticle", "ArticleStore.hooksOrNoop", "ArticleStore.Get",
		"UserStore", "UserStore.conn", "scanUser", "UserStore.hooksOrNoop", "UserStore.Get",
	}
	assertStringSetsEqual(t, "the core concern's declarations", storeCoreDeclared(loadFixture(t, "full")), want)
}

// TestStoreCoreDeclarations_Conditions pins the emission conditions of the
// core declarations on one-entity schemas that differ in one endpoint.
func TestStoreCoreDeclarations_Conditions(t *testing.T) {
	fixed := []string{"DB", "ErrNotFound", "queryTimeout"}
	builder := []string{"sqlBuilder", "sqlBuilder.lit", "sqlBuilder.bind", "sqlBuilder.query"}
	writeErrs := []string{"ErrConflict", "ErrVersionConflict", "ErrInvalidValue", "mapWriteError"}
	cases := []struct {
		endpoints string
		want      []string
	}{
		{"", concatStrings(fixed, []string{"ThingStore", "ThingStore.conn"})},
		{"get", concatStrings(fixed, []string{"ThingStore", "ThingStore.conn", "scanThing", "ThingStore.Get"})},
		{"list", concatStrings(fixed, builder, []string{"ThingStore", "ThingStore.conn", "scanThing"})},
		{"delete", concatStrings(fixed, writeErrs, []string{"ThingStore", "ThingStore.conn", "scanThing", "ThingStore.hooksOrNoop"})},
		{"create", concatStrings(fixed, builder, writeErrs, []string{"ThingStore", "ThingStore.conn", "scanThing", "ThingStore.hooksOrNoop"})},
	}
	for _, c := range cases {
		t.Run("endpoints_"+c.endpoints, func(t *testing.T) {
			schema := loadSchemaFromYAML(t, storeEndpointsSchema(c.endpoints))
			assertStringSetsEqual(t, "the core concern's declarations", storeCoreDeclared(schema), c.want)
		})
	}
}

// TestStoreGet_KeyParameterType pins the Go type of Get's key parameter, as
// written in package store, for every type a get-only entity's primary key may
// have (the validator exempts an entity without `create` from "the key is a
// uuid"; internal/validate's pk.go).
//
// The enum row is the one that failed: Field.GoType answers for package model,
// where the enum's type is a bare name, so copying it into the store produced
// `id KindedKind` -- undefined there -- for a schema that validates. In
// package store the type has to be model.KindedKind. Each case compares the
// whole declaration line of the rendered file, not a fragment of it.
func TestStoreGet_KeyParameterType(t *testing.T) {
	cases := []struct {
		name, key, want string
	}{
		{"uuid", "{ type: uuid, pk: true }", "pgtype.UUID"},
		{"string", "{ type: string, pk: true, max: 20 }", "string"},
		{"int", "{ type: int, pk: true }", "int32"},
		{"bool", "{ type: bool, pk: true }", "bool"},
		{"date", "{ type: date, pk: true }", "time.Time"},
		{"timestamp", "{ type: timestamp, pk: true }", "time.Time"},
		{"belongs_to", "{ type: belongsTo, target: owner, pk: true }", "pgtype.UUID"},
		{"enum", "{ type: enum, values: [a, b], pk: true }", "model.KindedKind"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			schema := loadSchemaFromYAML(t, "entities:\n"+
				"  owner:\n"+
				"    fields:\n"+
				"      id: { type: uuid, pk: true }\n"+
				"    endpoints: [get]\n"+
				"  kinded:\n"+
				"    fields:\n"+
				"      kind: "+c.key+"\n"+
				"      label: { type: string }\n"+
				"    endpoints: [get]\n")
			files, err := Generate(schema, testModulePath)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			src := string(files["internal/gen/store/kinded_store.go"])
			want := "func (s *KindedStore) Get(ctx context.Context, id " + c.want + ") (*model.Kinded, error) {"
			var got string
			for _, line := range strings.Split(src, "\n") {
				if strings.HasPrefix(line, "func (s *KindedStore) Get(") {
					got = line
				}
			}
			if got != want {
				t.Errorf("Get is declared as\n%s\nwant\n%s", got, want)
			}
		})
	}
}
