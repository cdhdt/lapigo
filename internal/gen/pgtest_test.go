package gen

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/cdhdt/lapigo/internal/ddl"
)

// This file is the Postgres bench of the generated store (spec §8's store
// tier, step 7 of the build order, issue #28).
//
// The generated store is exercised, not read: a fixture's output is written
// into a temporary module, drivers -- ordinary Go tests, kept in the
// repository as testdata/drivers/<fixture>/<package>/*_test.go.txt -- are
// dropped beside it in package store, and `go test` runs there against a real
// Postgres. A driver is in package, so it can reach the unexported scan
// functions and sqlBuilder; and it is a .go.txt because a .go file under
// testdata/ would be rewritten, import resolution and all, by `make fmt`'s
// goimports (golden_test.go's goldenSuffix says why that matters).
//
// The tests that start this machinery are in the generator's own package and
// need the database the rest of the repository's tests use
// (LAPIGO_TEST_DATABASE_URL). Each creates a schema of its own and drops it
// afterwards, because `go test ./...` runs packages in parallel and
// internal/ddl's apply tier is applying fixtures into the same database.

// databaseURLVar is the environment variable that names the test database,
// the one .github/workflows/ci.yml provisions a postgres:17 service for.
const databaseURLVar = "LAPIGO_TEST_DATABASE_URL"

// genTestURLVar is the variable the drivers read their connection URL from.
// The parent test sets it (runGeneratedTests's Env); a driver that finds it
// unset fails, because a driver that skipped would report a green run that
// proved nothing.
const genTestURLVar = "LAPIGO_GEN_TEST_URL"

// driverSuffix is what a driver file carries on top of its Go name.
const driverSuffix = ".txt"

// moduleMarker is what a driver carries where the generated module's path
// goes ("__MODULE__/internal/gen/model"): the path is only known once a
// fixture and a module path are chosen.
const moduleMarker = "__MODULE__"

// requireTestDatabase returns the test database URL, or ends the test when
// there is none.
//
// The rule is internal/ddl/apply_test.go's: skip only where there is no
// database to reach, fail where one was promised. A skip prints nothing under
// `go test ./...`, so if the variable ever stopped reaching the test process
// in CI -- the env block edited, the service renamed -- skipping would leave
// the pipeline green while proving nothing. GitHub Actions always sets
// CI=true.
func requireTestDatabase(t *testing.T) string {
	t.Helper()

	dbURL := os.Getenv(databaseURLVar)
	if dbURL != "" {
		return dbURL
	}
	if os.Getenv("CI") != "" {
		t.Fatalf("%s is unset in CI: the store's Postgres tier would skip silently and the pipeline would stay green", databaseURLVar)
	}
	t.Skipf("%s not set; the store's Postgres tier needs a real Postgres", databaseURLVar)
	return ""
}

// maxSchemaNameBytes is Postgres's identifier limit (NAMEDATALEN - 1).
const maxSchemaNameBytes = 63

// maxSchemaPrefixBytes is what is left of Postgres's limit once
// uniqueSchemaName has appended its 17 bytes.
const maxSchemaPrefixBytes = maxSchemaNameBytes - schemaSuffixBytes

// schemaPrefixFor returns the part of a throwaway schema's name that the
// fixture decides: "lapigo_gen_<fixture>_<suffix>", lower-cased and reduced to
// [a-z0-9_]. It is a prefix, not a name: applyFixtureDDL gives it to
// uniqueSchemaName, which adds the per-run suffix. A prefix that would leave
// no room for that suffix is cut and given a hash of the full text, so that
// two long prefixes stay distinct.
func schemaPrefixFor(fixture, suffix string) string {
	clean := func(s string) string {
		var b strings.Builder
		for _, r := range strings.ToLower(s) {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' {
				b.WriteRune(r)
			} else {
				b.WriteByte('_')
			}
		}
		return b.String()
	}
	name := "lapigo_gen_" + clean(fixture) + "_" + clean(suffix)
	if len(name) <= maxSchemaPrefixBytes {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	tag := hex.EncodeToString(sum[:4])
	return name[:maxSchemaPrefixBytes-len(tag)-1] + "_" + tag
}

