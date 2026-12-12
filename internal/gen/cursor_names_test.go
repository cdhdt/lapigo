package gen

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/parse"
	"github.com/cdhdt/lapigo/internal/source"
)

// buildGenerated generates yamlSrc into a throwaway module and runs
// `go build ./...` there, failing with the compiler's own output when the
// generated code does not compile. It is the compile tier (spec §8) for a
// schema that lives in a test rather than under testdata/, so that a schema
// whose only purpose is to be hostile does not grow the golden corpus.
func buildGenerated(t *testing.T, yamlSrc string) {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping a compile test under -short: it shells out to `go build`")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("no go toolchain on PATH: %v", err)
	}

	dir := t.TempDir()
	writeTempModule(t, dir)

	const sub = "hostile"
	files, err := Generate(loadSchemaFromYAML(t, yamlSrc), compileModule+"/"+sub)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	for p, src := range files {
		dst := filepath.Join(dir, sub, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, src, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the generated code does not compile: %v\n%s", err, out)
	}
}

// TestGenerate_CursorNamesNeverCollide is the regression for review finding
// 1 of PR #64: three schemas that validate clean and, under the first naming
// scheme, produced a store package that did not compile.
//
//   - entity `encode`: its `<e>Cursor` type was spelled `encodeCursor`, the
//     fixed generic encoder;
//   - entity `decode`: its `<e>CursorKeys` type was `decodeCursorKeys`, the
//     fixed generic decoder;
//   - entities `article` and `encode_article`: `encode` + Article + `Cursor`
//     and lowerFirst(EncodeArticle) + `Cursor` are both `encodeArticleCursor`.
//
// The validator cannot see any of them -- it compares entity names against
// entity and enum names, and these identifiers are neither. Making the
// collision unreachable is the generator's job, and
// TestCursorNames_AreInjective is the proof that it is; this test is the
// witness that the proof is about the code that ships.
func TestGenerate_CursorNamesNeverCollide(t *testing.T) {
	cases := []struct {
		name string
		yaml string
	}{
		{"entity named encode", `
entities:
  encode:
    fields:
      id: { type: uuid, pk: true }
    endpoints: [list]
`},
		{"entity named decode", `
entities:
  decode:
    fields:
      id: { type: uuid, pk: true }
    endpoints: [list]
`},
		{"article and encode_article", `
entities:
  article:
    fields:
      id: { type: uuid, pk: true }
    endpoints: [list]
  encode_article:
    fields:
      id: { type: uuid, pk: true }
    endpoints: [list]
`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			buildGenerated(t, c.yaml)
		})
	}
}

// goNameShape is what an entity's Go name can look like, given the grammar
// that produces it: identifierPattern admits ASCII letters, digits and
// underscores only, and goName splits on every non-alphanumeric rune,
// capitalises each segment's first rune and joins them. So a GoName holds
// ASCII letters and digits and NOTHING ELSE -- never an underscore -- and its
// first character is an upper-case letter or a digit, never a lower-case
// letter. Both facts are what the cursor naming scheme's proof stands on
// (cursor.go, cursorIdents), so they are pinned here against internal/parse's
// own conversion rather than assumed.
var goNameShape = regexp.MustCompile(`^[A-Z0-9][A-Za-z0-9]*$`)

// TestGoNameShape_HoldsForEveryIdentifier checks goNameShape against the real
// conversion, exhaustively over every identifier of up to four characters
// drawn from an alphabet that has every character class the grammar admits.
func TestGoNameShape_HoldsForEveryIdentifier(t *testing.T) {
	const alphabet = "aZ0_i"
	var names []string
	var grow func(prefix string, depth int)
	grow = func(prefix string, depth int) {
		if prefix != "" {
			names = append(names, prefix)
		}
		if depth == 0 {
			return
		}
		for _, c := range alphabet {
			grow(prefix+string(c), depth-1)
		}
	}
	grow("", 4)

	checked := 0
	for _, n := range names {
		if !identifierGrammar.MatchString(n) {
			continue
		}
		g, ok := entityGoNameOf(t, n)
		if !ok {
			// The one identifier family the parser refuses after the grammar
			// accepts it: no letter and no digit, so no Go name
			// (requireExportableName). Anything else refused is a bug here.
			if strings.Trim(n, "_") != "" {
				t.Fatalf("the parser refused entity name %q, which has letters or digits", n)
			}
			continue
		}
		checked++
		if !goNameShape.MatchString(g) {
			t.Errorf("identifier %q has Go name %q, which is outside %s", n, g, goNameShape)
		}
	}
	if checked < 200 {
		t.Fatalf("only %d identifiers were checked: the enumeration is broken, not the shape", checked)
	}
}

