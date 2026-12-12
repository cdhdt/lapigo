package gen

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/validate"
)

// wantListImports is the exact import set the plan must carry for each store
// file the list concern owns (see wantStoreImports). It is stated for the full
// fixture, which TestPlan_Full and TestStorePlan_TemplatesAndImports plan; the
// shapes that differ -- a filter of every type, no filter at all -- are pinned
// by TestStoreListEntityImports_FilterTypes against inline schemas.
//
// An unknown path answers with a value no import set can equal, so a store
// file added to this concern without a line here fails its test instead of
// matching a nil.
func wantListImports(path, modulePath string) []string {
	const pgtype = "github.com/jackc/pgx/v5/pgtype"
	model := modulePath + "/internal/gen/model"
	switch {
	case strings.HasSuffix(path, "/store/list.go"):
		return []string{"errors"}
	case strings.HasSuffix(path, "/store/article_list.go"):
		// status is an enum (model, already imported for the rows, and the
		// two checks of a text parameter) and author a uuid.
		return []string{"context", model, "fmt", pgtype, "strings", "unicode/utf8"}
	case strings.HasSuffix(path, "/store/user_list.go"):
		return []string{"context", model, "fmt"}
	}
	return []string{"<no import set is stated for " + path + ">"}
}

// TestStoreListDeclarations_Full pins, whole, what the list concern's
// templates emit for the full fixture (spec §5.6 as completed by the step 7
// plan, B.3): the three fixed names of list.go and, per listing entity, its
// query type and List.
func TestStoreListDeclarations_Full(t *testing.T) {
	s := loadFixture(t, "full")
	want := []string{
		"DefaultLimit", "MaxLimit", "ErrInvalidQuery",
		"ArticleListQuery", "ArticleStore.List",
		"UserListQuery", "UserStore.List",
	}
	assertStringSetsEqual(t, "the list concern's declarations", storeListDeclared(s), want)

	// Nothing is left pending: every name the concern predicts is emitted, and
	// a name in both would be counted as emitted twice.
	if got := storeListPending(s); got != nil {
		t.Errorf("storeListPending(full) = %v, want nil: every declaration of the concern is emitted", got)
	}
}

// TestStoreListDeclarations_Conditions pins the emission conditions: the fixed
// names exist when some entity lists, and the per-entity ones for the entities
// that do, whatever the others declare.
func TestStoreListDeclarations_Conditions(t *testing.T) {
	cases := []struct {
		name string
		s    string
		want []string
	}{
		{"list only", storeEndpointsSchema("list"), []string{
			"DefaultLimit", "MaxLimit", "ErrInvalidQuery", "ThingListQuery", "ThingStore.List"}},
		{"no list", storeEndpointsSchema("get, create, update, delete"), nil},
		{"no endpoint", storeEndpointsSchema(""), nil},
		{"the second entity lists", storeEntitiesSchema(
			storeEntityEndpoints{"alpha", "get"}, storeEntityEndpoints{"beta", "list"}), []string{
			"DefaultLimit", "MaxLimit", "ErrInvalidQuery", "BetaListQuery", "BetaStore.List"}},
		{"the first entity lists", storeEntitiesSchema(
			storeEntityEndpoints{"alpha", "list"}, storeEntityEndpoints{"beta", "get"}), []string{
			"DefaultLimit", "MaxLimit", "ErrInvalidQuery", "AlphaListQuery", "AlphaStore.List"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assertStringSetsEqual(t, "the list concern's declarations", storeListDeclared(loadSchemaFromYAML(t, c.s)), c.want)
		})
	}
}

// listFilterSchema is an inline schema of one listing entity "thing" whose one
// filter, "k", has the given field declaration.
func listFilterSchema(field string) string {
	return "entities:\n" +
		"  owner:\n" +
		"    fields:\n" +
		"      id: { type: uuid, pk: true }\n" +
		"    endpoints: [get]\n" +
		"  thing:\n" +
		"    fields:\n" +
		"      id: { type: uuid, pk: true }\n" +
		"      k: " + field + "\n" +
		"    filters: [k]\n" +
		"    sort: [id]\n" +
		"    endpoints: [list]\n"
}

