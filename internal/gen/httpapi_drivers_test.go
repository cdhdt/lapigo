package gen

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// This file is the bench of the generated httpapi package (spec §8, step 8 of
// the build order, issue #29). It reuses the store's machinery -- a fixture's
// output written into a temporary module, drivers dropped beside it as
// ordinary Go tests, `go test` run there (pgtest_test.go) -- and adds the one
// thing httpapi needs that the store does not: two kinds of driver.
//
//   - *_nodb_test.go.txt need no database. The value parsers, the body walk,
//     the envelope and the router are pure functions of the request, and a
//     test of them that needed Postgres would be a test that did not run on a
//     machine without one. They are run by TestGeneratedHTTPAPI_NoDB, which
//     asks for no database and sets no connection URL.
//   - *_pg_test.go.txt run the handlers against a real Postgres holding the
//     fixture's schema. They are run by TestGeneratedHTTPAPI_Postgres, which
//     fails, never skips, where a database was promised.
//
// helpers_test.go.txt is copied into both runs (driverHelpers); it opens a
// connection only when a test asks for one, so it is harmless without a
// database.

// Driver kinds: the part of a driver's name, before "_test.go.txt", that says
// what it needs.
const (
	httpapiNoDBDrivers = "*_nodb_test.go" + driverSuffix
	httpapiPGDrivers   = "*_pg_test.go" + driverSuffix
)

// httpapiDriverFixtures returns the fixtures that have at least one driver of
// the given glob for package httpapi, sorted.
func httpapiDriverFixtures(t *testing.T, glob string) []string {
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
		matches, err := filepath.Glob(filepath.Join(driverDir(e.Name(), packageHTTPAPI), glob))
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

// TestHTTPAPIDriverFixtures pins which fixtures carry which kind of httpapi
// driver. Each handler task adds its drivers to a fixture's directory; this is
// what shows a driver landed in the wrong one, or a fixture silently left out
// of a run.
func TestHTTPAPIDriverFixtures(t *testing.T) {
	if got, want := httpapiDriverFixtures(t, httpapiNoDBDrivers), []string{"full", "http_shapes"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fixtures with no-database httpapi drivers = %v, want %v", got, want)
	}
	if got, want := httpapiDriverFixtures(t, httpapiPGDrivers), []string{"full"}; !reflect.DeepEqual(got, want) {
		t.Errorf("fixtures with Postgres httpapi drivers = %v, want %v", got, want)
	}
}

// TestGeneratedHTTPAPI_NoDB runs, for every fixture that has them, the drivers
// that need no database. It does not call requireTestDatabase: it is the part
// of the httpapi tier that runs on a machine with no Postgres, and its run is
// given no connection URL, so a driver that reached for one fails.
func TestGeneratedHTTPAPI_NoDB(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the httpapi tier under -short: it shells out to `go test`")
	}

	fixtures := httpapiDriverFixtures(t, httpapiNoDBDrivers)
	if len(fixtures) == 0 {
		t.Fatal("no fixture has no-database drivers for httpapi: testdata/drivers/<fixture>/httpapi/*_nodb_test.go.txt is missing")
	}
	for _, fixture := range fixtures {
		t.Run(fixture, func(t *testing.T) {
			out := runGeneratedTests(t, generatedRun{
				Fixture: fixture,
				Package: packageHTTPAPI,
				Drivers: []string{httpapiNoDBDrivers},
				// The URL the outer environment may carry is emptied, so that
				// the run proves it needs none.
				Env: []string{genTestURLVar + "="},
			})
			t.Logf("go test in the generated module:\n%s", out)
		})
	}
}

// TestGeneratedHTTPAPI_Postgres runs, for every fixture that has them, the
// drivers that need a database, against a Postgres holding that fixture's
// schema (a throwaway schema of its own, created and dropped by
// applyFixtureDDL).
func TestGeneratedHTTPAPI_Postgres(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the httpapi Postgres tier under -short: it shells out to `go test`")
	}
	dbURL := requireTestDatabase(t)

	fixtures := httpapiDriverFixtures(t, httpapiPGDrivers)
	if len(fixtures) == 0 {
		t.Fatal("no fixture has Postgres drivers for httpapi: testdata/drivers/<fixture>/httpapi/*_pg_test.go.txt is missing")
	}
	for _, fixture := range fixtures {
		t.Run(fixture, func(t *testing.T) {
			runURL := applyFixtureDDL(t, dbURL, fixture, "httpapi")
			out := runGeneratedTests(t, generatedRun{
				Fixture: fixture,
				Package: packageHTTPAPI,
				Drivers: []string{httpapiPGDrivers},
				Env:     []string{genTestURLVar + "=" + runURL},
			})
			t.Logf("go test in the generated module:\n%s", out)
		})
	}
}

// TestHTTPAPIDrivers_AreNamedByKind: a driver whose name carries neither
// _nodb nor _pg is matched by no run, and a driver nothing runs is worse than
// no driver: it looks like coverage in a directory listing. helpers_test.go.txt
// is the one exception, copied into both.
func TestHTTPAPIDrivers_AreNamedByKind(t *testing.T) {
	matches, err := filepath.Glob(filepath.Join("testdata", "drivers", "*", packageHTTPAPI, "*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) == 0 {
		t.Fatal("no httpapi driver found: the glob is wrong, not the corpus")
	}
	for _, m := range matches {
		name := filepath.Base(m)
		switch {
		case name == driverHelpers,
			strings.HasSuffix(name, "_nodb_test.go"+driverSuffix),
			strings.HasSuffix(name, "_pg_test.go"+driverSuffix):
		default:
			t.Errorf("%s is neither helpers_test.go.txt, *_nodb_test.go.txt nor *_pg_test.go.txt: no run would pick it up", m)
		}
	}
}