// identifierGrammar is internal/parse's identifierPattern, restated: that one
// is unexported and in another package, and the test above needs to filter by
// it. TestGoNameShape's own use of the real parser (entityGoNameOf) is what
// keeps this copy honest -- an identifier the parser refuses fails there.
var identifierGrammar = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// entityGoNameOf returns the Go name the real parser computes for an entity
// called name, and false when the parser refuses the name.
func entityGoNameOf(t *testing.T, name string) (string, bool) {
	t.Helper()
	src := "entities:\n  " + name + ":\n    fields:\n      id: { type: uuid, pk: true }\n    endpoints: [list]\n"
	f := source.File{Name: "lapigo.yaml", Src: []byte(src)}
	schema, diags := parse.Parse(f)
	if len(diags) != 0 || schema == nil {
		return "", false
	}
	if len(schema.Entities) != 1 {
		t.Fatalf("an entity named %q resolved to %d entities", name, len(schema.Entities))
	}
	return schema.Entities[0].GoName, true
}

// nameOwner records who produced a package-level name, so that a collision
// can say which two derivations met.
type nameOwner struct{ family, goName string }

func (o nameOwner) String() string { return fmt.Sprintf("%s(%s)", o.family, o.goName) }

// findCollisions returns one line per name two distinct (family, goName)
// pairs produce. It is the checker TestCursorNames_AreInjective runs on the
// shipped scheme and TestFindCollisions_SeesTheFirstScheme runs on the scheme
// it replaced: a checker that has never been seen to refuse anything proves
// nothing about the scheme it passed.
func findCollisions(produced map[string][]nameOwner) []string {
	var out []string
	for name, owners := range produced {
		if len(owners) > 1 {
			out = append(out, fmt.Sprintf("%s <- %v", name, owners))
		}
	}
	sort.Strings(out)
	return out
}

// nameTokens are the words every store name this package declares is made of,
// plus the ones a schema author would pick to be hostile. Concatenating up to
// three of them reaches every collision shape the scheme could have: an
// entity named after a family prefix (encode), after a fixed name's tail
// (cursor_keys), after a suffix (cursor), or one that is itself the join of
// two others (encode_article).
var nameTokens = []string{
	"A", "ID", "1", "Article", "Cursor", "Keys", "Encode", "Decode", "Decoded",
	"Fingerprint", "Envelope", "Format", "Version", "Err", "Invalid", "Scan",
	"Store", "List", "Query", "Noop", "Hooks", "Position",
	// The words the store's other fixed names are made of (store.go, sql.go,
	// write.go, list.go, uuid.go): DB, ErrNotFound, queryTimeout, sqlBuilder,
	// ErrConflict, mapWriteError, DefaultLimit, newUUID...
	"DB", "Default", "Limit", "Max", "Map", "Write", "Error", "Not", "Found",
	"New", "UUID", "Sql", "Builder", "Conflict", "Timeout", "Time", "Value",
}

// hostileGoNames returns every join of up to three nameTokens, each of which
// is a Go name an entity could have (goNameShape), deduplicated.
func hostileGoNames(t *testing.T) []string {
	t.Helper()
	seen := map[string]bool{}
	var out []string
	var grow func(prefix string, depth int)
	grow = func(prefix string, depth int) {
		if prefix != "" && !seen[prefix] && goNameShape.MatchString(prefix) {
			seen[prefix] = true
			out = append(out, prefix)
		}
		if depth == 0 {
			return
		}
		for _, tok := range nameTokens {
			grow(prefix+tok, depth-1)
		}
	}
	grow("", 3)
	sort.Strings(out)
	if len(out) < 5000 {
		t.Fatalf("only %d hostile Go names: the enumeration is broken", len(out))
	}
	return out
}

// storeNamesOf returns every package-level name the store package declares
// for an entity with Go name g that lists, tagged by the family that makes it:
// the five cursor names this file's scheme builds, and the three spec §5.6
// predicts for the store type itself (pendingDeclarations; step 7's later
// commits). A method is not package-level -- it cannot collide with one -- so
// EStore.List and its siblings are not here.
func storeNamesOf(g string) map[string]string {
	ids := cursorIdents(g)
	storeType, scan, listQuery := storeTypeIdents(g)
	return map[string]string{
		"cursor.fingerprint": ids.Fingerprint,
		"cursor.keys":        ids.Keys,
		"cursor.decoded":     ids.Decoded,
		"cursor.encode":      ids.Encode,
		"cursor.decode":      ids.Decode,
		"store.type":         storeType,
		"store.scan":         scan,
		"store.listQuery":    listQuery,
	}
}

