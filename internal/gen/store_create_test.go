package gen

import (
	"reflect"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// wantCreateImports is the exact import set the plan must carry for each store
// file the create concern owns (see wantStoreImports).
//
//   - uuid.go reads crypto/rand, names pgtype.UUID and wraps a failed read.
//   - <entity>_create.go names context (the signature), errors (the nil-input
//     error), fmt (the wrapped errors), log/slog (the committed hook that
//     panicked) and the model's two types. It names neither pgx nor pgtype nor
//     hooks: what it takes from them (the transaction, the minted uuid, the
//     hook interface) is inferred, never spelled, and an import that nothing
//     names is a compile error. The copy the committed hook is given adds
//     math/big when the entity has a decimal member and slices when it has a
//     json one.
func wantCreateImports(path, modulePath string) []string {
	switch {
	case strings.HasSuffix(path, "/store/uuid.go"):
		return []string{"crypto/rand", "fmt", "github.com/jackc/pgx/v5/pgtype"}
	case strings.HasSuffix(path, "/store/article_create.go"):
		// In byte order, which is the order the plan carries: the module's
		// path sorts between "errors" and "fmt". article has a decimal and a
		// json member, so the copy the committed hook is given names math/big
		// and slices.
		return []string{"context", "errors", modulePath + "/internal/gen/model", "fmt", "log/slog", "math/big", "slices"}
	case strings.HasSuffix(path, "_create.go"):
		return []string{"context", "errors", modulePath + "/internal/gen/model", "fmt", "log/slog"}
	}
	return nil
}

// TestStoreCreateDeclarations_Exact pins what the create concern emits, and
// that nothing is left pending: newUUID once for the package, and Create per
// entity that declares it, under no other condition.
func TestStoreCreateDeclarations_Exact(t *testing.T) {
	cases := []struct {
		fixture string
		want    []string
	}{
		{"full", []string{"newUUID", "ArticleStore.Create", "UserStore.Create"}},
		{"no_list", []string{"newUUID", "EventStore.Create"}},
		{"list_only", nil},
		{"store_shapes", []string{"newUUID", "StampStore.Create", "TaskStore.Create"}},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			s := loadFixture(t, c.fixture)
			assertStringSetsEqual(t, "Declared", storeCreateConcern.Declared(s), c.want)
			if storeCreateConcern.Pending != nil {
				t.Errorf("Pending = %v, want nothing: the concern's templates emit all it predicts", storeCreateConcern.Pending(s))
			}
		})
	}
}

// createDataOf plans the create file of the named entity and returns its data.
func createDataOf(t *testing.T, s *ir.Schema, name string) storeCreateEntityData {
	t.Helper()

	e := s.Lookup(name)
	if e == nil {
		t.Fatalf("the schema has no entity %q", name)
	}
	files, err := planStoreCreateEntity(e, testModulePath)
	if err != nil {
		t.Fatalf("planStoreCreateEntity(%s): %v", name, err)
	}
	if len(files) != 1 {
		t.Fatalf("planStoreCreateEntity(%s) planned %d files, want 1", name, len(files))
	}
	data, ok := files[0].Data.(storeCreateEntityData)
	if !ok {
		t.Fatalf("the data of %s is a %T, want storeCreateEntityData", files[0].Path, files[0].Data)
	}
	return data
}

