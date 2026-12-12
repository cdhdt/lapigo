package gen

import (
	"reflect"
	"strings"
	"testing"
)

// wantDeleteImports is the exact import set the plan must carry for each store
// file the delete concern owns (see wantStoreImports): <entity>_delete.go, for
// the entities of the full fixture, whose key is a uuid.
//
// Each path is there for one thing the file does. context, fmt and errors:
// the method's own signature, its wrapped errors and the ErrNoRows test. model:
// the row it returns. pgx: ErrNoRows. pgtype: the key. log/slog: the report of
// a panicking after-commit hook. The hooks package is NOT among them: the file
// calls hooks through s.hooksOrNoop() and never names the interface.
func wantDeleteImports(path, modulePath string) []string {
	if !strings.HasSuffix(path, "_delete.go") {
		return nil
	}
	return []string{
		"context", "errors",
		modulePath + "/internal/gen/model",
		"fmt",
		"github.com/jackc/pgx/v5",
		"github.com/jackc/pgx/v5/pgtype",
		"log/slog",
	}
}

// TestStoreDeleteDeclarations_Full pins, whole, what the delete concern's
// template emits for the full fixture (spec §5.6 as completed by the step 7
// plan, B.3): one Delete per entity that declares `delete`, and nothing
// pending any more.
func TestStoreDeleteDeclarations_Full(t *testing.T) {
	schema := loadFixture(t, "full")
	assertStringSetsEqual(t, "the delete concern's declarations",
		storeDeleteDeclared(schema), []string{"ArticleStore.Delete", "UserStore.Delete"})
	if got := storeDeletePending(schema); len(got) != 0 {
		t.Errorf("the delete concern still lists %v as pending", got)
	}
}

// TestStoreDeleteDeclarations_Conditions: the declaration follows the
// entity's own `delete`, entity by entity, not "some entity declares it".
func TestStoreDeleteDeclarations_Conditions(t *testing.T) {
	schema := loadSchemaFromYAML(t, storeEntitiesSchema(
		storeEntityEndpoints{name: "alpha", endpoints: "get"},
		storeEntityEndpoints{name: "beta", endpoints: "delete"},
		storeEntityEndpoints{name: "gamma", endpoints: "update, delete"},
	))
	assertStringSetsEqual(t, "the delete concern's declarations",
		storeDeleteDeclared(schema), []string{"BetaStore.Delete", "GammaStore.Delete"})
}

// deleteFileData plans schema and returns the delete data of the entity
// called name.
func deleteFileData(t *testing.T, yamlSrc, name string) storeDeleteEntityData {
	t.Helper()

	schema := loadSchemaFromYAML(t, yamlSrc)
	e := schema.Lookup(name)
	if e == nil {
		t.Fatalf("the schema declares no entity %q", name)
	}
	files, err := planStoreDeleteEntity(e, testModulePath)
	if err != nil {
		t.Fatalf("planStoreDeleteEntity(%s): %v", name, err)
	}
	if len(files) != 1 {
		t.Fatalf("planStoreDeleteEntity(%s) planned %d files, want 1", name, len(files))
	}
	data, ok := files[0].Data.(storeDeleteEntityData)
	if !ok {
		t.Fatalf("the data of %s is a %T, want storeDeleteEntityData", files[0].Path, files[0].Data)
	}
	return data
}

