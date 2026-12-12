package gen

import (
	"go/ast"
	goparser "go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/source"
)

// valuesHTTPImports is, for each fixture of httpapiFixturePaths that has a
// values.go, the exact import set that file carries. It is written by hand from
// what each fixture reads from text, not derived by calling the planner:
//
//   - net/http for badPathKey, which any get, update or delete brings;
//   - pgtype for a uuid or a decimal, strconv for an int, a bigint or a float,
//     time for a timestamp or a date;
//   - strings and unicode/utf8 for a string, a text or an enum, which are all
//     checked for valid UTF-8 and NUL.
//
// The import set depends on the schema, which a path alone does not carry, so
// the shared test asks wantHTTPAPIImportsIn, not wantHTTPAPIImports, for it.
var valuesHTTPImports = map[string][]string{
	// article and user key on a uuid; article filters on an enum and a uuid.
	"full": {pgtypeImport, "net/http", "strings", "unicode/utf8"},
	// event keys on a uuid and has no filter.
	"no_list": {pgtypeImport, "net/http"},
	// every type a filter or a key can have.
	"http_shapes": {pgtypeImport, "net/http", "strconv", "strings", "time", "unicode/utf8"},
	// calendar keys on a date, tick on a timestamp, reading on a uuid.
	"store_times": {pgtypeImport, "net/http", "time"},
}

// wantValuesHTTPImports is the exact import set the plan must carry for
// httpapi/values.go of the full fixture, the one schema TestPlan_Full renders
// (see wantHTTPAPIImports, which has a path and no schema).
func wantValuesHTTPImports(path, modulePath string) []string {
	return valuesHTTPImports["full"]
}

// wantHTTPAPIImportsIn is wantHTTPAPIImports for the file of fixture: the same
// answer for every concern but values, whose import set follows the types the
// schema reads from text and so cannot be told from a path.
func wantHTTPAPIImportsIn(t *testing.T, fixture, p, modulePath string) []string {
	t.Helper()

	if httpapiConcernOf(t, p) == "values" {
		want, ok := valuesHTTPImports[fixture]
		if !ok {
			t.Fatalf("valuesHTTPImports has no entry for fixture %q, which plans %s", fixture, p)
		}
		return want
	}
	return wantHTTPAPIImports(t, p, modulePath)
}

// TestValuesHTTPImports_CoverEveryFixtureWithAValuesFile: the table above has a
// row for each fixture that plans values.go and for no other, so a fixture
// added to httpapiFixturePaths cannot pass with an import set nobody wrote.
func TestValuesHTTPImports_CoverEveryFixtureWithAValuesFile(t *testing.T) {
	var want []string
	for name, paths := range httpapiFixturePaths {
		for _, p := range paths {
			if p == "values.go" {
				want = append(want, name)
			}
		}
	}
	var got []string
	for name := range valuesHTTPImports {
		got = append(got, name)
	}
	assertStringSetsEqual(t, "the fixtures of valuesHTTPImports", got, want)
}

// TestValueTypesUsed pins which field types need a value parser (plan A.3): the
// type of every filter, and the type of the primary key of an entity that has
// get, update or delete -- the key is read from the path. Declaration order of
// ir.FieldType, never map order.
func TestValueTypesUsed(t *testing.T) {
	cases := map[string][]ir.FieldType{
		// article filters on an enum and a uuid; both entities key on a uuid.
		"full": {ir.FieldTypeUUID, ir.FieldTypeEnum},
		// list has no path key and note has no filter: nothing to parse.
		"list_only": nil,
		"no_list":   {ir.FieldTypeUUID},
		// calendar keys on a date, tick on a timestamp, reading on a uuid.
		"store_times": {ir.FieldTypeUUID, ir.FieldTypeTimestamp, ir.FieldTypeDate},
		"http_shapes": {
			ir.FieldTypeUUID, ir.FieldTypeString, ir.FieldTypeText, ir.FieldTypeInt, ir.FieldTypeBigint,
			ir.FieldTypeFloat, ir.FieldTypeDecimal, ir.FieldTypeBool, ir.FieldTypeTimestamp, ir.FieldTypeDate,
			ir.FieldTypeEnum,
		},
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			if got := valueTypesUsed(loadFixture(t, name)); !reflect.DeepEqual(got, want) {
				t.Errorf("valueTypesUsed(%s) = %v, want %v", name, got, want)
			}
		})
	}
}