// TestStoreCreateData_Article pins every decision the template renders for the
// full fixture's article: the statement's fragments, in the order the columns
// are written, and what each column's value is.
//
// The primary key leads the column list whatever its place among the fields
// (it is always inserted, which is what lets every other column carry its own
// leading comma as a literal); the rest follow in declaration order. `version`
// is the literal 1, the readonly `created_at` is an ordinary optional member
// (a hook may set it), and a date is bound in UTC like a timestamp.
func TestStoreCreateData_Article(t *testing.T) {
	s := loadFixture(t, "full")
	got := createDataOf(t, s, "article")

	col := func(goName, column string, flags ...string) storeCreateColumn {
		c := storeCreateColumn{GoName: goName, Fragment: "`, \"" + column + "\"`"}
		for _, f := range flags {
			switch f {
			case "version":
				c.Version = true
			case "mints":
				c.MintsUUID = true
			case "utc":
				c.ToUTC = true
			default:
				t.Fatalf("unknown flag %q", f)
			}
		}
		return c
	}
	want := storeCreateEntityData{
		fileData: fileData{
			Package: "store",
			Imports: []string{"context", "errors", testModulePath + "/internal/gen/model", "fmt", "log/slog", "math/big", "slices"},
			Entity:  s.Lookup("article"),
		},
		GoName:          "Article",
		StoreType:       "ArticleStore",
		ScanFunc:        "scanArticle",
		NilInputMessage: `"article create: nil input"`,
		ErrFormat:       `"article create: %w"`,
		PanicMessage:    `"after create committed hook panicked"`,
		EntityLiteral:   `"article"`,
		InsertHead:      "`INSERT INTO \"articles\" (\"id\"`",
		ValuesHead:      "`) VALUES (`",
		Returning: "`) RETURNING \"id\", \"title\", \"body\", \"summary\", \"status\", \"slug\", \"views\", \"rank\", \"score\", " +
			"\"price\", \"featured\", \"lang\", \"visibility\", \"created_at\", \"due_on\", \"metadata\", \"author_id\", \"version\"`",
		Columns: []storeCreateColumn{
			col("Title", "title"),
			col("Body", "body"),
			col("Summary", "summary"),
			col("Status", "status"),
			col("Slug", "slug"),
			col("Views", "views"),
			col("Rank", "rank"),
			col("Score", "score"),
			col("Price", "price"),
			col("Featured", "featured"),
			col("Lang", "lang"),
			col("Visibility", "visibility"),
			col("CreatedAt", "created_at", "utc"),
			col("DueOn", "due_on", "utc"),
			col("Metadata", "metadata"),
			col("AuthorID", "author_id"),
			col("Version", "version", "version"),
		},
		// Every nullable member is a pointer the committed hook's copy must
		// not share; the decimal and the json own memory behind it.
		Copies: []storeCreateCopy{
			{GoName: "Body", Pointer: true},
			{GoName: "Summary", Pointer: true},
			{GoName: "Slug", Pointer: true},
			{GoName: "Rank", Pointer: true},
			{GoName: "Score", Pointer: true},
			{GoName: "Price", Pointer: true, Numeric: true},
			{GoName: "DueOn", Pointer: true},
			{GoName: "Metadata", Pointer: true, JSON: true},
			{GoName: "AuthorID", Pointer: true},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("article's create data =\n%#v\nwant\n%#v", got, want)
	}
}

// TestStoreCreateData_TaskMintsItsDefaultUUID pins issue #69 at the generator:
// the non-key `default: uuid` field `ref` is a column the store always writes
// and whose value it mints when the input has none, while the enum default
// `state` is an ordinary optional member (the database default fills it).
// The version field is bigint here and is still the literal 1.
func TestStoreCreateData_TaskMintsItsDefaultUUID(t *testing.T) {
	got := createDataOf(t, loadFixture(t, "store_shapes"), "task")

	want := []storeCreateColumn{
		{GoName: "Priority", Fragment: "`, \"priority\"`"},
		{GoName: "DueOn", Fragment: "`, \"due_on\"`", ToUTC: true},
		{GoName: "State", Fragment: "`, \"state\"`"},
		{GoName: "Owner", Fragment: "`, \"owner\"`"},
		{GoName: "Ref", Fragment: "`, \"ref\"`", MintsUUID: true},
		{GoName: "Note", Fragment: "`, \"note\"`"},
		{GoName: "Rev", Fragment: "`, \"rev\"`", Version: true},
	}
	if !reflect.DeepEqual(got.Columns, want) {
		t.Errorf("task's create columns =\n%#v\nwant\n%#v", got.Columns, want)
	}
	const wantInsert = "`INSERT INTO \"tasks\" (\"id\"`"
	if got.InsertHead != wantInsert {
		t.Errorf("InsertHead = %s, want %s", got.InsertHead, wantInsert)
	}
}

// TestStoreCreateData_StampMintsANullableUUID pins the generator's treatment of
// a NULLABLE `default: uuid` field: it is minted when the input has none just
// like the required `task.ref`, and nothing in the column's data says that it
// may be null. So the one thing that keeps an explicit null a NULL is the
// template's choice between "absent" and "present", which only a driver that
// sets the null can see (stamp's create driver).
func TestStoreCreateData_StampMintsANullableUUID(t *testing.T) {
	got := createDataOf(t, loadFixture(t, "store_shapes"), "stamp")

	want := []storeCreateColumn{
		{GoName: "Token", Fragment: "`, \"token\"`", MintsUUID: true},
	}
	if !reflect.DeepEqual(got.Columns, want) {
		t.Errorf("stamp's create columns =\n%#v\nwant\n%#v", got.Columns, want)
	}
}

// TestStoreCreateData_KeyNotFirst pins the one place the INSERT's column order
// differs from declaration order: an entity whose key is declared after other
// fields still writes the key first, and `RETURNING` still reads the columns in
// declaration order, which is what the row scanner expects.
func TestStoreCreateData_KeyNotFirst(t *testing.T) {
	s := loadSchemaFromYAML(t, `
entities:
  thing:
    fields:
      label: { type: string, required: true }
      id:    { type: uuid, pk: true }
    endpoints: [create]
`)
	got := createDataOf(t, s, "thing")

	if want := "`INSERT INTO \"things\" (\"id\"`"; got.InsertHead != want {
		t.Errorf("InsertHead = %s, want %s", got.InsertHead, want)
	}
	if want := []storeCreateColumn{{GoName: "Label", Fragment: "`, \"label\"`"}}; !reflect.DeepEqual(got.Columns, want) {
		t.Errorf("columns = %#v, want %#v", got.Columns, want)
	}
	if want := "`) RETURNING \"label\", \"id\"`"; got.Returning != want {
		t.Errorf("Returning = %s, want %s", got.Returning, want)
	}
}

// TestPlanStoreCreate_RefusesAKeyItCannotMint is the guard behind spec §3.2:
// the store mints a uuid and nothing else, so an entity that creates without a
// uuid key has no source for its key and every create of it would fail. The
// validator rejects such a schema first (internal/validate/pk.go); this is what
// stops a hand-built IR, or the day that rule is relaxed, from generating a
// store that fails on every request.
func TestPlanStoreCreate_RefusesAKeyItCannotMint(t *testing.T) {
	thing := func(pk *ir.Field, relations ...ir.Relation) *ir.Entity {
		return &ir.Entity{
			Name: "thing", GoName: "Thing", Table: "things",
			Fields:    []*ir.Field{pk},
			PK:        pk,
			Relations: relations,
			Endpoints: []ir.Endpoint{{Kind: ir.EndpointCreate}},
		}
	}
	key := func(typ ir.FieldType) *ir.Field {
		return &ir.Field{Name: at("id"), GoName: "ID", Column: "id", Type: typ, PK: true}
	}
	cases := []struct {
		name string
		e    *ir.Entity
		got  string
	}{
		{"int", thing(key(ir.FieldTypeInt)), "int"},
		{"bigint", thing(key(ir.FieldTypeBigint)), "bigint"},
		{"string", thing(key(ir.FieldTypeString)), "string"},
		{"enum", thing(key(ir.FieldTypeEnum)), "enum"},
		// A belongsTo key has the target key's type, uuid: only the relation
		// that shares its column tells it from a plain uuid.
		{"belongsTo", thing(key(ir.FieldTypeUUID), ir.Relation{Name: "id", Column: "id"}), "a belongsTo"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files, err := planStoreCreateEntity(c.e, testModulePath)
			if files != nil {
				t.Errorf("planned %d files alongside the error", len(files))
			}
			want := `gen: entity "thing": create needs a plain uuid primary key to mint, got ` + c.got
			if err == nil || err.Error() != want {
				t.Errorf("error = %v, want %q", err, want)
			}
		})
	}

	// The key it can mint is not refused.
	if _, err := planStoreCreateEntity(thing(key(ir.FieldTypeUUID)), testModulePath); err != nil {
		t.Errorf("a plain uuid key was refused: %v", err)
	}
}

