package gen

import (
	"context"
	"encoding/json"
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
	"github.com/cdhdt/lapigo/internal/ir"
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

// requireValidateDB returns LAPIGO_TEST_DATABASE_URL, or skips the test --
// locally -- when the database tier cannot run: no URL, -short, or no go
// toolchain for the harness. Unset in CI is a failure, for the reason
// internal/ddl's apply tier gives: a tier that skips silently keeps a
// pipeline green while testing nothing.
func requireValidateDB(t *testing.T) string {
	t.Helper()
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
	return url
}

// freshValidateSchema connects to url, creates an empty Postgres schema named
// after prefix plus a random suffix (so two runs against one database never
// share one, issue #93), applies the DDL internal/ddl emits for schema into
// it, and returns the connection with its search_path pointing there. The
// schema is dropped when the test ends.
func freshValidateSchema(t *testing.T, url, prefix string, schema *ir.Schema) (context.Context, *pgx.Conn) {
	t.Helper()
	pgSchema := uniqueSchemaName(t, prefix)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })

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
	return ctx, conn
}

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
	url := requireValidateDB(t)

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

	ctx, conn := freshValidateSchema(t, url, "lapigo_validate_max", schema)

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

// validateDBTable describes what one entity's INSERT names, in a fixed order,
// with the value a valid row carries there; nullable columns not listed stay
// NULL. The column under test replaces its entry. jsonCols are the columns
// whose value is a document, passed to the driver as is; every other column
// is a JSON string, decoded to a Go string first.
type validateDBTable struct {
	insert   string
	columns  []string
	base     map[string]string
	jsonCols map[string]bool
}