// TestStoreDeleteData_Full pins the statements and the signature pieces the
// template substitutes, whole, for a versioned entity (article, int32
// version) and an unversioned one (user).
func TestStoreDeleteData_Full(t *testing.T) {
	const fullYAML = `
entities:
  article:
    table: articles
    fields:
      id:      { type: uuid, pk: true }
      title:   { type: string, required: true }
      version: { type: int, required: true, version: true }
    sort: [-id]
    endpoints: [delete]
  user:
    fields:
      id:    { type: uuid, pk: true }
      email: { type: string, required: true }
    sort: [-id]
    endpoints: [delete]
`
	article := deleteFileData(t, fullYAML, "article")
	if !article.HasVersion {
		t.Error("article: HasVersion is false")
	}
	if article.VersionType != "int32" {
		t.Errorf("article: VersionType = %q, want int32", article.VersionType)
	}
	if want := "`DELETE FROM \"articles\" WHERE \"id\" = $1 RETURNING \"id\", \"title\", \"version\"`"; article.SQL != want {
		t.Errorf("article: SQL =\n%s\nwant\n%s", article.SQL, want)
	}
	if want := "`DELETE FROM \"articles\" WHERE \"id\" = $1 AND \"version\" = $2 RETURNING \"id\", \"title\", \"version\"`"; article.VersionedSQL != want {
		t.Errorf("article: VersionedSQL =\n%s\nwant\n%s", article.VersionedSQL, want)
	}
	if article.PKType != "pgtype.UUID" || article.NormalizeKey {
		t.Errorf("article: key = (%q, normalize %v), want (pgtype.UUID, normalize false)", article.PKType, article.NormalizeKey)
	}
	if want := `"article delete: %w"`; article.ErrFormat != want {
		t.Errorf("article: ErrFormat = %s, want %s", article.ErrFormat, want)
	}

	user := deleteFileData(t, fullYAML, "user")
	if user.HasVersion || user.VersionType != "" || user.VersionedSQL != "" {
		t.Errorf("user: version pieces = (%v, %q, %q), want none", user.HasVersion, user.VersionType, user.VersionedSQL)
	}
	if want := "`DELETE FROM \"users\" WHERE \"id\" = $1 RETURNING \"id\", \"email\"`"; user.SQL != want {
		t.Errorf("user: SQL =\n%s\nwant\n%s", user.SQL, want)
	}
}

// TestStoreDeleteData_BigintVersion: the If-Match parameter is as wide as the
// version column (store_shapes' rev is a bigint).
func TestStoreDeleteData_BigintVersion(t *testing.T) {
	data := deleteFileData(t, `
entities:
  task:
    fields:
      id:  { type: uuid, pk: true }
      rev: { type: bigint, required: true, version: true }
    endpoints: [delete]
`, "task")
	if data.VersionType != "int64" {
		t.Errorf("VersionType = %q, want int64", data.VersionType)
	}
}

// TestStoreDeleteData_QuotesReservedWords: a table, key and version column
// that are reserved words in SQL are quoted exactly as the migration quotes
// them.
func TestStoreDeleteData_QuotesReservedWords(t *testing.T) {
	data := deleteFileData(t, `
entities:
  order:
    table: order
    fields:
      user:  { type: uuid, pk: true }
      group: { type: int, required: true, version: true }
    endpoints: [delete]
`, "order")
	const want = "`DELETE FROM \"order\" WHERE \"user\" = $1 AND \"group\" = $2 RETURNING \"user\", \"group\"`"
	if data.VersionedSQL != want {
		t.Errorf("VersionedSQL =\n%s\nwant\n%s", data.VersionedSQL, want)
	}
}

// TestStoreDeleteKeyArgument: every time.Time the store binds is bound in UTC
// (plan B.11), and pgx encodes a date from the zone of the value it is given,
// so a date or timestamp key is converted once, at the top of Delete, and a
// key of any other type is used as it came. Compared whole, on the plan.
func TestStoreDeleteKeyArgument(t *testing.T) {
	cases := []struct {
		name, key, wantParam string
		wantNormalize        bool
	}{
		{"uuid", "{ type: uuid, pk: true }", "pgtype.UUID", false},
		{"string", "{ type: string, pk: true, max: 20 }", "string", false},
		{"int", "{ type: int, pk: true }", "int32", false},
		{"date", "{ type: date, pk: true }", "time.Time", true},
		{"timestamp", "{ type: timestamp, pk: true }", "time.Time", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data := deleteFileData(t, "entities:\n"+
				"  thing:\n"+
				"    fields:\n"+
				"      key: "+c.key+"\n"+
				"      label: { type: string }\n"+
				"    endpoints: [delete]\n", "thing")
			if data.PKType != c.wantParam || data.NormalizeKey != c.wantNormalize {
				t.Errorf("key = (%q, normalize %v), want (%q, normalize %v)", data.PKType, data.NormalizeKey, c.wantParam, c.wantNormalize)
			}
		})
	}
}