// TestStoreListEntityImports_FilterTypes pins <entity>_list.go's import set
// for a filter of each type: each import is there for one thing a filter of
// that type needs, and a surplus one is a file that does not compile.
func TestStoreListEntityImports_FilterTypes(t *testing.T) {
	const (
		modelImp = testModulePath + "/internal/gen/model"
		pgtype   = "github.com/jackc/pgx/v5/pgtype"
	)
	base := []string{"context", modelImp, "fmt"}
	with := func(extra ...string) []string {
		out := append(append([]string{}, base...), extra...)
		// The plan's order is byte order.
		for i := range out {
			for j := i + 1; j < len(out); j++ {
				if out[j] < out[i] {
					out[i], out[j] = out[j], out[i]
				}
			}
		}
		return out
	}
	cases := []struct {
		name, field string
		want        []string
	}{
		{"string", "{ type: string, required: true }", with("strings", "unicode/utf8")},
		{"text", "{ type: text, required: true }", with("strings", "unicode/utf8")},
		{"uuid", "{ type: uuid }", with(pgtype)},
		{"belongs_to", "{ type: belongsTo, target: owner }", with(pgtype)},
		{"decimal", "{ type: decimal }", with(pgtype)},
		{"timestamp", "{ type: timestamp, required: true }", with("time")},
		{"date", "{ type: date }", with("time")},
		{"int", "{ type: int, required: true }", with()},
		{"bigint", "{ type: bigint }", with()},
		{"float", "{ type: float }", with()},
		{"bool", "{ type: bool, required: true }", with()},
		{"enum", "{ type: enum, values: [a, b], required: true }", with("strings", "unicode/utf8")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files, err := plan(loadSchemaFromYAML(t, listFilterSchema(c.field)), testModulePath)
			if err != nil {
				t.Fatalf("plan: %v", err)
			}
			var got []string
			found := false
			for _, f := range files {
				if f.Path == "internal/gen/store/thing_list.go" {
					got, found = f.Imports, true
				}
			}
			if !found {
				t.Fatal("the plan carries no thing_list.go")
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("thing_list.go imports = %v, want %v", got, c.want)
			}
		})
	}
}

// renderedStoreFile generates schema and returns the store file at name.
func renderedStoreFile(t *testing.T, schemaYAML, name string) string {
	t.Helper()

	files, err := Generate(loadSchemaFromYAML(t, schemaYAML), testModulePath)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	src, ok := files["internal/gen/store/"+name]
	if !ok {
		t.Fatalf("Generate produced no %s", name)
	}
	return string(src)
}

// parsedStoreFile parses generated source.
func parsedStoreFile(t *testing.T, src string) *ast.File {
	t.Helper()

	f, err := parser.ParseFile(token.NewFileSet(), "generated.go", src, 0)
	if err != nil {
		t.Fatalf("the generated file does not parse: %v\n%s", err, src)
	}
	return f
}

// structMembers returns "Name Type" for every member of the struct type
// typeName declared in f, in order.
func structMembers(t *testing.T, f *ast.File, typeName string) []string {
	t.Helper()

	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gd.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if !ok || ts.Name.Name != typeName {
				continue
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				t.Fatalf("%s is not a struct", typeName)
			}
			var out []string
			for _, field := range st.Fields.List {
				for _, name := range field.Names {
					out = append(out, name.Name+" "+types.ExprString(field.Type))
				}
			}
			return out
		}
	}
	t.Fatalf("the file declares no type %s", typeName)
	return nil
}

// TestStoreListQuery_Members pins the members of <E>ListQuery: one pointer per
// declared filter, in declaration order, of the filter's value type as
// package store spells it, then Limit and After (plan B.2).
func TestStoreListQuery_Members(t *testing.T) {
	cases := []struct {
		name, schema, file, typeName string
		want                         []string
	}{
		{"article", fixtureSource(t, "full"), "article_list.go", "ArticleListQuery",
			[]string{"Status *model.ArticleStatus", "AuthorID *pgtype.UUID", "Limit int", "After string"}},
		{"user: no filter", fixtureSource(t, "full"), "user_list.go", "UserListQuery",
			[]string{"Limit int", "After string"}},
		{"task", fixtureSource(t, "store_shapes"), "task_list.go", "TaskListQuery",
			[]string{"State *model.TaskState", "Owner *string", "Limit int", "After string"}},
		{"every other type", "entities:\n" +
			"  owner:\n" +
			"    fields:\n" +
			"      id: { type: uuid, pk: true }\n" +
			"    endpoints: [get]\n" +
			"  thing:\n" +
			"    fields:\n" +
			"      id:    { type: uuid, pk: true }\n" +
			"      s:     { type: string, required: true }\n" +
			"      t:     { type: text }\n" +
			"      i:     { type: int, required: true }\n" +
			"      b:     { type: bigint }\n" +
			"      f:     { type: float }\n" +
			"      d:     { type: decimal }\n" +
			"      flag:  { type: bool, required: true }\n" +
			"      at:    { type: timestamp, required: true }\n" +
			"      day:   { type: date }\n" +
			"      owner: { type: belongsTo, target: owner }\n" +
			"    filters: [s, t, i, b, f, d, flag, at, day, owner]\n" +
			"    sort: [id]\n" +
			"    endpoints: [list]\n",
			"thing_list.go", "ThingListQuery", []string{
				"S *string", "T *string", "I *int32", "B *int64", "F *float64", "D *pgtype.Numeric",
				"Flag *bool", "At *time.Time", "Day *time.Time", "OwnerID *pgtype.UUID",
				"Limit int", "After string"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := renderedStoreFile(t, c.schema, c.file)
			got := structMembers(t, parsedStoreFile(t, src), c.typeName)
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s members = %q, want %q", c.typeName, got, c.want)
			}
		})
	}
}