// validateDBTables is keyed by entity name: "widget" has one column of each
// text-carrying type, and "gadget" the two required json shapes.
var validateDBTables = map[string]validateDBTable{
	"widget": {
		insert: `INSERT INTO widgets (id, name, status, category, code, label, mode, note, body, meta) ` +
			`VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		columns: []string{"name", "status", "category", "code", "label", "mode", "note", "body", "meta"},
		base: map[string]string{
			"name":     `"ok"`,
			"status":   `"draft"`,
			"category": `"general"`,
			"code":     `"c"`,
			"label":    `"x"`,
			"mode":     `"auto"`,
		},
		jsonCols: map[string]bool{"meta": true},
	},
	"gadget": {
		insert:   `INSERT INTO gadgets (id, doc, extra) VALUES (gen_random_uuid(), $1, $2)`,
		columns:  []string{"doc", "extra"},
		base:     map[string]string{"doc": `{}`, "extra": `{}`},
		jsonCols: map[string]bool{"doc": true, "extra": true},
	},
}

// validateDBEntity names the entity of a test case: "" means widget.
func validateDBEntity(entity string) string {
	if entity == "" {
		return "widget"
	}
	return entity
}

// insertValidateRow INSERTs one row of entity whose column is raw (a JSON
// value for a json column, a JSON string for every other) and every other
// column the valid base value, and returns the SQLSTATE Postgres refused it
// with, or "" when it stored the row. Anything that is not a database error
// fails the test: the driver refusing to send the value would prove nothing
// about Postgres.
func insertValidateRow(t *testing.T, ctx context.Context, conn *pgx.Conn, entity, column, raw, label string) (string, error) {
	t.Helper()
	tb := validateDBTables[entity]
	args := make([]any, len(tb.columns))
	for j, col := range tb.columns {
		val, ok := tb.base[col]
		if col == column {
			val, ok = raw, true
		}
		switch {
		case !ok:
			args[j] = nil
		case tb.jsonCols[col]:
			args[j] = json.RawMessage(val)
		default:
			var s string
			if err := json.Unmarshal([]byte(val), &s); err != nil {
				t.Fatalf("%s: decoding the %s value: %v", label, col, err)
			}
			args[j] = s
		}
	}

	_, err := conn.Exec(ctx, tb.insert, args...)
	var pgErr *pgconn.PgError
	switch {
	case err == nil:
		return "", nil
	case errors.As(err, &pgErr):
		return pgErr.Code, err
	default:
		t.Fatalf("%s: INSERT failed with something that is not a database error: %v", label, err)
		return "", err
	}
}

// nulHarnessSrc is a hand-written program that Validates, one per
// command-line argument, a WidgetCreateInput or GadgetCreateInput decoded
// from that argument -- "widget:" or "gadget:" followed by a complete JSON
// request body -- and prints one line per argument: "accepted" or
// "rejected". %[1]s is the generated model package's import path
// (runGeneratedHarness).
//
// It reports a verdict only, never the message: whether Validate and the
// database agree is the question, and the message text is pinned by
// TestGeneratedValidate_Runs.
const nulHarnessSrc = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"%[1]s"
)

func main() {
	for _, arg := range os.Args[1:] {
		entity, body, _ := strings.Cut(arg, ":")
		var in interface{ Validate() error }
		switch entity {
		case "widget":
			in = new(model.WidgetCreateInput)
		case "gadget":
			in = new(model.GadgetCreateInput)
		default:
			panic("unknown entity " + entity)
		}
		if err := json.Unmarshal([]byte(body), in); err != nil {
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

// TestGeneratedValidate_NULAgreesWithPostgres is issue #67's boundary test:
// the generated Validate refuses a NUL exactly where Postgres does. A NUL in a
// text-carrying column is SQLSTATE 22021 (invalid byte sequence for encoding
// "UTF8": 0x00), and a `\u0000` escape inside a jsonb document -- in a string
// value or an object key -- is 22P05 (unsupported Unicode escape sequence).
// Neither is mapped by spec §6.7, so a request Validate lets through would be
// a 500 for what is plainly a client error.
//
// Each case is one value for one column. The value goes through the real
// generated Validate (a `go run` of nulHarnessSrc over a request body that is
// otherwise valid) and through a real parameterised INSERT into the table
// internal/ddl emits for the same schema; the INSERT's SQLSTATE is compared to
// a literal, and the two verdicts to each other AND to a literal, because two
// verdicts that are equal and both wrong would pass the first comparison
// alone. The accepted cases are as load-bearing as the rejected ones: an
// escaped backslash followed by "u0000" is five ordinary characters, and a
// Validate that refused it would refuse a legitimate document that Postgres
// stores without complaint.
//
// A column Validate does not check would fail here as "Validate accepted,
// Postgres rejected": every text-carrying column of validateRunSchema has a
// case.
func TestGeneratedValidate_NULAgreesWithPostgres(t *testing.T) {
	url := requireValidateDB(t)

	const (
		verdictAccepted = "accepted"
		verdictRejected = "rejected"
	)
	// raw is the column's JSON value as it appears in the request body. A
	// NUL is written as the six characters \u0000, the only form JSON allows.
	cases := []struct {
		label    string
		entity   string // "" means widget; "gadget" is the entity with a required json and a required json with a default
		column   string
		raw      string
		verdict  string
		sqlstate string // "" when Postgres accepts the value
	}{
		{"string with a max, NUL in the middle", "", "name", `"a\u0000b"`, verdictRejected, "22021"},
		{"string with a max, over the max and NUL", "", "name", `"toolong\u0000"`, verdictRejected, "22021"},
		{"string with no max, NUL at the end", "", "code", `"c\u0000"`, verdictRejected, "22021"},
		{"string with a default, NUL alone", "", "category", `"\u0000"`, verdictRejected, "22021"},
		{"string with a default and a max, NUL at the start", "", "label", `"\u0000a"`, verdictRejected, "22021"},
		{"optional string with a max", "", "note", `"a\u0000"`, verdictRejected, "22021"},
		{"text", "", "body", `"line one\u0000line two"`, verdictRejected, "22021"},
		{"text, a backslash then u0000 is five ordinary characters", "", "body", `"a\\u0000b"`, verdictAccepted, ""},
		{"text, other control characters are accepted", "", "body", `"a\u0001\u001f\n\tb"`, verdictAccepted, ""},
		{"json, NUL in a string value", "", "meta", `{"a":"x\u0000y"}`, verdictRejected, "22P05"},
		{"json, NUL in an object key", "", "meta", `{"x\u0000y":1}`, verdictRejected, "22P05"},
		{"json, NUL in a string nested in arrays and objects", "", "meta", `[{"a":["ok","\u0000"]}]`, verdictRejected, "22P05"},
		{"json, NUL in a top-level string", "", "meta", `"\u0000"`, verdictRejected, "22P05"},
		{"json, a backslash then u0000 is five ordinary characters", "", "meta", `{"a":"x\\u0000y"}`, verdictAccepted, ""},
		{"json, other control escapes and plain values are accepted", "", "meta", `{"a":"\u0001\n","b":[1,2.5,true,null]}`, verdictAccepted, ""},
		{"json, an out-of-range number does not hide a later NUL in a value", "", "meta", `{"a":1e400,"b":"\u0000"}`, verdictRejected, "22P05"},
		{"json, an out-of-range negative number does not hide a later NUL in a key", "", "meta", `[-1e309,{"k\u0000":1}]`, verdictRejected, "22P05"},
		{"json, an out-of-range number alone is accepted", "", "meta", `{"a":1e400}`, verdictAccepted, ""},
		{"required json, NUL in a string value", "gadget", "doc", `{"a":"x\u0000y"}`, verdictRejected, "22P05"},
		{"required json, NUL in an object key", "gadget", "doc", `{"x\u0000y":1}`, verdictRejected, "22P05"},
		{"required json, NUL after an out-of-range number", "gadget", "doc", `[1e400,"\u0000"]`, verdictRejected, "22P05"},
		{"required json, a backslash then u0000 is five ordinary characters", "gadget", "doc", `{"a":"x\\u0000y"}`, verdictAccepted, ""},
		{"required json with a default, NUL in a string value", "gadget", "extra", `{"a":"\u0000"}`, verdictRejected, "22P05"},
		{"required json with a default, NUL in an object key", "gadget", "extra", `{"\u0000":1}`, verdictRejected, "22P05"},
		{"required json with a default, NUL after an out-of-range number", "gadget", "extra", `[-1e309,"\u0000"]`, verdictRejected, "22P05"},
		{"required json with a default, a plain document is accepted", "gadget", "extra", `{"a":[1,"b"]}`, verdictAccepted, ""},
	}

	bodies := make([]string, len(cases))
	for i, c := range cases {
		tb := validateDBTables[validateDBEntity(c.entity)]
		fields := map[string]json.RawMessage{}
		for k, v := range tb.base {
			fields[k] = json.RawMessage(v)
		}
		fields[c.column] = json.RawMessage(c.raw)
		b, err := json.Marshal(fields)
		if err != nil {
			t.Fatalf("%s: building the request body: %v", c.label, err)
		}
		bodies[i] = validateDBEntity(c.entity) + ":" + string(b)
	}

	schema := validateRunSchema(t)
	transcript := strings.Split(strings.TrimSuffix(string(runGeneratedHarness(t, schema, nulHarnessSrc, bodies...)), "\n"), "\n")
	if len(transcript) != len(cases) {
		t.Fatalf("the harness printed %d verdicts for %d inputs:\n%s", len(transcript), len(cases), strings.Join(transcript, "\n"))
	}

	ctx, conn := freshValidateSchema(t, url, "lapigo_validate_nul", schema)

	for i, c := range cases {
		gotCode, err := insertValidateRow(t, ctx, conn, validateDBEntity(c.entity), c.column, c.raw, c.label)
		db := verdictAccepted
		if gotCode != "" {
			db = verdictRejected
		}

		if gotCode != c.sqlstate {
			t.Errorf("%s: Postgres SQLSTATE = %q, want %q (%v)", c.label, gotCode, c.sqlstate, err)
		}
		if got := transcript[i]; got != db {
			t.Errorf("%s: Validate says %q, Postgres says %q -- they must agree on every value", c.label, got, db)
		}
		if db != c.verdict {
			t.Errorf("%s: Postgres says %q, want %q", c.label, db, c.verdict)
		}
	}
}