// TestHTTPAPIValuesDeclarations_Conditions: badPathKey follows get, update and
// delete; a parser follows the type of a filter or of a path key; an enum asks
// for the text parser as well as its own; timestamp and date share one.
func TestHTTPAPIValuesDeclarations_Conditions(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{"a list with no filter reads nothing", httpapiEndpointsSchema(t, "list"), nil},
		{"a get reads a uuid key", httpapiEndpointsSchema(t, "get"),
			[]string{"badPathKey", "parseUUIDValue"}},
		// update and delete alone: every fixture that has one also has get,
		// so a condition reduced to HasGet() passes them all.
		{"an update alone reads a uuid key", httpapiEndpointsSchema(t, "update"),
			[]string{"badPathKey", "parseUUIDValue"}},
		{"a delete alone reads a uuid key", httpapiEndpointsSchema(t, "delete"),
			[]string{"badPathKey", "parseUUIDValue"}},
		{"a create reads nothing", httpapiEndpointsSchema(t, "create"), nil},
		{"a filter on a string and a path key on a date", `entities:
  a:
    fields:
      day: { type: date, pk: true }
      s:   { type: string }
    filters: [s]
    endpoints: [list, get]
`, []string{"badPathKey", "parseTimeValue", "parseTextValue"}},
		{"a filter on an enum", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
      e:  { type: enum, values: [x, y] }
    filters: [e]
    endpoints: [list]
`, []string{"parseTextValue", "parseEnumValue"}},
		{"a filter on a timestamp reads one time parser", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
      t:  { type: timestamp }
      d:  { type: date }
    filters: [t, d]
    endpoints: [list]
`, []string{"parseTimeValue"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			schema := loadSchemaFromYAML(t, c.src)
			assertStringSetsEqual(t, "the values concern's declarations",
				concatStrings(httpapiValuesDeclared(schema), httpapiValuesPending(schema)), c.want)
		})
	}
}

// fieldNamed returns the field of an entity of s, or fails the test.
func fieldNamed(t *testing.T, s *ir.Schema, entity, field string) *ir.Field {
	t.Helper()

	for _, e := range s.Entities {
		if e.Name != entity {
			continue
		}
		for _, f := range e.Fields {
			if f.Name.Value == field {
				return f
			}
		}
	}
	t.Fatalf("the schema has no field %s.%s", entity, field)
	return nil
}