// fixtureSource returns the YAML of a golden fixture, so a test can generate
// it through renderedStoreFile.
func fixtureSource(t *testing.T, name string) string {
	t.Helper()

	src, err := os.ReadFile(filepath.Join("testdata", name+".yaml"))
	if err != nil {
		t.Fatalf("reading fixture %s: %v", name, err)
	}
	return string(src)
}

// litFragments returns, in source order, the text of every string literal
// passed to a call of a method named lit in f: the fragments of statement text
// a store method assembles its statement from.
func litFragments(t *testing.T, f *ast.File) []string {
	t.Helper()

	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "lit" {
			return true
		}
		if len(call.Args) != 1 {
			t.Fatalf("lit is called with %d arguments", len(call.Args))
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			t.Fatalf("lit is called with a non-literal argument: %T", call.Args[0])
		}
		text, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatalf("unquoting %s: %v", lit.Value, err)
		}
		out = append(out, text)
		return true
	})
	return out
}

// TestStoreList_StatementFragments pins every fragment of statement text List
// is assembled from, whole and in order. Assembled at run time they give the
// statements the drivers pin (TestArticleList_SQLText); this pins the
// fragments themselves, so a change to one cannot hide behind the driver's
// combination being the one not exercised.
//
// The three directions it covers are the ones a keyset predicate gets wrong
// silently: a descending sort compares with `<`, an ascending one with `>`, and
// a single key is still written as a row value.
func TestStoreList_StatementFragments(t *testing.T) {
	cases := []struct {
		name, schema, file string
		want               []string
	}{
		{"article: descending, two keys, two filters", fixtureSource(t, "full"), "article_list.go", []string{
			`SELECT "id", "title", "body", "summary", "status", "slug", "views", "rank", "score", "price", "featured", "lang", "visibility", "created_at", "due_on", "metadata", "author_id", "version" FROM "articles"`,
			` AND `,
			` WHERE `,
			`"status" = `,
			`"author_id" = `,
			`("created_at", "id") < (`,
			`, `,
			`)`,
			` ORDER BY "created_at" DESC, "id" DESC LIMIT `,
		}},
		{"user: descending, one key, no filter", fixtureSource(t, "full"), "user_list.go", []string{
			`SELECT "id", "email", "handle" FROM "users"`,
			` AND `,
			` WHERE `,
			`("id") < (`,
			`)`,
			` ORDER BY "id" DESC LIMIT `,
		}},
		{"task: ascending, three keys of three types", fixtureSource(t, "store_shapes"), "task_list.go", []string{
			`SELECT "id", "priority", "due_on", "state", "owner", "ref", "note", "rev" FROM "tasks"`,
			` AND `,
			` WHERE `,
			`"state" = `,
			`"owner" = `,
			`("priority", "due_on", "id") > (`,
			`, `,
			`, `,
			`)`,
			` ORDER BY "priority" ASC, "due_on" ASC, "id" ASC LIMIT `,
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			src := renderedStoreFile(t, c.schema, c.file)
			if got := litFragments(t, parsedStoreFile(t, src)); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s assembles its statement from\n%q\nwant\n%q", c.file, got, c.want)
			}
		})
	}
}