// TestStoreCreateData_CopiesNameEveryMemberThatSharesMemory pins which members
// of the model the copy handed to AfterCreateCommitted has to rebuild, and how:
// a nullable member of any type is a pointer; a json member, nullable or not,
// is a byte slice; a decimal member, nullable or not, carries a *big.Int. A
// plain value (a string, a number, a bool, an enum, a time, a uuid) that is not
// nullable is copied by the assignment and appears nowhere. The imports follow:
// math/big for a decimal, slices for a json member, and neither otherwise.
func TestStoreCreateData_CopiesNameEveryMemberThatSharesMemory(t *testing.T) {
	s := loadSchemaFromYAML(t, `
entities:
  thing:
    fields:
      id:         { type: uuid, pk: true }
      label:      { type: string, required: true }
      label_opt:  { type: string }
      count:      { type: int, required: true }
      count_opt:  { type: bigint }
      ratio_opt:  { type: float }
      flag_opt:   { type: bool }
      kind:       { type: enum, values: [a, b], required: true }
      kind_opt:   { type: enum, values: [a, b] }
      at:         { type: timestamp, required: true }
      on_opt:     { type: date }
      raw:        { type: json, required: true }
      raw_opt:    { type: json }
      amount:     { type: decimal, required: true }
      amount_opt: { type: decimal }
      ref:        { type: uuid, required: true }
      ref_opt:    { type: uuid }
    endpoints: [create]
`)
	got := createDataOf(t, s, "thing")

	want := []storeCreateCopy{
		{GoName: "LabelOpt", Pointer: true},
		{GoName: "CountOpt", Pointer: true},
		{GoName: "RatioOpt", Pointer: true},
		{GoName: "FlagOpt", Pointer: true},
		{GoName: "KindOpt", Pointer: true},
		{GoName: "OnOpt", Pointer: true},
		{GoName: "Raw", JSON: true},
		{GoName: "RawOpt", Pointer: true, JSON: true},
		{GoName: "Amount", Numeric: true},
		{GoName: "AmountOpt", Pointer: true, Numeric: true},
		{GoName: "RefOpt", Pointer: true},
	}
	if !reflect.DeepEqual(got.Copies, want) {
		t.Errorf("thing's copies =\n%#v\nwant\n%#v", got.Copies, want)
	}
	wantImports := []string{"context", "errors", testModulePath + "/internal/gen/model", "fmt", "log/slog", "math/big", "slices"}
	if !reflect.DeepEqual(got.Imports, wantImports) {
		t.Errorf("thing's imports = %v, want %v", got.Imports, wantImports)
	}

	// An entity with no decimal and no json names neither package.
	plain := createDataOf(t, loadFixture(t, "full"), "user")
	if plain.Copies != nil {
		t.Errorf("user's copies = %#v, want none: it has no nullable member", plain.Copies)
	}
	wantPlain := []string{"context", "errors", testModulePath + "/internal/gen/model", "fmt", "log/slog"}
	if !reflect.DeepEqual(plain.Imports, wantPlain) {
		t.Errorf("user's imports = %v, want %v", plain.Imports, wantPlain)
	}
}
