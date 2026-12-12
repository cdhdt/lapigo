package gen

import (
	"regexp"
	"testing"
)

// cursorFuzzTime is how long each fuzz target runs under TestStoreCursor_Fuzz.
// Ten seconds is long enough for the coverage-guided engine to leave its seed
// corpus and short enough for `make check`; a longer run is a matter of
// `go test -fuzz` by hand in a generated module.
const cursorFuzzTime = "10s"

// TestStoreCursor_Fuzz runs the generated cursor decoders under the fuzzer
// (spec §7.4: "Any decode failure is 400 ... never a panic"; spec §8: "with a
// fuzz test behind that guarantee"; issue #71).
//
// The property is in the drivers, not here: for any input the decoder never
// panics, and either fails with an error wrapping ErrInvalidCursor or returns
// a position whose one cursor -- the encoder's, byte for byte -- is the input.
// What this test adds is the mutating run itself. The seed corpus of every
// target also runs, as ordinary tests, without it: in the Postgres tier for the
// `full` targets (FuzzArticleList_After, whose property is that a refused
// cursor never reaches the database, is held to its seeds there and is not
// mutated here) and in TestGeneratedCursor_Blog for the `blog` target.
//
// A failing input is quoted in the driver's failure message, which this test
// prints: the generated module is a temporary directory, and the file the
// fuzzer writes under its testdata/fuzz is deleted with it. To keep one, add
// the quoted string to the driver as a seed (f.Add).
func TestStoreCursor_Fuzz(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping the cursor fuzz under -short: it shells out to `go test -fuzz`")
	}

	t.Run("full/article", func(t *testing.T) {
		out := runGeneratedTests(t, generatedRun{
			Fixture: "full",
			Package: packageStore,
			Drivers: []string{"cursor_fuzz_test.go" + driverSuffix},
			Run:     "^$",
			Args:    []string{"-fuzz", "^FuzzDecodeArticleCursor$", "-fuzztime", cursorFuzzTime},
		})
		assertFuzzRan(t, out, "FuzzDecodeArticleCursor")
	})

	t.Run("blog/blog_post", func(t *testing.T) {
		out := runGeneratedDriver(t, "blog", "blog_cursor.go.txt", "cursor_blog_test.go",
			"-run", "^$", "-fuzz", "^FuzzDecodeBlogPostCursor$", "-fuzztime", cursorFuzzTime)
		assertFuzzRan(t, out, "FuzzDecodeBlogPostCursor")
	})
}

// fuzzStarted matches the line in which the fuzzer reports that it ran the
// whole seed corpus and began to mutate it.
var fuzzStarted = regexp.MustCompile(`(?m)^\s*fuzz: elapsed: \d+s, gathering baseline coverage: (\d+)/(\d+) completed, now fuzzing with \d+ workers$`)

// assertFuzzRan fails unless out shows that the fuzzer ran every seed and then
// mutated: a -fuzz pattern that matches no target makes `go test` exit 0
// having fuzzed nothing.
func assertFuzzRan(t *testing.T, out, target string) {
	t.Helper()
	m := fuzzStarted.FindStringSubmatch(out)
	if m == nil {
		t.Errorf("the output of the %s run never says that the fuzzer started mutating:\n%s", target, out)
		return
	}
	if m[1] != m[2] {
		t.Errorf("%s: the fuzzer started having run %s of %s seeds", target, m[1], m[2])
	}
}