// TestStoreDelete_RenderedSignature pins Delete's declaration line in the
// rendered file for the three shapes it takes: unversioned, int32 and int64
// version (store_shapes' task), compared whole.
func TestStoreDelete_RenderedSignature(t *testing.T) {
	cases := []struct {
		name, yaml, file, want string
	}{
		{
			"unversioned", storeEndpointsSchema("delete"), "thing_delete.go",
			"func (s *ThingStore) Delete(ctx context.Context, id pgtype.UUID) (*model.Thing, error) {",
		},
		{
			"int32", `
entities:
  thing:
    fields:
      id:      { type: uuid, pk: true }
      version: { type: int, required: true, version: true }
    endpoints: [delete]
`, "thing_delete.go",
			"func (s *ThingStore) Delete(ctx context.Context, id pgtype.UUID, ifMatch *int32) (*model.Thing, error) {",
		},
		{
			"int64", `
entities:
  thing:
    fields:
      id:  { type: uuid, pk: true }
      rev: { type: bigint, required: true, version: true }
    endpoints: [delete]
`, "thing_delete.go",
			"func (s *ThingStore) Delete(ctx context.Context, id pgtype.UUID, ifMatch *int64) (*model.Thing, error) {",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files, err := Generate(loadSchemaFromYAML(t, c.yaml), testModulePath)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			src, ok := files["internal/gen/store/"+c.file]
			if !ok {
				t.Fatalf("no %s generated", c.file)
			}
			var got []string
			for _, line := range strings.Split(string(src), "\n") {
				if strings.HasPrefix(line, "func (s *ThingStore) Delete(") {
					got = append(got, line)
				}
			}
			if len(got) != 1 || got[0] != c.want {
				t.Errorf("Delete is declared as %q, want one line\n%s", got, c.want)
			}
		})
	}
}

// TestStoreDelete_RenderedKeyBinding pins, on the rendered file of a
// date-keyed entity, where the key is converted to UTC and what is bound: the
// key is normalised once, before the transaction's first use of it, and the
// hook and every statement are given that one variable. Converting it where
// the statement binds it, and handing the hook the caller's own value, is the
// defect this pins against: the hook then reads a row other than the one the
// statement deletes.
func TestStoreDelete_RenderedKeyBinding(t *testing.T) {
	cases := []struct {
		name, fields string
		want         []string
	}{
		{
			"unversioned", "      label: { type: string }\n",
			[]string{
				"id = id.UTC()",
				"if err := h.BeforeDelete(txCtx, tx, id); err != nil {",
				"row, err := scanCalendar(tx.QueryRow(txCtx, `DELETE FROM \"calendars\" WHERE \"day\" = $1 RETURNING \"day\", \"label\"`, id))",
			},
		},
		{
			"versioned", "      rev: { type: int, required: true, version: true }\n",
			[]string{
				"id = id.UTC()",
				"if err := h.BeforeDelete(txCtx, tx, id); err != nil {",
				"query, args := `DELETE FROM \"calendars\" WHERE \"day\" = $1 RETURNING \"day\", \"rev\"`, []any{id}",
				"query, args = `DELETE FROM \"calendars\" WHERE \"day\" = $1 AND \"rev\" = $2 RETURNING \"day\", \"rev\"`, []any{id, *ifMatch}",
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files, err := Generate(loadSchemaFromYAML(t, "entities:\n"+
				"  calendar:\n"+
				"    fields:\n"+
				"      day: { type: date, pk: true }\n"+
				c.fields+
				"    endpoints: [delete]\n"), testModulePath)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			var got []string
			for _, line := range strings.Split(string(files["internal/gen/store/calendar_delete.go"]), "\n") {
				line = strings.TrimSpace(line)
				if strings.Contains(line, "DELETE FROM") || strings.Contains(line, "BeforeDelete(") || strings.Contains(line, "id.UTC()") {
					got = append(got, line)
				}
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("the key lines are\n%q\nwant\n%q", got, c.want)
			}
		})
	}
}

// TestStoreDelete_RenderedKeyNotNormalisedForOtherTypes: a key that is not a
// time is used as it came, with no reassignment of the parameter.
func TestStoreDelete_RenderedKeyNotNormalisedForOtherTypes(t *testing.T) {
	files, err := Generate(loadSchemaFromYAML(t, storeEndpointsSchema("delete")), testModulePath)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for _, line := range strings.Split(string(files["internal/gen/store/thing_delete.go"]), "\n") {
		if strings.Contains(line, "UTC()") {
			t.Errorf("a uuid-keyed Delete converts its key: %q", line)
		}
	}
}