// applyFixtureDDL creates a schema named schemaPrefixFor(fixture, suffix)
// plus a random suffix, applies the fixture's migration (ddl.Emit) into it,
// drops the schema when the test ends, and returns dbURL with search_path set
// to it, so that every connection a driver opens sees exactly the fixture's
// tables.
//
// The name is unique to the call, as in the other Postgres tiers: a name
// fixed per fixture made two runs against one database drop each other's
// schema in the middle of a migration or an INSERT (issue #93). The statements
// are built by schemaResetSQL and schemaDropSQL, which refuse a name
// uniqueSchemaName did not return. A schema left behind by a run that was
// killed stays: nothing else reuses its name.
func applyFixtureDDL(t *testing.T, dbURL, fixture, suffix string) string {
	t.Helper()

	schema := uniqueSchemaName(t, schemaPrefixFor(fixture, suffix))
	resetSQL := schemaResetSQL(t, schema)
	dropSQL := schemaDropSQL(t, schema)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	// Cleanups run LIFO: the drop registered second runs before this close.
	t.Cleanup(func() { _ = conn.Close(context.Background()) })

	if _, err := conn.Exec(ctx, resetSQL); err != nil {
		t.Fatalf("preparing schema %s: %v", schema, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := conn.Exec(ctx, dropSQL); err != nil {
			t.Errorf("dropping schema %s: %v", schema, err)
		}
	})

	migration := ddl.Emit(loadFixture(t, fixture))
	if _, err := conn.Exec(ctx, string(migration)); err != nil {
		t.Fatalf("the migration of fixture %s was rejected by the server: %v\n--- applied SQL ---\n%s",
			fixture, err, strings.TrimSpace(string(migration)))
	}

	u, err := url.Parse(dbURL)
	if err != nil {
		t.Fatalf("%s is not a URL, so a search_path cannot be added to it: %v", databaseURLVar, err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

// generatedRun describes one `go test` of a fixture's generated package.
type generatedRun struct {
	// Fixture is the golden case whose output is generated ("full",
	// "store_shapes").
	Fixture string
	// Package is the generated package the drivers are placed in and tested
	// ("store").
	Package string
	// Drivers are globs, relative to testdata/drivers/<Fixture>/<Package>/,
	// of the driver files to copy. helpers_test.go.txt is always included.
	Drivers []string
	// Run is the value of -run; empty runs everything.
	Run string
	// Env is added to the process environment, after the defaults below, so
	// that an entry here wins over one of them.
	Env []string
	// Args are further arguments to `go test`, e.g. "-fuzz", "FuzzX".
	Args []string
}

// driverHelpers is the one driver every run includes: the connection and
// recording helpers the others build on.
const driverHelpers = "helpers_test.go.txt"

// perfDriver is the §8.1 driver (store_perf_test.go): it seeds 500 000 rows.
const perfDriver = "perf_test.go" + driverSuffix

// optInDrivers are the drivers a glob never selects: a run gets one only by
// naming it, file name and all. TestGeneratedStore_Postgres runs "every
// driver", and a driver that costs half a minute does not belong in that run;
// nor can it skip itself there, because checkDriverOutput counts a skip as a
// failure.
var optInDrivers = map[string]bool{perfDriver: true}

// defaultDriverTZ is the zone the driver process runs in unless a run says
// otherwise. It is not UTC on purpose: pgx scans timestamptz into time.Local,
// so on a host whose zone is UTC (CI's) a store that forgot to normalise to
// UTC would pass every assertion. The drivers check the precondition too.
const defaultDriverTZ = "America/New_York"

// runGeneratedTests generates r.Fixture into a temporary module, copies the
// selected drivers into r.Package's directory (without their ".txt", with
// __MODULE__ replaced by the fixture's module path), runs `go test -count=1
// -v` there and returns its combined output. It fails the test if the run
// fails, if no driver test passed, or if one was skipped.
//
// The environment is the compile tier's: GOFLAGS=-mod=mod, because the copied
// go.mod carries requires the generated packages do not all use, and
// GOPROXY=off, because a test whose result depends on the network is not a
// test of this repository.
func runGeneratedTests(t *testing.T, r generatedRun) string {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping a generated-module test under -short: it shells out to `go test`")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("no go toolchain on PATH: %v", err)
	}

	modulePath := compileModule + "/" + r.Fixture
	dir := t.TempDir()
	writeTempModule(t, dir)

	files, err := Generate(loadFixture(t, r.Fixture), modulePath)
	if err != nil {
		t.Fatalf("Generate %s: %v", r.Fixture, err)
	}
	for p, src := range files {
		dst := filepath.Join(dir, r.Fixture, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, src, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	pkgDir := filepath.Join(dir, r.Fixture, filepath.FromSlash(genRoot), r.Package)
	for _, name := range driverFilesFor(t, r) {
		src, err := os.ReadFile(filepath.Join(driverDir(r.Fixture, r.Package), name))
		if err != nil {
			t.Fatal(err)
		}
		// Replaced as text, not through fmt.Sprintf: a driver is Go source
		// full of format verbs of its own.
		src = []byte(strings.ReplaceAll(string(src), moduleMarker, modulePath))
		if err := os.WriteFile(filepath.Join(pkgDir, strings.TrimSuffix(name, driverSuffix)), src, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	args := []string{"test", "-count=1", "-v"}
	if r.Run != "" {
		args = append(args, "-run", r.Run)
	}
	args = append(args, r.Args...)
	args = append(args, "./"+r.Fixture+"/"+genRoot+"/"+r.Package+"/")

	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "TZ="+defaultDriverTZ)
	cmd.Env = append(cmd.Env, r.Env...)

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the generated %s package fails its drivers: %v\n%s", r.Package, err, out)
	}
	if err := checkDriverOutput(string(out)); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return string(out)
}

// checkDriverOutput judges the output of a driver run that exited 0. A run
// can exit 0 having proved nothing: a driver whose tests are all skipped, or a
// -run pattern that matches none. Both are failures here.
func checkDriverOutput(out string) error {
	passed := 0
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "--- PASS: "):
			passed++
		case strings.HasPrefix(strings.TrimLeft(line, " "), "--- SKIP: "):
			return fmt.Errorf("a driver test was skipped: %s", strings.TrimSpace(line))
		}
	}
	if passed == 0 {
		return errors.New("the drivers ran no test to a pass")
	}
	return nil
}

// driverDir is where a fixture's drivers for pkg live.
func driverDir(fixture, pkg string) string {
	return filepath.Join("testdata", "drivers", fixture, pkg)
}

// driverFilesFor expands r's globs into driver file names, helpers first and
// then the rest in name order, without repeats. A glob that matches nothing
// is an error: it is a typo, and a typo would otherwise run fewer drivers
// and say nothing.
func driverFilesFor(t *testing.T, r generatedRun) []string {
	t.Helper()

	seen := map[string]bool{driverHelpers: true}
	names := []string{driverHelpers}
	var rest []string
	for _, pattern := range r.Drivers {
		matches, err := filepath.Glob(filepath.Join(driverDir(r.Fixture, r.Package), pattern))
		if err != nil {
			t.Fatalf("driver glob %q: %v", pattern, err)
		}
		if len(matches) == 0 {
			t.Fatalf("driver glob %q matches nothing under %s", pattern, driverDir(r.Fixture, r.Package))
		}
		for _, m := range matches {
			name := filepath.Base(m)
			if !strings.HasSuffix(name, "_test.go"+driverSuffix) {
				t.Fatalf("driver %s does not end in _test.go%s", m, driverSuffix)
			}
			if optInDrivers[name] && pattern != name {
				continue
			}
			if !seen[name] {
				seen[name] = true
				rest = append(rest, name)
			}
		}
	}
	sort.Strings(rest)
	return append(names, rest...)
}

// driverFixtures returns the fixtures that have drivers for pkg, sorted.
func driverFixtures(t *testing.T, pkg string) []string {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join("testdata", "drivers"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		matches, err := filepath.Glob(filepath.Join(driverDir(e.Name(), pkg), "*_test.go"+driverSuffix))
		if err != nil {
			t.Fatal(err)
		}
		if len(matches) != 0 {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// TestGeneratedStore_Postgres runs, for every fixture that has drivers, all of
// the store's drivers against a Postgres holding that fixture's schema.
//
// Everything else in this package reads bytes: a golden file proves the
// generator emits the text someone reviewed, and the compile tier proves it
// type-checks. Neither can tell whether Get returns the row that is there,
// whether a unique violation is a conflict, or whether a transaction rolls
// back, which is what this is for.
func TestGeneratedStore_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the store's Postgres tier under -short: it shells out to `go test`")
	}
	dbURL := requireTestDatabase(t)

	fixtures := driverFixtures(t, packageStore)
	if len(fixtures) == 0 {
		t.Fatal("no fixture has drivers for the store: testdata/drivers/<fixture>/store/*_test.go.txt is missing")
	}
	for _, fixture := range fixtures {
		t.Run(fixture, func(t *testing.T) {
			runURL := applyFixtureDDL(t, dbURL, fixture, "store")
			out := runGeneratedTests(t, generatedRun{
				Fixture: fixture,
				Package: packageStore,
				Drivers: []string{"*_test.go" + driverSuffix},
				Env:     []string{genTestURLVar + "=" + runURL},
			})
			t.Logf("go test in the generated module:\n%s", out)
		})
	}
}

// TestCheckDriverOutput pins the two ways a driver run that exited 0 is still
// a failure, and the one way it is not.
func TestCheckDriverOutput(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want string // the error text; empty means no error
	}{
		{
			name: "one pass",
			out:  "=== RUN   TestA\n--- PASS: TestA (0.00s)\nPASS\nok  \tx\t0.1s\n",
		},
		{
			name: "no test at all",
			out:  "testing: warning: no tests to run\nPASS\nok  \tx\t0.1s [no tests to run]\n",
			want: "the drivers ran no test to a pass",
		},
		{
			name: "a skipped test beside a passing one",
			out:  "--- PASS: TestA (0.00s)\n--- SKIP: TestB (0.00s)\nPASS\n",
			want: "a driver test was skipped: --- SKIP: TestB (0.00s)",
		},
		{
			name: "a skipped subtest",
			out:  "--- PASS: TestA (0.00s)\n    --- SKIP: TestA/b (0.00s)\nPASS\n",
			want: "a driver test was skipped: --- SKIP: TestA/b (0.00s)",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkDriverOutput(c.out)
			switch {
			case c.want == "" && err != nil:
				t.Errorf("checkDriverOutput = %v, want nil", err)
			case c.want != "" && err == nil:
				t.Errorf("checkDriverOutput = nil, want %q", c.want)
			case c.want != "" && err.Error() != c.want:
				t.Errorf("checkDriverOutput = %q, want %q", err.Error(), c.want)
			}
		})
	}
}