// TestStoreList_NoUserTextInStatement is the property behind every fragment:
// the only calls that put text into a statement name a literal. It reads the
// rendered file of every store fixture that lists.
func TestStoreList_NoUserTextInStatement(t *testing.T) {
	for _, fixture := range []string{"full", "store_shapes", "blog", "list_only"} {
		files, err := Generate(loadFixture(t, fixture), testModulePath)
		if err != nil {
			t.Fatalf("Generate %s: %v", fixture, err)
		}
		checked := 0
		for p, src := range files {
			// The store's own: httpapi has an <entity>_list.go too, and
			// assembles no statement.
			if !strings.HasPrefix(p, genRoot+"/"+packageStore+"/") || !strings.HasSuffix(p, "_list.go") {
				continue
			}
			checked++
			// litFragments fails the test on a call whose argument is not a
			// string literal.
			if frags := litFragments(t, parsedStoreFile(t, string(src))); len(frags) == 0 {
				t.Errorf("%s: List assembles no statement text", p)
			}
		}
		if checked == 0 {
			t.Errorf("fixture %s has no <entity>_list.go: the check ran over nothing", fixture)
		}
	}
}

// TestStoreList_FilterNamedLikeAPaginationMember pins Generate's own refusal
// of a filter whose Go member name is Limit or After. The validator rejects
// such a schema since issue #115 (internal/validate's
// validateFilterListQueryMembers), so the schemas here are parsed without it:
// the subject is the second line of defence, for a caller that reaches
// Generate without validating, and the query type it would otherwise produce
// declares the member twice, in a file that does not compile.
//
// The members come from validate.ListQueryFixedMembers, the table the
// validator reads, so a member added to it without the matching case in
// planStoreListEntity fails here. "Limit" and "After" are kept as literal
// cases as well: a table that lost one would otherwise shrink the loop in
// silence.
func TestStoreList_FilterNamedLikeAPaginationMember(t *testing.T) {
	cases := []struct{ field, want string }{
		{"Limit", `store list: gen: entity "thing": filter "Limit" would be ThingListQuery's member Limit, which is the page size`},
		{"limit_", `store list: gen: entity "thing": filter "limit_" would be ThingListQuery's member Limit, which is the page size`},
		{"After", `store list: gen: entity "thing": filter "After" would be ThingListQuery's member After, which is the page cursor`},
	}
	for _, m := range validate.ListQueryFixedMembers() {
		want := fmt.Sprintf(`store list: gen: entity "thing": filter %q would be ThingListQuery's member %s, which is %s`, m.Name, m.Name, m.Role)
		cases = append(cases, struct{ field, want string }{m.Name, want})
	}
	for _, c := range cases {
		t.Run(c.field, func(t *testing.T) {
			s := parseUnvalidated(t, "entities:\n"+
				"  thing:\n"+
				"    fields:\n"+
				"      id: { type: uuid, pk: true }\n"+
				"      "+c.field+": { type: string, required: true }\n"+
				"    filters: ["+c.field+"]\n"+
				"    sort: [id]\n"+
				"    endpoints: [list]\n")
			files, err := Generate(s, testModulePath)
			if err == nil {
				t.Fatalf("Generate succeeded; it produced %d files, one of them declaring a member twice", len(files))
			}
			if err.Error() != c.want {
				t.Errorf("Generate error = %q, want %q", err.Error(), c.want)
			}
			if files != nil {
				t.Errorf("Generate returned files alongside its error")
			}
		})
	}
}

