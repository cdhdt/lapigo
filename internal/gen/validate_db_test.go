package gen

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/cdhdt/lapigo/internal/ddl"
)

// lengthHarnessSrc is a hand-written program that Validates, one per
// command-line argument, a WidgetCreateInput whose name is that argument and
// whose every other mandatory member is valid, and prints one line per
// argument: "accepted" or "rejected". %[1]s is the generated model package's
// import path (runGeneratedHarness).
//
// It reports a verdict only, never the message: whether Validate and the
// database agree is the question, and the message text is pinned by
// TestGeneratedValidate_Runs.
const lengthHarnessSrc = `package main

import (
	"encoding/json"
	"fmt"
	"os"

	"%[1]s"
)

func main() {
	for _, name := range os.Args[1:] {
		body, err := json.Marshal(map[string]string{"name": name, "status": "draft", "code": "c"})
		if err != nil {
			panic(err)
		}
		var in model.WidgetCreateInput
		if err := json.Unmarshal(body, &in); err != nil {
			panic(err)
		}
		if err := in.Validate(); err != nil {
			fmt.Println("rejected")
		} else {
			fmt.Println("accepted")
		}
	}
}
`

// TestGeneratedValidate_MaxAgreesWithPostgres is the tier that makes the
// agreement between Validate and the database an observed fact instead of a
// claim in two doc comments. Spec §3.1 says the Go half of `max:` exists so
// a client never discovers the mismatch as an unmapped 500 (spec §6.7), which
// holds only if the two refuse exactly the same strings: internal/ddl emits
// varchar(n), which Postgres measures in CHARACTERS, and an earlier
// revision's Validate measured bytes, so `{"name":"ééééé"}` against `max: 5`
// was refused by Validate and accepted by Postgres.
//
// Each input goes through the real generated Validate (a `go run` of
// lengthHarnessSrc, so the template under test is the one that ships) and
// through a real INSERT into the table internal/ddl emits for the same
// schema. Both verdicts are compared to each other AND to a literal, because
// two verdicts that are equal and both wrong would still pass the first
// comparison alone.
//
// The connection string comes from LAPIGO_TEST_DATABASE_URL, as in
// internal/ddl's apply tier; unset means a skip locally and a failure under
// CI, for the reason that test's own comment gives.
func TestGeneratedValidate_MaxAgreesWithPostgres(t *testing.T) {
	url := os.Getenv("LAPIGO_TEST_DATABASE_URL")
	if url == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("LAPIGO_TEST_DATABASE_URL is unset in CI: the database tier " +
				"would skip silently and the pipeline would stay green")
		}
		t.Skip("LAPIGO_TEST_DATABASE_URL not set; this tier needs a real Postgres")
	}
	if testing.Short() {
		t.Skip("skipping: it shells out to `go run`")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("no go toolchain on PATH: %v", err)
	}

	// name has max: 5. Each case is five or six characters, in a different
	// width: ASCII (1 byte each), accented (2), CJK (3) and an emoji outside
	// the BMP (4).
	cases := []struct {
		label string
		name  string
		want  string
	}{
		{"ASCII, 5 characters", "abcde", "accepted"},
		{"ASCII, 6 characters", "abcdef", "rejected"},
		{"accented, 5 characters (10 bytes)", "ééééé", "accepted"},
		{"accented, 6 characters (12 bytes)", "éééééé", "rejected"},
		{"CJK, 5 characters (15 bytes)", "日本語日本", "accepted"},
		{"CJK, 6 characters (18 bytes)", "日本語日本語", "rejected"},
		{"emoji, 5 characters (20 bytes)", "😀😀😀😀😀", "accepted"},
		{"emoji, 6 characters (24 bytes)", "😀😀😀😀😀😀", "rejected"},
	}

	schema := validateRunSchema(t)
	names := make([]string, len(cases))
	for i, c := range cases {
		names[i] = c.name
	}
	transcript := strings.Split(strings.TrimSuffix(string(runGeneratedHarness(t, schema, lengthHarnessSrc, names...)), "\n"), "\n")
	if len(transcript) != len(cases) {
		t.Fatalf("the harness printed %d verdicts for %d inputs:\n%s", len(transcript), len(cases), strings.Join(transcript, "\n"))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })

	const pgSchema = "lapigo_validate_max"
	if _, err := conn.Exec(ctx, fmt.Sprintf(
		`DROP SCHEMA IF EXISTS %[1]s CASCADE; CREATE SCHEMA %[1]s; SET search_path TO %[1]s;`, pgSchema)); err != nil {
		t.Fatalf("preparing fresh schema: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+pgSchema+" CASCADE"); err != nil {
			t.Errorf("dropping schema after test: %v", err)
		}
	})
	if _, err := conn.Exec(ctx, string(ddl.Emit(schema))); err != nil {
		t.Fatalf("the emitted SQL was rejected by the server: %v", err)
	}

	for i, c := range cases {
		_, err := conn.Exec(ctx,
			`INSERT INTO widgets (id, name, status, category, code, label, mode) VALUES (gen_random_uuid(), $1, 'draft', 'general', 'c', 'x', 'auto')`, c.name)
		var db string
		var pgErr *pgconn.PgError
		switch {
		case err == nil:
			db = "accepted"
		case errors.As(err, &pgErr) && pgErr.Code == "22001":
			// string_data_right_truncation: the varchar(n) limit.
			db = "rejected"
		default:
			t.Fatalf("%s: INSERT failed for a reason other than the length limit: %v", c.label, err)
		}

		if got := transcript[i]; got != db {
			t.Errorf("%s: Validate says %q, Postgres says %q -- they must agree on every string", c.label, got, db)
		}
		if db != c.want {
			t.Errorf("%s: Postgres says %q, want %q", c.label, db, c.want)
		}
	}
}