// TestValueParserFor pins, for every type a value is read as, the parser's
// whole description: the call, the reason it gives and the Go type of the value.
// The reason is the text of plan A.5's table and it is the contract: it is what
// the client reads in "fields".
func TestValueParserFor(t *testing.T) {
	s := loadFixture(t, "http_shapes")
	const textReason = "must be valid UTF-8 without NUL characters"
	cases := []struct {
		entity, field string
		want          valueParser
	}{
		{"item", "id", valueParser{Call: "parseUUIDValue", Reason: "must be a canonical lower-case UUID", GoType: "pgtype.UUID"}},
		{"item", "code", valueParser{Call: "parseTextValue", Reason: textReason, GoType: "string"}},
		{"item", "label", valueParser{Call: "parseTextValue", Reason: textReason, GoType: "string"}},
		{"item", "qty", valueParser{Call: "parseInt32Value", Reason: "must be an integer from -2147483648 to 2147483647", GoType: "int32"}},
		{"item", "big", valueParser{Call: "parseInt64Value", Reason: "must be an integer from -9223372036854775808 to 9223372036854775807", GoType: "int64"}},
		{"item", "ratio", valueParser{Call: "parseFloatValue", Reason: "must be a finite number", GoType: "float64"}},
		{"item", "amount", valueParser{Call: "parseDecimalValue", Reason: "must be a decimal number", GoType: "pgtype.Numeric"}},
		{"item", "active", valueParser{Call: "parseBoolValue", Reason: "must be true or false", GoType: "bool"}},
		{"item", "seen_at", valueParser{Call: "parseTimeValue", Reason: "must be an RFC 3339 timestamp", GoType: "time.Time"}},
		{"item", "due_on", valueParser{Call: "parseTimeValue", Reason: "must be an RFC 3339 timestamp", GoType: "time.Time"}},
		{"item", "kind", valueParser{
			Call:   "parseEnumValue(raw, []model.ItemKind{model.ItemKindA, model.ItemKindBC})",
			Reason: "must be one of: a, b_c",
			GoType: "model.ItemKind",
			Enum:   true,
		}},
		// A foreign key is read as the key it points at: page's key is a string.
		{"item", "owner", valueParser{Call: "parseTextValue", Reason: textReason, GoType: "string"}},
		{"counter", "n", valueParser{Call: "parseInt64Value", Reason: "must be an integer from -9223372036854775808 to 9223372036854775807", GoType: "int64"}},
		{"measure", "v", valueParser{Call: "parseDecimalValue", Reason: "must be a decimal number", GoType: "pgtype.Numeric"}},
	}
	for _, c := range cases {
		t.Run(c.entity+"."+c.field, func(t *testing.T) {
			got, err := valueParserFor(fieldNamed(t, s, c.entity, c.field))
			if err != nil {
				t.Fatalf("valueParserFor: %v", err)
			}
			if got != c.want {
				t.Errorf("valueParserFor = %#v, want %#v", got, c.want)
			}
		})
	}
}

// TestValueParserFor_NullableIsTheValue: a filter value is never a pointer, and
// the nullability of the column does not change how its value is read.
func TestValueParserFor_NullableIsTheValue(t *testing.T) {
	f := &ir.Field{Name: source.At[string]{Value: "x"}, Type: ir.FieldTypeInt, Nullable: true}
	got, err := valueParserFor(f)
	if err != nil {
		t.Fatalf("valueParserFor: %v", err)
	}
	want := valueParser{Call: "parseInt32Value", Reason: "must be an integer from -2147483648 to 2147483647", GoType: "int32"}
	if got != want {
		t.Errorf("valueParserFor(nullable int) = %#v, want %#v", got, want)
	}
}

// TestValueParserFor_Refusals: a field with no text form is an error naming it,
// never a parser guessed for it.
func TestValueParserFor_Refusals(t *testing.T) {
	cases := []struct {
		name  string
		field *ir.Field
		want  string
	}{
		{"json", &ir.Field{Name: source.At[string]{Value: "x"}, Type: ir.FieldTypeJSON},
			`gen: field "x" has type json, which has no query or path form`},
		{"an enum with no Go type (a foreign key to an enum key, issue #114)",
			&ir.Field{Name: source.At[string]{Value: "k"}, Type: ir.FieldTypeEnum},
			`gen: field "k" is an enum with no Go type (issue #114); internal/validate rejects a foreign key to an enum key`},
		{"a type outside the enumeration", &ir.Field{Name: source.At[string]{Value: "y"}, Type: ir.FieldType(99)},
			`gen: field "y" has type FieldType(99), which has no query or path form`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := valueParserFor(c.field)
			if err == nil {
				t.Fatalf("valueParserFor = %#v, want an error", got)
			}
			if err.Error() != c.want {
				t.Errorf("error = %q, want %q", err.Error(), c.want)
			}
			if got != (valueParser{}) {
				t.Errorf("valueParserFor returned %#v beside its error, want the zero value", got)
			}
		})
	}
}

// topLevelFuncs returns the names of the functions the Go source declares,
// sorted.
func topLevelFuncs(t *testing.T, name string, src []byte) []string {
	t.Helper()

	file, err := goparser.ParseFile(token.NewFileSet(), name, src, 0)
	if err != nil {
		t.Fatalf("parsing %s: %v", name, err)
	}
	var out []string
	for _, d := range file.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
			out = append(out, fn.Name.Name)
		}
	}
	sort.Strings(out)
	return out
}