// TestSchemaPrefixFor pins the part of the throwaway schema's name that the
// fixture decides: its shape, the cleaning of characters Postgres would need
// quoted, and the cut that keeps two long prefixes apart and leaves room for
// the 17 bytes uniqueSchemaName appends. The hashes are sha256 of the whole
// cleaned name, computed outside this code.
func TestSchemaPrefixFor(t *testing.T) {
	cases := []struct{ fixture, suffix, want string }{
		{"full", "store", "lapigo_gen_full_store"},
		{"store_shapes", "Core", "lapigo_gen_store_shapes_core"},
		{"a-b", "x.y", "lapigo_gen_a_b_x_y"},
		// 46 bytes: the longest prefix that is kept whole.
		{"fixture", strings.Repeat("a", 27), "lapigo_gen_fixture_aaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		// 47 bytes: one too many, so it is cut and given a hash of the whole.
		{"fixture", strings.Repeat("a", 28), "lapigo_gen_fixture_aaaaaaaaaaaaaaaaaa_e19ef1b4"},
		{"fixture", strings.Repeat("a", 80) + "1", "lapigo_gen_fixture_aaaaaaaaaaaaaaaaaa_51fdadc0"},
		{"fixture", strings.Repeat("a", 80) + "2", "lapigo_gen_fixture_aaaaaaaaaaaaaaaaaa_e4ab232a"},
	}
	for _, c := range cases {
		got := schemaPrefixFor(c.fixture, c.suffix)
		if got != c.want {
			t.Errorf("schemaPrefixFor(%q, %q) = %q, want %q", c.fixture, c.suffix, got, c.want)
		}
		// uniqueSchemaName fails the test when the prefix leaves no room for
		// its 17 bytes, so reaching the comparison already proves it fits.
		if full := uniqueSchemaName(t, got); len(full) != len(got)+schemaSuffixBytes {
			t.Errorf("uniqueSchemaName(%q) = %q, want %d bytes", got, full, len(got)+schemaSuffixBytes)
		}
	}
}

// TestApplyFixtureDDL_SchemaIsPerCall holds applyFixtureDDL to the rule of
// issue #93: two calls for the same fixture, as two runs of this package
// against one database make, must not share a schema. Before the fix the
// second call dropped the first one's schema and both returned the same
// search_path, so two concurrent `go test` of this package failed with
// `duplicate key value violates unique constraint "pg_namespace_nspname_index"`
// or `relation "kindeds" does not exist`.
//
// The test pins three things on the real database: each search_path is
// "lapigo_gen_full_store_" plus 16 hex characters, the two differ, and the
// first schema still holds its two tables after the second call.
func TestApplyFixtureDDL_SchemaIsPerCall(t *testing.T) {
	dbURL := requireTestDatabase(t)

	first := applyFixtureDDL(t, dbURL, "full", "store")
	second := applyFixtureDDL(t, dbURL, "full", "store")

	re := regexp.MustCompile(`^lapigo_gen_full_store_[0-9a-f]{16}$`)
	var schemas [2]string
	for i, raw := range []string{first, second} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatalf("applyFixtureDDL returned %q, which is not a URL: %v", raw, err)
		}
		schemas[i] = u.Query().Get("search_path")
		if !re.MatchString(schemas[i]) {
			t.Errorf("call %d: search_path = %q, want it to match %s", i+1, schemas[i], re)
		}
	}
	if schemas[0] == schemas[1] {
		t.Fatalf("two calls share the schema %q: concurrent runs would drop each other's tables", schemas[0])
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	for i, schema := range schemas {
		rows, err := conn.Query(ctx,
			`SELECT table_name FROM information_schema.tables WHERE table_schema = $1 ORDER BY table_name`, schema)
		if err != nil {
			t.Fatalf("listing the tables of %s: %v", schema, err)
		}
		var tables []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatalf("scanning a table name: %v", err)
			}
			tables = append(tables, name)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatalf("listing the tables of %s: %v", schema, err)
		}
		if got, want := strings.Join(tables, ","), "articles,users"; got != want {
			t.Errorf("call %d: schema %s holds tables %q, want %q", i+1, schema, got, want)
		}
	}
}
