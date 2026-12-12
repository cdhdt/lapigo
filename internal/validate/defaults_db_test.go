package validate

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/cdhdt/lapigo/internal/ddl"
	"github.com/cdhdt/lapigo/internal/ir"
)

// The database tier for `default:` (issue #68). What Validate must refuse is
// whatever Postgres refuses for the DDL internal/ddl emits, so that is what
// decides: each corpus row is parsed, emitted, applied to a real server, and
// a row is inserted that leaves the column to its default. Postgres rejects a
// bad default in one of two places -- CREATE TABLE coerces a literal at once
// (`value too long for type character varying(3)`), but an enum's CHECK
// constraint only fires when a row is inserted -- so the insert is part of
// the verdict, not an extra.
//
// The same rule as internal/ddl/apply_test.go: the connection string is
// LAPIGO_TEST_DATABASE_URL, the test skips on a machine without one and
// fails in CI, where a missing variable would otherwise leave this guard
// green while proving nothing.

func databaseURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("LAPIGO_TEST_DATABASE_URL")
	if url != "" {
		return url
	}
	if os.Getenv("CI") != "" {
		t.Fatal("LAPIGO_TEST_DATABASE_URL is unset in CI: the default: tier would " +
			"skip silently and the pipeline would stay green")
	}
	t.Skip("LAPIGO_TEST_DATABASE_URL not set; the default: tier needs a real Postgres")
	return ""
}

// mintedUUID stands in for what the generator mints for `default: uuid`: 36
// characters of lowercase hexadecimal text.
const mintedUUID = "123e4567-e89b-42d3-a456-426614174000"

// acceptsDefault reports whether Postgres takes the DDL emitted for src's
// schema and then a row that relies on field "c"'s default. For a `default:
// uuid` the DDL carries no default (the generator supplies the value), so
// the row supplies one of the shape the generator mints.
func acceptsDefault(t *testing.T, ctx context.Context, conn *pgx.Conn, pgSchema, src string) (ok bool, why string) {
	t.Helper()
	schema, _ := parseFrozen(t, src)
	sql := string(ddl.Emit(schema))

	// pgSchema is unique to this run (the caller draws it once): every row
	// drops and recreates it on this connection, and no other run shares it.
	if _, err := conn.Exec(ctx, fmt.Sprintf(`DROP SCHEMA IF EXISTS %[1]s CASCADE; CREATE SCHEMA %[1]s; SET search_path TO %[1]s;`, pgSchema)); err != nil {
		t.Fatalf("preparing schema: %v", err)
	}
	if _, err := conn.Exec(ctx, sql); err != nil {
		return false, "CREATE TABLE: " + err.Error()
	}

	insert := `INSERT INTO "things" ("id") VALUES ('00000000-0000-4000-8000-000000000001')`
	if f := fieldNamed(schema.Entities[0], "c"); f.Default != nil && f.Default.Kind == ir.DefaultUUID {
		insert = fmt.Sprintf(`INSERT INTO "things" ("id", "c") VALUES ('00000000-0000-4000-8000-000000000001', '%s')`, mintedUUID)
	}
	if _, err := conn.Exec(ctx, insert); err != nil {
		return false, "INSERT: " + err.Error()
	}
	return true, ""
}

// TestValidateDefaults_AgainstPostgres holds Validate to the server, row by
// row. Three things are asserted, each by a separate failure message:
//
//   - Validate accepts a row only if Postgres does (soundness: a default
//     that validated clean and then broke every create is the defect);
//   - a row Validate rejects and Postgres accepts is declared `stricter`,
//     with its reason, in the corpus -- strictness is a decision on record,
//     not an accident of the implementation;
//   - a row marked `stricter` that Postgres in fact rejects is a stale mark.
//
// The verdict Validate reaches is computed here, not read from the corpus, so
// this test does not depend on the one above it agreeing.
func TestValidateDefaults_AgainstPostgres(t *testing.T) {
	url := databaseURL(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	// One name per run: with a fixed one, two runs against the same database
	// dropped each other's schema mid-row (issue #93).
	pgSchema := uniqueSchemaName(t, "lapigo_default_probe")
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, _ = conn.Exec(c, `DROP SCHEMA IF EXISTS `+pgSchema+` CASCADE`)
		_ = conn.Close(c)
	})

	check := func(t *testing.T, src string, stricter string) {
		t.Helper()
		schema, f := parseFrozen(t, src)
		validatorOK := len(Validate(schema, f.Name)) == 0
		dbOK, why := acceptsDefault(t, ctx, conn, pgSchema, src)
		switch {
		case validatorOK && !dbOK:
			t.Errorf("Validate accepts a default Postgres rejects (%s)\n%s", why, truncate(src))
		case !validatorOK && dbOK && stricter == "":
			t.Errorf("Validate rejects a default Postgres accepts, and the corpus gives no reason (set `stricter`)\n%s", truncate(src))
		case !validatorOK && !dbOK && stricter != "":
			t.Errorf("row is marked stricter (%q) but Postgres rejects it too (%s): drop the mark", stricter, why)
		case validatorOK && stricter != "":
			t.Errorf("row is marked stricter (%q) but Validate accepts it", stricter)
		}
	}

	for _, c := range defaultCorpus {
		t.Run(fmt.Sprintf("%s/%.40q", c.decl, c.lit), func(t *testing.T) {
			src, _, _ := defaultSchema(c.decl, writtenLiteral(t, c.lit))
			check(t, src, c.stricter)
		})
	}
	for _, c := range keywordCorpus {
		t.Run(fmt.Sprintf("%s/default %s", c.decl, c.keyword), func(t *testing.T) {
			src, _, _ := defaultSchema(c.decl, c.keyword)
			check(t, src, c.stricter)
		})
	}
}

// truncate keeps a failure message readable when the row is a 131073-digit
// number.
func truncate(s string) string {
	const max = 400
	if len(s) <= max {
		return s
	}
	return s[:max/2] + fmt.Sprintf(" ...[%d bytes elided]... ", len(s)-max) + strings.TrimSpace(s[len(s)-max/2:])
}

// fieldNamed returns e's field called name; the corpus schemas always have one.
func fieldNamed(e *ir.Entity, name string) *ir.Field {
	for _, f := range e.Fields {
		if f.Name.Value == name {
			return f
		}
	}
	panic("fieldNamed: no field " + name) // a test helper; the corpus schemas always declare "c"
}
