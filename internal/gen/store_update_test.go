package gen

import (
	"reflect"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// wantUpdateImports is the exact import set the plan must carry for each store
// file the update concern owns (see wantStoreImports): <entity>_update.go, and
// nothing else, because the concern has no fixed file.
//
// Every entity of the fixtures that declare `update` has a uuid key, so the
// set is the same for all of them but for the copy the committed hook is
// given, which names math/big for a decimal member and slices for a json one
// (article and ledger have both); TestStoreUpdateEntityImports_Shapes pins the
// shapes that differ (a key of another type, an entity with nothing to set).
func wantUpdateImports(path, modulePath string) []string {
	const (
		pgx    = "github.com/jackc/pgx/v5"
		pgtype = "github.com/jackc/pgx/v5/pgtype"
	)
	switch {
	case strings.HasSuffix(path, "/store/article_update.go"), strings.HasSuffix(path, "/store/ledger_update.go"):
		// article has a decimal and a json member (nullable), ledger the same
		// two required: the copy the committed hook is given names math/big
		// and slices, as Create's does.
		return []string{"context", "errors", modulePath + "/internal/gen/model", "fmt", pgx, pgtype, "log/slog", "math/big", "slices"}
	case strings.HasSuffix(path, "_update.go"):
		// In the order sort.Strings gives, which is the order the plan carries.
		return []string{"context", "errors", modulePath + "/internal/gen/model", "fmt", pgx, pgtype, "log/slog"}
	}
	return nil
}

// TestStoreUpdateDeclarations_Full pins, whole, what the update concern's
// template emits for the full fixture: one Update method per entity that
// declares `update`, and nothing pending.
func TestStoreUpdateDeclarations_Full(t *testing.T) {
	schema := loadFixture(t, "full")
	assertStringSetsEqual(t, "the update concern's declarations", storeUpdateConcern.Declared(schema),
		[]string{"ArticleStore.Update", "UserStore.Update"})
	if storeUpdateConcern.Pending != nil {
		t.Errorf("the update concern still predicts declarations it does not emit: %v", storeUpdateConcern.Pending(schema))
	}
}

// TestStoreUpdateDeclarations_Conditions pins the emission condition of Update
// on one-entity schemas that differ in one endpoint.
func TestStoreUpdateDeclarations_Conditions(t *testing.T) {
	cases := []struct {
		endpoints string
		want      []string
	}{
		{"", nil},
		{"get, list, create, delete", nil},
		{"update", []string{"ThingStore.Update"}},
		{"list, get, create, update, delete", []string{"ThingStore.Update"}},
	}
	for _, c := range cases {
		t.Run("endpoints_"+c.endpoints, func(t *testing.T) {
			schema := loadSchemaFromYAML(t, storeEndpointsSchema(c.endpoints))
			assertStringSetsEqual(t, "the update concern's declarations", storeUpdateConcern.Declared(schema), c.want)
		})
	}
}

// updateDeclaration returns the line of src that declares recv's Update
// method, or "" when there is none.
func updateDeclaration(t *testing.T, src []byte, recv string) string {
	t.Helper()
	for _, line := range strings.Split(string(src), "\n") {
		if strings.HasPrefix(line, "func (s *"+recv+") Update(") {
			return line
		}
	}
	return ""
}

// TestStoreUpdate_Signatures pins Update's declaration, whole, for the three
// shapes of the version parameter (plan B.2): an int32 version, an int64 one,
// and none. Comparing the whole line is what tells `ifMatch *int32` from
// `ifMatch int32`, from `ifMatch *int64`, and from no parameter at all.
func TestStoreUpdate_Signatures(t *testing.T) {
	cases := []struct {
		fixture, file, recv, want string
	}{
		{
			"full", "article_update.go", "ArticleStore",
			"func (s *ArticleStore) Update(ctx context.Context, id pgtype.UUID, in *model.ArticleUpdateInput, ifMatch *int32) (*model.Article, error) {",
		},
		{
			"full", "user_update.go", "UserStore",
			"func (s *UserStore) Update(ctx context.Context, id pgtype.UUID, in *model.UserUpdateInput) (*model.User, error) {",
		},
		{
			"store_shapes", "task_update.go", "TaskStore",
			"func (s *TaskStore) Update(ctx context.Context, id pgtype.UUID, in *model.TaskUpdateInput, ifMatch *int64) (*model.Task, error) {",
		},
		{
			"no_list", "event_update.go", "EventStore",
			"func (s *EventStore) Update(ctx context.Context, id pgtype.UUID, in *model.EventUpdateInput) (*model.Event, error) {",
		},
	}
	for _, c := range cases {
		t.Run(c.fixture+"/"+c.file, func(t *testing.T) {
			files, err := Generate(loadFixture(t, c.fixture), testModulePath)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			src, ok := files["internal/gen/store/"+c.file]
			if !ok {
				t.Fatalf("no %s in the output", c.file)
			}
			if got := updateDeclaration(t, src, c.recv); got != c.want {
				t.Errorf("Update is declared as\n%s\nwant\n%s", got, c.want)
			}
		})
	}
}

// TestStoreUpdate_MembersAreTheUpdateInputMembers pins that the columns Update
// can write are exactly the members of the entity's UpdateInput, the same
// members, in the same order: a member the struct has and Update does not read
// is a field a client sets and the store ignores, and one Update reads that
// the struct does not have is code that does not compile.
func TestStoreUpdate_MembersAreTheUpdateInputMembers(t *testing.T) {
	for _, fixture := range []string{"full", "no_list", "store_shapes"} {
		schema := loadFixture(t, fixture)
		for _, e := range schema.Entities {
			if !e.HasUpdate() {
				continue
			}
			t.Run(fixture+"/"+e.Name, func(t *testing.T) {
				inputs, err := updateInputMembers(e)
				if err != nil {
					t.Fatalf("updateInputMembers: %v", err)
				}
				var want []string
				for _, m := range inputs {
					want = append(want, m.GoName)
				}
				members, err := storeUpdateMembers(e)
				if err != nil {
					t.Fatalf("storeUpdateMembers: %v", err)
				}
				var got []string
				for _, m := range members {
					got = append(got, m.GoName)
				}
				if !reflect.DeepEqual(got, want) {
					t.Errorf("Update writes %v, want %v", got, want)
				}
			})
		}
	}
}

// TestStoreUpdate_Members pins what Update does with each member of the
// article: the column it writes, in declaration order, and whether the value
// is bound as a UTC instant. The table is a literal, not recomputed from the
// IR it is checked against.
func TestStoreUpdate_Members(t *testing.T) {
	e := loadFixture(t, "full").Lookup("article")
	if e == nil {
		t.Fatal(`the full fixture must declare an entity named "article"`)
	}
	type member struct{ goName, assign, bind string }
	want := []member{
		{"Title", "`\"title\" = `", "v"},
		{"Body", "`\"body\" = `", "v"},
		{"Summary", "`\"summary\" = `", "v"},
		{"Status", "`\"status\" = `", "v"},
		{"Slug", "`\"slug\" = `", "v"},
		{"Views", "`\"views\" = `", "v"},
		{"Rank", "`\"rank\" = `", "v"},
		{"Score", "`\"score\" = `", "v"},
		{"Price", "`\"price\" = `", "v"},
		{"Featured", "`\"featured\" = `", "v"},
		{"Lang", "`\"lang\" = `", "v"},
		{"Visibility", "`\"visibility\" = `", "v"},
		{"CreatedAt", "`\"created_at\" = `", "v.UTC()"},
		{"DueOn", "`\"due_on\" = `", "v.UTC()"},
		{"Metadata", "`\"metadata\" = `", "v"},
		{"AuthorID", "`\"author_id\" = `", "v"},
	}
	members, err := storeUpdateMembers(e)
	if err != nil {
		t.Fatalf("storeUpdateMembers: %v", err)
	}
	var got []member
	for _, m := range members {
		got = append(got, member{m.GoName, m.Assign, m.BindArg})
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("article's update members =\n%v\nwant\n%v", got, want)
	}
}

// TestStoreUpdateEntityImports_Shapes pins <entity>_update.go's import set for
// the shapes the full fixture does not reach: a key whose type has no import
// and one that has another, because the key type is the one thing in the file
// that varies with the schema.
func TestStoreUpdateEntityImports_Shapes(t *testing.T) {
	const (
		modelImp = testModulePath + "/internal/gen/model"
		pgx      = "github.com/jackc/pgx/v5"
	)
	cases := []struct {
		name, key string
		want      []string
	}{
		{"string key", "{ type: string, pk: true, max: 20 }", []string{"context", "errors", modelImp, "fmt", pgx, "log/slog"}},
		{"date key", "{ type: date, pk: true }", []string{"context", "errors", modelImp, "fmt", pgx, "log/slog", "time"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			schema := loadSchemaFromYAML(t, "entities:\n"+
				"  thing:\n"+
				"    fields:\n"+
				"      id: "+c.key+"\n"+
				"      title: { type: string, required: true }\n"+
				"    endpoints: [update]\n")
			files, err := plan(schema, testModulePath)
			if err != nil {
				t.Fatalf("plan: %v", err)
			}
			var got []string
			found := false
			for _, f := range files {
				if f.Path == "internal/gen/store/thing_update.go" {
					got, found = f.Imports, true
				}
			}
			if !found {
				t.Fatal("the plan carries no thing_update.go")
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("thing_update.go imports = %v, want %v", got, c.want)
			}
		})
	}
}

// TestStoreUpdate_TimeKeyIsBoundInUTC pins that Update binds a time.Time key
// in UTC, as Get does (plan B.11): pgx encodes a date from the zone of the
// value it is given, so a key in the host's zone would name another calendar
// day than the instant it stands for.
func TestStoreUpdate_TimeKeyIsBoundInUTC(t *testing.T) {
	schema := loadSchemaFromYAML(t, "entities:\n"+
		"  thing:\n"+
		"    fields:\n"+
		"      day: { type: date, pk: true }\n"+
		"      title: { type: string, required: true }\n"+
		"    endpoints: [update]\n")
	files, err := Generate(schema, testModulePath)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	var binds []string
	for _, line := range strings.Split(string(files["internal/gen/store/thing_update.go"]), "\n") {
		if strings.Contains(line, "b.bind(day") || strings.Contains(line, "b.bind(id") {
			binds = append(binds, strings.TrimSpace(line))
		}
	}
	want := []string{"b.bind(id.UTC())", "b.bind(id.UTC())"}
	if !reflect.DeepEqual(binds, want) {
		t.Errorf("the key is bound as %v, want %v (once in the update, once in the empty-patch select)", binds, want)
	}
}

// TestStoreUpdate_NothingToSetCompiles is the entity every member of which is
// off the update path (the key, the version, an immutable field): its
// UpdateInput is empty, so every PATCH is an empty one. The generated Update
// must still type-check -- the SET list's counter would be declared and unused
// if the template emitted it for no member.
func TestStoreUpdate_NothingToSetCompiles(t *testing.T) {
	buildGenerated(t, `
entities:
  pin:
    fields:
      id:    { type: uuid, pk: true }
      label: { type: string, required: true, immutable: true }
      rev:   { type: int, required: true, version: true }
    endpoints: [get, update]
`)
}

// TestPlanStoreUpdateEntity_RefusesABacktick is the guard behind Update's SQL
// being raw string literals, seen refusing: a backtick in an identifier would
// end the literal and let the rest of the name into the file as code. The
// parser's grammar cannot produce one, so the schema is loaded and then given
// one, the way the day the grammar widens would.
func TestPlanStoreUpdateEntity_RefusesABacktick(t *testing.T) {
	const raw = "gen: SQL text contains a backtick, which cannot appear in a raw string literal"
	cases := []struct {
		name   string
		poison func(*ir.Entity)
		want   string
	}{
		{
			"table",
			func(e *ir.Entity) { e.Table = "a`b" },
			`gen: entity "article" update: ` + raw,
		},
		{
			"member column",
			func(e *ir.Entity) {
				for _, f := range e.Fields {
					if f.Name.Value == "title" {
						f.Column = "a`b"
					}
				}
			},
			`gen: entity "article" update: field "title": ` + raw,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := loadFixture(t, "full").Lookup("article")
			if e == nil {
				t.Fatal(`the full fixture must declare an entity named "article"`)
			}
			c.poison(e)
			files, err := planStoreUpdateEntity(e, testModulePath)
			if files != nil {
				t.Errorf("planStoreUpdateEntity returned files alongside its error: %v", files)
			}
			if err == nil {
				t.Fatal("planStoreUpdateEntity accepted a backtick in an identifier")
			}
			if err.Error() != c.want {
				t.Errorf("error = %q, want %q", err.Error(), c.want)
			}
		})
	}
}

