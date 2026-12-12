package gen

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The tests here run the store's timestamp and concurrency drivers
// (testdata/drivers/full/store) in conditions the general run of
// TestGeneratedStore_Postgres does not set: another time zone for the process,
// and the race detector.

// driverLine returns the text after prefix on the one line of out that starts
// with it. It is an error for there to be none or several: a driver that
// printed nothing, or twice, has not said what the test thinks it said.
func driverLine(out, prefix string) (string, error) {
	var found []string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, prefix) {
			found = append(found, strings.TrimPrefix(strings.TrimRight(line, "\r"), prefix))
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return "", fmt.Errorf("no line of the driver output starts with %q", prefix)
	default:
		return "", fmt.Errorf("%d lines of the driver output start with %q, want one", len(found), prefix)
	}
}

func TestDriverLine(t *testing.T) {
	cases := []struct {
		name    string
		out     string
		want    string
		wantErr string
	}{
		{name: "one line", out: "=== RUN   T\nCURSOR=abc\n--- PASS: T\n", want: "abc"},
		{name: "none", out: "=== RUN   T\n--- PASS: T\n", wantErr: `no line of the driver output starts with "CURSOR="`},
		{name: "indented is not a match", out: "    x_test.go:1: CURSOR=abc\n", wantErr: `no line of the driver output starts with "CURSOR="`},
		{name: "two", out: "CURSOR=a\nCURSOR=b\n", wantErr: `2 lines of the driver output start with "CURSOR=", want one`},
		{name: "carriage return dropped", out: "CURSOR=abc\r\n", want: "abc"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := driverLine(c.out, "CURSOR=")
			switch {
			case c.wantErr != "" && (err == nil || err.Error() != c.wantErr):
				t.Fatalf("error = %v, want %q", err, c.wantErr)
			case c.wantErr == "" && err != nil:
				t.Fatalf("unexpected error: %v", err)
			}
			if got != c.want {
				t.Errorf("driverLine = %q, want %q", got, c.want)
			}
		})
	}
}

// The first page of the fixed rows of TestArticleCursor_PrintForTZ, limit 2:
// the unpadded base64url of
//
//	{"v":1,"f":"438049d90cc210822a2f11aa70026b89","k":{"created_at":"2026-01-15T03:04:05.000001Z","id":"77777777-7777-4777-8777-777777777777"}}
//
// written here as a literal on purpose. It is the format of spec §7.4 with
// the value in UTC (§7.5 rule 2); a store that let the zone of its process
// into the bytes would print "+01:00" for the first of the two runs below and
// "Z" for the other.
const wantTZCursor = "eyJ2IjoxLCJmIjoiNDM4MDQ5ZDkwY2MyMTA4MjJhMmYxMWFhNzAwMjZiODkiLCJrIjp7ImNyZWF0ZWRfYXQiOiIyMDI2LTAxLTE1VDAzOjA0OjA1LjAwMDAwMVoiLCJpZCI6Ijc3Nzc3Nzc3LTc3NzctNDc3Ny04Nzc3LTc3Nzc3Nzc3Nzc3NyJ9fQ"

