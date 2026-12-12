package validate

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/cdhdt/lapigo/internal/ddl"
)

// TestValidateDefaults_JSONNullIsTheQuotedForm settles the question issue #94
// left open: on a `json` field, `default: 'null'` and `default: "null"` are the
// JSON null, not the text. The decoded value of the quoted scalar is the
// characters `null`, a json default is JSON text, and `null` is valid JSON; so
// the quoted form is accepted, and the column stores a jsonb null -- a value,
// distinct from the SQL NULL of a row that has no default.
//
// The bare `default: null` is refused by the parser (spec §13, 2026-12-12), and
// its hint names this form; internal/parse/testdata/default_null_json.diag
// pins that text.
func TestValidateDefaults_JSONNullIsTheQuotedForm(t *testing.T) {
	url := databaseURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	pgSchema := uniqueSchemaName(t, "lapigo_json_null")
	dropSQL := schemaDropSQL(t, pgSchema)
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = conn.Exec(c, dropSQL)
		_ = conn.Close(c)
	})

	for _, written := range []string{`'null'`, `"null"`} {
		t.Run(written, func(t *testing.T) {
			src, _, _ := defaultSchema("type: json", written)
			schema, f := parseFrozen(t, src)
			if got := Validate(schema, f.Name).Render(f); got != "" {
				t.Fatalf("Validate refused a json default of %s:\n%s", written, got)
			}
			sql := string(ddl.Emit(schema))
			if _, err := conn.Exec(ctx, schemaResetSQL(t, pgSchema)); err != nil {
				t.Fatalf("preparing schema: %v", err)
			}
			if _, err := conn.Exec(ctx, sql); err != nil {
				t.Fatalf("CREATE TABLE: %v", err)
			}
			if _, err := conn.Exec(ctx, `INSERT INTO "things" ("id") VALUES ('00000000-0000-4000-8000-000000000001')`); err != nil {
				t.Fatalf("INSERT: %v", err)
			}
			var isSQLNull bool
			var kind string
			if err := conn.QueryRow(ctx, `SELECT "c" IS NULL, jsonb_typeof("c") FROM "things"`).Scan(&isSQLNull, &kind); err != nil {
				t.Fatalf("SELECT: %v", err)
			}
			if isSQLNull {
				t.Errorf("the stored default is the SQL NULL, want the JSON null")
			}
			if kind != "null" {
				t.Errorf("jsonb_typeof of the stored default = %q, want %q", kind, "null")
			}
		})
	}
}