// TestCursorNames_AreInjective checks, over every join of up to three words
// of nameTokens, that no two (family, Go name) pairs produce one store name
// and that no pair produces one of the package-level names the cursor codec
// declares independently of the schema.
//
// That is ALL it shows. It sees its own vocabulary, so a fixed name outside
// it -- scanRow against an entity `row`, DBStore against `db`, PostListQuery
// against `post` -- passes it untouched; what covers fixed names in general
// is structural, not enumerative: TestCursorFixedNames_CannotBeDerived for the
// cursor families and TestStoreFixedNames_CannotBeStoreDerived for the store
// type's, each of which is shown to refuse. The argument that the scheme is
// injective for EVERY pair of valid identifiers is in cursorIdents's doc
// comment; this test is the mechanical check that the argument is about the
// code that ships, and the tests above pin its premises.
func TestCursorNames_AreInjective(t *testing.T) {
	produced := map[string][]nameOwner{}
	for _, g := range hostileGoNames(t) {
		for family, name := range storeNamesOf(g) {
			produced[name] = append(produced[name], nameOwner{family, g})
		}
	}
	for _, fixed := range allCursorPackageLevelNames() {
		produced[fixed] = append(produced[fixed], nameOwner{"fixed", ""})
	}

	if got := findCollisions(produced); len(got) != 0 {
		t.Errorf("%d store names are produced twice, first ones:\n%s",
			len(got), strings.Join(got[:min(len(got), 10)], "\n"))
	}
}

// TestFindCollisions_SeesTheFirstScheme is the checker's own control. The
// first scheme -- `<e>Cursor`, `encode<E>Cursor`, `decode<E>Cursor` over a
// lowerFirst stem -- is what this PR shipped with, and the three schemas of
// TestGenerate_CursorNamesNeverCollide collided under it. The same checker,
// fed that scheme, must report exactly those collisions.
func TestFindCollisions_SeesTheFirstScheme(t *testing.T) {
	old := func(g string) map[string]string {
		p := strings.ToLower(g[:1]) + g[1:]
		return map[string]string{
			"cursor.fingerprint": p + "CursorFingerprint",
			"cursor.keys":        p + "CursorKeys",
			"cursor.decoded":     p + "Cursor",
			"cursor.encode":      "encode" + g + "Cursor",
			"cursor.decode":      "decode" + g + "Cursor",
		}
	}

	produced := map[string][]nameOwner{}
	for _, g := range []string{"Article", "Encode", "Decode", "EncodeArticle"} {
		for family, name := range old(g) {
			produced[name] = append(produced[name], nameOwner{family, g})
		}
	}
	for _, fixed := range []string{"encodeCursor", "decodeCursorKeys"} {
		produced[fixed] = append(produced[fixed], nameOwner{"fixed", ""})
	}

	want := []string{
		"decodeCursorKeys <- [cursor.keys(Decode) fixed()]",
		"encodeArticleCursor <- [cursor.encode(Article) cursor.decoded(EncodeArticle)]",
		"encodeCursor <- [cursor.decoded(Encode) fixed()]",
	}
	got := findCollisions(produced)
	// The owners of one name come out in map-iteration order; sort each line's
	// owner list out of the comparison by checking membership of the names.
	if len(got) != len(want) {
		t.Fatalf("the checker found %d collisions in the first scheme, want %d:\n%s",
			len(got), len(want), strings.Join(got, "\n"))
	}
	for i := range want {
		wantName, _, _ := strings.Cut(want[i], " <- ")
		gotName, _, _ := strings.Cut(got[i], " <- ")
		if gotName != wantName {
			t.Errorf("collision %d is over %q, want %q", i, gotName, wantName)
		}
	}
}

// TestCursorFamilyPrefixes_AreLowerCaseWords pins the first premise of
// cursorIdents's proof: a family prefix is a non-empty run of [a-z], so that
// the prefix is the leading lower-case run of every name built from it.
func TestCursorFamilyPrefixes_AreLowerCaseWords(t *testing.T) {
	lower := regexp.MustCompile(`^[a-z]+$`)
	seen := map[string]bool{}
	for _, p := range cursorFamilyPrefixes() {
		if !lower.MatchString(p) {
			t.Errorf("family prefix %q is not a non-empty run of [a-z]", p)
		}
		if seen[p] {
			t.Errorf("family prefix %q is used by two families", p)
		}
		seen[p] = true
	}
	if seen["scan"] {
		t.Error(`family prefix "scan" belongs to the store's scan<E> helpers (spec §5.6)`)
	}
	if len(seen) != 5 {
		t.Errorf("%d family prefixes, want 5 (fingerprint, keys, decoded, encode, decode)", len(seen))
	}
}