// TestListQueryFixedMembers_EqualWhatTheTemplateRenders is the link issue #115
// asks for between the list of members every <E>ListQuery has of its own
// (internal/validate's table, which the validator compares each filter's Go
// name with) and the template: for every entity of the fixture matrix that
// lists, the members of the rendered query type are one per filter, in
// declaration order, then exactly the table's, in order, and nothing else.
//
// A member added to templates/store_list.tmpl without a row in the table fails
// here, and so does a row the template does not declare -- the two ways the
// validator and the generator could stop agreeing about which filter names are
// free.
func TestListQueryFixedMembers_EqualWhatTheTemplateRenders(t *testing.T) {
	var want []string
	for _, m := range validate.ListQueryFixedMembers() {
		want = append(want, m.Name)
	}
	if !reflect.DeepEqual(want, []string{"Limit", "After"}) {
		t.Fatalf("validate.ListQueryFixedMembers names %v, want [Limit After]: update this literal with the table, deliberately", want)
	}

	checked := 0
	for _, name := range goldenCases {
		schema := loadFixture(t, name)
		files, err := Generate(schema, testModulePath)
		if err != nil {
			t.Fatalf("Generate %s: %v", name, err)
		}
		for _, e := range schema.Entities {
			if !e.HasList() {
				continue
			}
			path := genRoot + "/" + packageStore + "/" + e.Name + "_list.go"
			src, ok := files[path]
			if !ok {
				t.Fatalf("fixture %s: no %s for the listing entity %s", name, path, e.Name)
			}
			var members []string
			for _, m := range structMembers(t, parsedStoreFile(t, string(src)), e.GoName+"ListQuery") {
				members = append(members, strings.SplitN(m, " ", 2)[0])
			}
			var wantMembers []string
			for _, f := range e.Filters {
				wantMembers = append(wantMembers, f.Field.GoName)
			}
			wantMembers = append(wantMembers, want...)
			if !reflect.DeepEqual(members, wantMembers) {
				t.Errorf("fixture %s, %sListQuery: members = %v, want one per filter then %v: %v", name, e.GoName, members, want, wantMembers)
			}
			checked++
		}
	}
	if checked < 5 {
		t.Fatalf("only %d listing entities checked: the fixture matrix lost its listing entities", checked)
	}
}

// listEveryTypeSchema is a listing entity with one filter of every type a
// filter can have.
const listEveryTypeSchema = "entities:\n" +
	"  owner:\n" +
	"    fields:\n" +
	"      id: { type: uuid, pk: true }\n" +
	"    endpoints: [get]\n" +
	"  thing:\n" +
	"    fields:\n" +
	"      id:    { type: uuid, pk: true }\n" +
	"      s:     { type: string, required: true }\n" +
	"      t:     { type: text }\n" +
	"      i:     { type: int, required: true }\n" +
	"      b:     { type: bigint }\n" +
	"      f:     { type: float }\n" +
	"      d:     { type: decimal }\n" +
	"      flag:  { type: bool, required: true }\n" +
	"      at:    { type: timestamp, required: true }\n" +
	"      day:   { type: date }\n" +
	"      owner: { type: belongsTo, target: owner }\n" +
	"    filters: [s, t, i, b, f, d, flag, at, day, owner]\n" +
	"    sort: [id]\n" +
	"    endpoints: [list]\n"

// listFunc returns the declaration of the method List in f.
func listFunc(t *testing.T, f *ast.File) *ast.FuncDecl {
	t.Helper()

	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == "List" {
			return fn
		}
	}
	t.Fatal("the file declares no List")
	return nil
}

// TestStoreList_BoundValues pins every value List binds, in order, as the
// expression the generated code writes: a filter's value dereferenced, a time
// in UTC (plan B.11: pgx encodes a date from the zone of the value it is
// given, so a value in the host's zone could name another calendar day), the
// decoded cursor's keys, and the page size plus the peeked row.
func TestStoreList_BoundValues(t *testing.T) {
	src := renderedStoreFile(t, listEveryTypeSchema, "thing_list.go")
	var got []string
	ast.Inspect(listFunc(t, parsedStoreFile(t, src)), func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "bind" {
			got = append(got, types.ExprString(call.Args[0]))
		}
		return true
	})
	want := []string{
		"*q.S", "*q.T", "*q.I", "*q.B", "*q.F", "*q.D", "*q.Flag",
		"q.At.UTC()", "q.Day.UTC()", "*q.OwnerID",
		"cur.ID", "limit + 1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("List binds\n%q\nwant\n%q", got, want)
	}
}