// TestStoreUpdate_CommittedHookCopyIsDeep pins, whole, what the generated
// Update does and says about the row AfterUpdateCommitted is handed, for the
// entity that has a nullable member of every kind the copy must rebuild
// (article: a pointer to a string, to an int, to a float, to a decimal, to a
// time, to a json value, to a uuid). It was `committed := row`, a shallow copy
// that a hook could write through to change what Update returns, while
// Create's copy was deep; a write must return the row the database holds
// whichever of the two it is (spec §7.5, rule 1).
func TestStoreUpdate_CommittedHookCopyIsDeep(t *testing.T) {
	files, err := Generate(loadFixture(t, "full"), testModulePath)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	lines := strings.Split(string(files["internal/gen/store/article_update.go"]), "\n")
	start, end := -1, -1
	for i, line := range lines {
		if strings.HasPrefix(line, "\t// The transaction is committed:") {
			start = i
		}
		if start >= 0 && line == "\treturn &row, nil" {
			end = i
			break
		}
	}
	if start < 0 || end < 0 {
		t.Fatalf("the committed hook's call was not found in:\n%s", files["internal/gen/store/article_update.go"])
	}
	got := strings.Join(lines[start:end], "\n")
	want := "\t// The transaction is committed: nothing a hook does from here can undo\n" +
		"\t// it, so a panic must not turn it into an error the caller may retry.\n" +
		"\t// The hook gets a copy, so that nothing it does reaches what the caller\n" +
		"\t// receives. The assignment copies every member that is a plain value; a\n" +
		"\t// member that is a pointer, or owns memory behind one, is rebuilt below, so\n" +
		"\t// the hook has none of the caller's memory to write to.\n" +
		"\tcommitted := row\n" +
		"\tif row.Body != nil {\n" +
		"\t\tv := *row.Body\n" +
		"\t\tcommitted.Body = &v\n" +
		"\t}\n" +
		"\tif row.Summary != nil {\n" +
		"\t\tv := *row.Summary\n" +
		"\t\tcommitted.Summary = &v\n" +
		"\t}\n" +
		"\tif row.Slug != nil {\n" +
		"\t\tv := *row.Slug\n" +
		"\t\tcommitted.Slug = &v\n" +
		"\t}\n" +
		"\tif row.Rank != nil {\n" +
		"\t\tv := *row.Rank\n" +
		"\t\tcommitted.Rank = &v\n" +
		"\t}\n" +
		"\tif row.Score != nil {\n" +
		"\t\tv := *row.Score\n" +
		"\t\tcommitted.Score = &v\n" +
		"\t}\n" +
		"\tif row.Price != nil {\n" +
		"\t\tv := *row.Price\n" +
		"\t\tif v.Int != nil {\n" +
		"\t\t\tv.Int = new(big.Int).Set(v.Int)\n" +
		"\t\t}\n" +
		"\t\tcommitted.Price = &v\n" +
		"\t}\n" +
		"\tif row.DueOn != nil {\n" +
		"\t\tv := *row.DueOn\n" +
		"\t\tcommitted.DueOn = &v\n" +
		"\t}\n" +
		"\tif row.Metadata != nil {\n" +
		"\t\tv := *row.Metadata\n" +
		"\t\tv = slices.Clone(v)\n" +
		"\t\tcommitted.Metadata = &v\n" +
		"\t}\n" +
		"\tif row.AuthorID != nil {\n" +
		"\t\tv := *row.AuthorID\n" +
		"\t\tcommitted.AuthorID = &v\n" +
		"\t}\n" +
		"\tfunc() {\n" +
		"\t\tdefer func() {\n" +
		"\t\t\tif r := recover(); r != nil {\n" +
		"\t\t\t\tslog.ErrorContext(callerCtx, \"after update committed hook panicked\", \"entity\", \"article\", \"panic\", r)\n" +
		"\t\t\t}\n" +
		"\t\t}()\n" +
		"\t\th.AfterUpdateCommitted(callerCtx, &committed)\n" +
		"\t}()"
	if got != want {
		t.Errorf("the committed hook's copy in article_update.go is\n%s\nwant\n%s", got, want)
	}
}