// TestCursorFixedNames_CannotBeDerived pins the second premise: no fixed name
// has the shape prefix + <a Go name> + "Cursor" for a family prefix. A fixed
// name with an EMPTY middle (encodeCursor) is safe -- a Go name is never
// empty -- and that is the one subtle case, so it is asserted by name.
func TestCursorFixedNames_CannotBeDerived(t *testing.T) {
	for _, fixed := range allCursorPackageLevelNames() {
		for _, p := range cursorFamilyPrefixes() {
			if !strings.HasPrefix(fixed, p) || !strings.HasSuffix(fixed, cursorNameSuffix) ||
				len(fixed) < len(p)+len(cursorNameSuffix) {
				continue
			}
			middle := fixed[len(p) : len(fixed)-len(cursorNameSuffix)]
			if goNameShape.MatchString(middle) {
				t.Errorf("fixed name %q is %s(%q): an entity with that Go name would redeclare it", fixed, p, middle)
			}
		}
	}

	found := false
	for _, fixed := range allCursorPackageLevelNames() {
		if fixed == "encodeCursor" {
			found = true
		}
	}
	if !found {
		t.Error(`cursorFixedNames lacks "encodeCursor": the empty-middle case this test exists for is gone`)
	}
}

// allCursorPackageLevelNames is every package-level name the cursor codec
// declares independently of the entities: the fixed ones, and the uuid and
// timestamp wire types that are declared only when some entity sorts on one.
// The collision checks treat the conditional ones as always present, which is
// the worst case. The list is built from the very constants and variables
// declarationSet reads, not copied from it.
func allCursorPackageLevelNames() []string {
	return append(append([]string{}, cursorFixedNames...), cursorUUIDName, cursorTimeName)
}

// storeFamilyOf reports which of the store type's own derived-name families
// (spec §5.6: <E>Store, scan<E>, <E>ListQuery) name could be a member of, for
// some entity whose Go name is E, and false when none.
//
// A fixed name that returns true here is a name a schema can make an entity
// redeclare -- scanRow is scan<E> for an entity `row`, DBStore is <E>Store for
// `db`, PostListQuery is <E>ListQuery for `post` -- and none of the validator's
// checks can see it, because they compare entity and enum names.
func storeFamilyOf(name string) (string, bool) {
	if rest, ok := strings.CutPrefix(name, "scan"); ok && goNameShape.MatchString(rest) {
		return "scan<E>", true
	}
	for _, suffix := range []string{"Store", "ListQuery"} {
		if rest, ok := strings.CutSuffix(name, suffix); ok && goNameShape.MatchString(rest) {
			return "<E>" + suffix, true
		}
	}
	return "", false
}

// TestStoreFixedNames_CannotBeStoreDerived is the structural control of the
// store type's families against every fixed name, the counterpart of
// TestCursorFixedNames_CannotBeDerived for them. It reads the names from the
// same variables declarationSet does, so a fixed name added there is checked
// here without anyone remembering to.
func TestStoreFixedNames_CannotBeStoreDerived(t *testing.T) {
	for _, fixed := range allCursorPackageLevelNames() {
		if family, derived := storeFamilyOf(fixed); derived {
			t.Errorf("fixed name %q is a member of the store family %s: an entity with that Go name would redeclare it", fixed, family)
		}
	}
}

// TestStoreFamilyOf_SeesTheNamesThatWouldCollide is the control: the check
// above has to be seen refusing the three names the second review of PR #64
// added to the fixed set by hand, and accepting the ones that merely look
// close.
func TestStoreFamilyOf_SeesTheNamesThatWouldCollide(t *testing.T) {
	cases := []struct {
		name   string
		family string
	}{
		{"scanRow", "scan<E>"},
		{"DBStore", "<E>Store"},
		{"PostListQuery", "<E>ListQuery"},
		{"scan1x", "scan<E>"}, // a Go name may begin with a digit
		// Close, and not members: an empty entity name does not exist, and a
		// lower-case remainder is no Go name.
		{"scan", ""},
		{"Store", ""},
		{"ListQuery", ""},
		{"scanner", ""},
		{"cursorStore", ""},
		{"ErrInvalidCursor", ""},
	}
	for _, c := range cases {
		got, _ := storeFamilyOf(c.name)
		if got != c.family {
			t.Errorf("storeFamilyOf(%q) = %q, want %q", c.name, got, c.family)
		}
	}
}