// TestValueParsers_EachTypePresentAndAbsent: a parser is declared where a
// schema reads its type from text and nowhere else, and each is both somewhere
// and not everywhere. A parser every file carried would be an unused function in
// most projects; one no file carried would be a name the plan predicts and no
// template writes. The declarations are read from the parsed output, not looked
// for as text.
func TestValueParsers_EachTypePresentAndAbsent(t *testing.T) {
	matches, err := filepath.Glob(filepath.Join("testdata", "*.yaml"))
	if err != nil || len(matches) == 0 {
		t.Fatalf("no fixture found: %v", err)
	}

	parsers := []string{
		"badPathKey", "parseUUIDValue", "parseInt32Value", "parseInt64Value", "parseFloatValue",
		"parseDecimalValue", "parseBoolValue", "parseTimeValue", "parseTextValue", "parseEnumValue",
	}
	present := map[string][]string{}
	absent := map[string][]string{}
	for _, m := range matches {
		fixture := strings.TrimSuffix(filepath.Base(m), ".yaml")
		out, err := Generate(loadFixture(t, fixture), testModulePath)
		if err != nil {
			t.Fatalf("Generate(%s): %v", fixture, err)
		}
		var declared []string
		if src, ok := out["internal/gen/httpapi/values.go"]; ok {
			declared = topLevelFuncs(t, fixture+"/values.go", src)
		}
		for _, p := range parsers {
			i := sort.SearchStrings(declared, p)
			if i < len(declared) && declared[i] == p {
				present[p] = append(present[p], fixture)
			} else {
				absent[p] = append(absent[p], fixture)
			}
		}
	}
	for _, p := range parsers {
		if len(present[p]) == 0 {
			t.Errorf("%s is declared by no fixture's values.go", p)
		}
		if len(absent[p]) == 0 {
			t.Errorf("%s is declared by every fixture's output, including those that read nothing of its type", p)
		}
	}
}

// TestValuesImports_FollowTheTypesRead: the import set of values.go is the union
// of what each parser it carries needs, and a parser not carried adds nothing
// (the formatter neither adds nor removes an import, spec §5.2, so a stale one
// would be a compile error in the user's project). One schema per import.
func TestValuesImports_FollowTheTypesRead(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{"a uuid key", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
    endpoints: [get]
`, []string{pgtypeImport, "net/http"}},
		{"a bigint filter", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
      n:  { type: bigint }
    filters: [n]
    endpoints: [list]
`, []string{"strconv"}},
		{"a float filter", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
      f:  { type: float }
    filters: [f]
    endpoints: [list]
`, []string{"strconv"}},
		{"a decimal filter", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
      d:  { type: decimal }
    filters: [d]
    endpoints: [list]
`, []string{pgtypeImport}},
		{"a date filter", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
      d:  { type: date }
    filters: [d]
    endpoints: [list]
`, []string{"time"}},
		{"a bool filter", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
      b:  { type: bool }
    filters: [b]
    endpoints: [list]
`, nil},
		{"a text filter", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
      t:  { type: text }
    filters: [t]
    endpoints: [list]
`, []string{"strings", "unicode/utf8"}},
		{"an enum filter", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
      e:  { type: enum, values: [x, y] }
    filters: [e]
    endpoints: [list]
`, []string{"strings", "unicode/utf8"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files, err := planHTTPAPIFiles(loadSchemaFromYAML(t, c.src), testModulePath)
			if err != nil {
				t.Fatalf("planHTTPAPIFiles: %v", err)
			}
			for _, f := range files {
				if f.Path != httpapiFixedFilePath("values") {
					continue
				}
				if !reflect.DeepEqual(f.Imports, c.want) {
					t.Errorf("values.go imports = %v, want %v", f.Imports, c.want)
				}
				return
			}
			t.Fatal("the plan has no values.go")
		})
	}
}