// TestStoreUpdate_CommittedHookCopyForRequiredMembers pins the copy for the
// members the model holds by value but that still share memory: the required
// json (a byte slice) and the required decimal (a *big.Int), and, for the
// nullable enum, the pointer to a plain value, rebuilt as a string is.
func TestStoreUpdate_CommittedHookCopyForRequiredMembers(t *testing.T) {
	files, err := Generate(loadFixture(t, "store_copies"), testModulePath)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	lines := strings.Split(string(files["internal/gen/store/ledger_update.go"]), "\n")
	start, end := -1, -1
	for i, line := range lines {
		if line == "\tcommitted := row" {
			start = i
		}
		if start >= 0 && line == "\tfunc() {" {
			end = i
			break
		}
	}
	if start < 0 || end < 0 {
		t.Fatalf("the committed hook's copy was not found in:\n%s", files["internal/gen/store/ledger_update.go"])
	}
	got := strings.Join(lines[start:end], "\n")
	want := "\tcommitted := row\n" +
		"\tcommitted.Payload = slices.Clone(row.Payload)\n" +
		"\tif row.Amount.Int != nil {\n" +
		"\t\tcommitted.Amount.Int = new(big.Int).Set(row.Amount.Int)\n" +
		"\t}\n" +
		"\tif row.Kind != nil {\n" +
		"\t\tv := *row.Kind\n" +
		"\t\tcommitted.Kind = &v\n" +
		"\t}"
	if got != want {
		t.Errorf("the committed hook's copy in ledger_update.go is\n%s\nwant\n%s", got, want)
	}
}