// A cursor is the same bytes whatever zone the process that minted it runs in
// (spec §7.5 rule 3): the page is read through a connection with no timestamp
// codec configured, which hands timestamptz back in the process's zone, in a
// process in UTC and in one in Europe/Paris, and both must print the literal
// above.
func TestStoreCursor_StableAcrossTZ(t *testing.T) {
	dbURL := requireTestDatabase(t)

	zones := []struct {
		tz         string
		wantOffset string // seconds east of UTC on 2026-09-11, in the driver's words
	}{
		{tz: "UTC", wantOffset: "0"},
		{tz: "Europe/Paris", wantOffset: "7200"},
	}
	cursors := make([]string, len(zones))
	for i, z := range zones {
		t.Run(strings.ReplaceAll(z.tz, "/", "_"), func(t *testing.T) {
			runURL := applyFixtureDDL(t, dbURL, "full", "tz")
			out := runGeneratedTests(t, generatedRun{
				Fixture: "full",
				Package: packageStore,
				Drivers: []string{"timestamps_test.go" + driverSuffix},
				Run:     "^TestArticleCursor_PrintForTZ$",
				Env:     []string{genTestURLVar + "=" + runURL, "TZ=" + z.tz},
			})

			// A TZ the host cannot load is UTC without a word, and two runs
			// in "UTC" would agree whatever the store did.
			offset, err := driverLine(out, "LOCALOFFSET=")
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			if offset != z.wantOffset {
				t.Fatalf("TZ=%s gave the driver a local offset of %ss, want %ss: the zone did not take effect, so this run proves nothing\n%s", z.tz, offset, z.wantOffset, out)
			}
			cursor, err := driverLine(out, "CURSOR=")
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			cursors[i] = cursor
			if cursor != wantTZCursor {
				t.Errorf("under TZ=%s the cursor is\n %s\nwant\n %s", z.tz, cursor, wantTZCursor)
			}
		})
	}
	// Only when both runs got as far as a cursor: a run that failed has
	// said why already, and an empty string here would add a false second
	// complaint.
	if cursors[0] != "" && cursors[1] != "" && cursors[0] != cursors[1] {
		t.Errorf("the cursor depends on the process's zone:\n TZ=%s %s\n TZ=%s %s", zones[0].tz, cursors[0], zones[1].tz, cursors[1])
	}
}

// raceDetectorAvailable reports whether `go test -race` can work here: it
// needs cgo and a C compiler. Where it cannot, a developer's machine skips and
// CI fails, as for the database: a silent skip there would let the race run
// disappear.
func raceDetectorAvailable(t *testing.T) bool {
	t.Helper()

	env := func(name string) string {
		out, err := exec.Command("go", "env", name).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	reason := ""
	switch cc := strings.Fields(env("CC")); {
	case env("CGO_ENABLED") != "1":
		reason = "cgo is disabled"
	case len(cc) == 0:
		reason = "no C compiler is configured"
	default:
		if _, err := exec.LookPath(cc[0]); err != nil {
			reason = "the C compiler " + cc[0] + " is not on PATH"
		}
	}
	if reason == "" {
		return true
	}
	if os.Getenv("CI") != "" {
		t.Fatalf("the race detector is unavailable in CI (%s): the store's concurrency run would silently not happen", reason)
	}
	t.Skipf("the race detector is unavailable (%s)", reason)
	return false
}

// The concurrent-insert driver again, built with the race detector. The
// store's methods are meant to be called from many goroutines, one connection
// each; a data race in what they share (the statement text builder, the
// hooks accessor, the package-level state of the cursor codec) is found here
// or nowhere. The driver therefore runs two readers at once, each through its
// own ArticleStore: with one, the only store call in flight at any moment was
// the reader's and nothing could race. The writers use plain SQL. A counter
// added to encodeCursor with no synchronisation fails this test with
// "WARNING: DATA RACE" and passes it with only one reader.
func TestStorePagination_Race(t *testing.T) {
	dbURL := requireTestDatabase(t)
	if testing.Short() {
		t.Skip("skipping a generated-module test under -short: it shells out to `go test`")
	}
	if !raceDetectorAvailable(t) {
		return
	}

	runURL := applyFixtureDDL(t, dbURL, "full", "race")
	out := runGeneratedTests(t, generatedRun{
		Fixture: "full",
		Package: packageStore,
		Drivers: []string{"pagination_concurrency_test.go" + driverSuffix},
		Run:     "^TestArticleList_ConcurrentInserts",
		Args:    []string{"-race"},
		Env:     []string{genTestURLVar + "=" + runURL},
	})
	// A race makes `go test` exit non-zero, which runGeneratedTests already
	// turns into a failure. What it cannot know is that the test it was asked
	// to run ran: a -run pattern that matched nothing exits 0.
	passed := false
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "--- PASS: TestArticleList_ConcurrentInsertsNeverSkipOrDuplicate ") {
			passed = true
		}
	}
	if !passed {
		t.Fatalf("the concurrent-insert driver did not run to a pass under -race:\n%s", out)
	}
	t.Logf("go test -race in the generated module:\n%s", out)
}