// TestStoreList_Guards pins the conditions List tests at the top level of its
// body, in order. Each guard before the query is a way a request is refused
// without anything being sent: a page size out of range, a uuid or a decimal
// that is not valid (it binds NULL, `col = NULL` matches nothing, and the page
// would be empty without a word), and every value Postgres would refuse or be
// sent as another (issue #116): text with a NUL byte or invalid UTF-8
// (22021), a decimal outside numeric's range (22P03, or wrapped by pgx), a
// timestamp or a date outside what Postgres holds (22008, or wrapped by pgx).
// The cursor is decoded after them and before the first fragment of the
// statement is assembled.
//
// The conditions are the contract: a filter type without a line here has no
// guard, and the Postgres tier (testdata/drivers/store_filters) is what says
// each guard refuses exactly what its type needs.
func TestStoreList_Guards(t *testing.T) {
	src := renderedStoreFile(t, listEveryTypeSchema, "thing_list.go")
	fn := listFunc(t, parsedStoreFile(t, src))
	var got []string
	for _, stmt := range fn.Body.List {
		if s, ok := stmt.(*ast.IfStmt); ok {
			got = append(got, types.ExprString(s.Cond))
		}
	}
	want := []string{
		"err != nil",
		"limit == 0",
		"limit < 1 || limit > MaxLimit",
		"q.S != nil && strings.IndexByte(*q.S, 0) >= 0",
		"q.S != nil && !utf8.ValidString(*q.S)",
		"q.T != nil && strings.IndexByte(*q.T, 0) >= 0",
		"q.T != nil && !utf8.ValidString(*q.T)",
		"q.D != nil && !q.D.Valid",
		"q.D != nil && !numericFits(*q.D)",
		"q.At != nil && (q.At.Before(time.Date(-4713, time.November, 24, 0, 0, 0, 0, time.UTC)) || !q.At.Before(time.Date(294277, time.January, 1, 0, 0, 0, 0, time.UTC)))",
		"q.Day != nil && (q.Day.Before(time.Date(-4713, time.November, 24, 0, 0, 0, 0, time.UTC)) || !q.Day.Before(time.Date(5874898, time.January, 1, 0, 0, 0, 0, time.UTC)))",
		"q.OwnerID != nil && !q.OwnerID.Valid",
		`q.After != ""`,
		"q.S != nil", "q.T != nil", "q.I != nil", "q.B != nil", "q.F != nil",
		"q.D != nil", "q.Flag != nil", "q.At != nil", "q.Day != nil", "q.OwnerID != nil",
		`q.After != ""`,
		"err != nil",
		"err != nil",
		"len(items) <= limit",
		"err != nil",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("List's top-level conditions are\n%q\nwant\n%q", got, want)
	}
}

// TestStoreList_EnumGuardsTestTheText pins the two guards of an enum filter:
// its column is text, so a value of it is refused for what a text parameter
// is, and the conversion to string is what the check reads.
func TestStoreList_EnumGuardsTestTheText(t *testing.T) {
	src := renderedStoreFile(t, listFilterSchema("{ type: enum, values: [a, b], required: true }"), "thing_list.go")
	var got []string
	for _, stmt := range listFunc(t, parsedStoreFile(t, src)).Body.List {
		if s, ok := stmt.(*ast.IfStmt); ok {
			got = append(got, types.ExprString(s.Cond))
		}
	}
	want := []string{
		"err != nil",
		"limit == 0",
		"limit < 1 || limit > MaxLimit",
		"q.K != nil && strings.IndexByte(string(*q.K), 0) >= 0",
		"q.K != nil && !utf8.ValidString(string(*q.K))",
		`q.After != ""`,
		"q.K != nil",
		`q.After != ""`,
		"err != nil",
		"err != nil",
		"len(items) <= limit",
		"err != nil",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("List's top-level conditions are\n%q\nwant\n%q", got, want)
	}
}

// TestStoreList_NumericFitsOnlyForADecimalFilter pins when List defines the
// local function its decimal guard calls: with a decimal filter, and with no
// other, so that a listing without one carries no dead code.
func TestStoreList_NumericFitsOnlyForADecimalFilter(t *testing.T) {
	for _, tc := range []struct {
		field string
		want  bool
	}{
		{"{ type: decimal }", true},
		{"{ type: string }", false},
		{"{ type: timestamp }", false},
		{"{ type: uuid }", false},
	} {
		src := renderedStoreFile(t, listFilterSchema(tc.field), "thing_list.go")
		if got := strings.Contains(src, "numericFits"); got != tc.want {
			t.Errorf("a %s filter: List mentions numericFits = %v, want %v", tc.field, got, tc.want)
		}
	}
}

// TestNumericLimits pins the numbers the decimal guard is built from. The
// first two are numeric's own (src/include/utils/numeric.h); the third is the
// bit length of 10^147455 (131072 digits before the point and a scale of
// 16383 hold at most 147455 digits in all): a mantissa longer in bits than
// that has too many digits whatever its exponent.
func TestNumericLimits(t *testing.T) {
	if numericMaxIntegerDigits != 131072 || numericMaxScale != 16383 {
		t.Errorf("numeric's limits = %d digits, scale %d, want 131072 and 16383", numericMaxIntegerDigits, numericMaxScale)
	}
	if numericMaxBits != 489835 {
		t.Errorf("numericMaxBits = %d, want 489835", numericMaxBits)
	}
}