// TestStoreWriteMethods_BeginErrorIsWrappedAlike pins the two lines that follow
// db.Begin in Create, Update and Delete: the error is wrapped the same way in
// all three, through mapWriteError, as every other error of a write is. Begin
// carries no SQLSTATE, so mapWriteError hands it back unchanged and the
// behaviour does not differ; the shape did, in Update.
func TestStoreWriteMethods_BeginErrorIsWrappedAlike(t *testing.T) {
	files, err := Generate(loadFixture(t, "full"), testModulePath)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	cases := []struct{ file, want string }{
		{"article_create.go", "\ttx, err := db.Begin(ctx)\n\tif err != nil {\n\t\treturn nil, fmt.Errorf(\"article create: %w\", mapWriteError(err))\n\t}"},
		{"article_update.go", "\ttx, err := db.Begin(ctx)\n\tif err != nil {\n\t\treturn nil, fmt.Errorf(\"article update: %w\", mapWriteError(err))\n\t}"},
		{"article_delete.go", "\ttx, err := db.Begin(txCtx)\n\tif err != nil {\n\t\treturn nil, fmt.Errorf(\"article delete: %w\", mapWriteError(err))\n\t}"},
	}
	for _, c := range cases {
		lines := strings.Split(string(files["internal/gen/store/"+c.file]), "\n")
		var got string
		for i, line := range lines {
			if strings.HasPrefix(line, "\ttx, err := db.Begin(") && i+3 < len(lines) {
				got = strings.Join(lines[i:i+4], "\n")
			}
		}
		if got != c.want {
			t.Errorf("%s: the lines after Begin are\n%s\nwant\n%s", c.file, got, c.want)
		}
	}
}
