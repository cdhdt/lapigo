package gen

import (
	"reflect"
	"strings"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// wantBodyHTTPImports is the exact import set the plan must carry for
// httpapi/body.go (see wantHTTPAPIImports), each path there for one thing the
// file does: bytes, the reader the token walk runs over; encoding/json, that
// walk and the RawMessage it hands each member; errors, errors.As for the 413;
// io, ReadAll; mime, the Content-Type; net/http, the request, MaxBytesReader and
// its error; strconv, the bound in the 413's message and the hex of a surrogate
// escape; unicode/utf8, the UTF-8 check. No project package: readJSONObject
// does not know the input types, the handler's closure does.
func wantBodyHTTPImports(path, modulePath string) []string {
	if !strings.HasSuffix(path, "/httpapi/body.go") {
		return nil
	}
	return []string{
		"bytes", "encoding/json", "errors", "io", "mime", "net/http", "strconv", "unicode/utf8",
	}
}

// TestHTTPAPIBodyDeclarations_Conditions: body.go and its three declarations
// exist when some entity declares create or update, and for no other endpoint
// (a get or a delete reads no body, plan B.13). Written, they are declared and
// nothing is pending.
func TestHTTPAPIBodyDeclarations_Conditions(t *testing.T) {
	all := []string{"maxBodyBytes", "unknownField", "readJSONObject"}
	cases := []struct {
		name      string
		endpoints []string
		want      []string
	}{
		{"list, get and delete read no body", []string{"list, get, delete"}, nil},
		{"create", []string{"create"}, all},
		{"update", []string{"update"}, all},
		{"update on the second entity", []string{"list", "update"}, all},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			schema := loadSchemaFromYAML(t, httpapiEndpointsSchema(t, c.endpoints...))
			assertStringSetsEqual(t, "the body concern's declarations", httpapiBodyDeclared(schema), c.want)
			if got := httpapiBodyPending(schema); len(got) != 0 {
				t.Errorf("the body concern still lists %v as pending", got)
			}
		})
	}
}

// TestHTTPAPIBodyPlan_FileFollowsTheNames: the file is planned exactly when its
// names are declared, on every fixture, and carries the imports above.
func TestHTTPAPIBodyPlan_FileFollowsTheNames(t *testing.T) {
	for name := range httpapiFixturePaths {
		t.Run(name, func(t *testing.T) {
			schema := loadFixture(t, name)
			files, err := planHTTPAPIBodyFixed(schema, testModulePath)
			if err != nil {
				t.Fatal(err)
			}
			declared := httpapiBodyDeclared(schema)
			if len(files) > 1 || (len(files) == 1) != (len(declared) == 3) {
				t.Errorf("%d file(s) planned for %v", len(files), declared)
			}
			for _, f := range files {
				if f.Template != "httpapi/body.go" || f.Package != packageHTTPAPI {
					t.Errorf("%s: template %q, package %q", f.Path, f.Template, f.Package)
				}
				if want := wantBodyHTTPImports(f.Path, testModulePath); !reflect.DeepEqual(f.Imports, want) {
					t.Errorf("%s: Imports = %v, want %v", f.Path, f.Imports, want)
				}
			}
		})
	}
}

// bodyMemberLines renders members as "Key GoName: Reason" lines, so that a
// whole list is compared to a literal.
func bodyMemberLines(members []bodyMember) []string {
	out := make([]string, 0, len(members))
	for _, m := range members {
		out = append(out, m.Key+" "+m.GoName+": "+m.Reason)
	}
	return out
}

func createPresence(f *ir.Field) ir.FieldPresence { return f.CreateInputPresence() }
func updatePresence(f *ir.Field) ir.FieldPresence { return f.UpdateInputPresence() }

// TestBodyMembersFor_Full pins the members of the four input types of the full
// fixture, in declaration order, each with its wire key (the column), its Go
// name and the reason a value of the wrong type is refused with (plan A.5).
// What is not on the wire -- the primary key, the version, a readonly field,
// and on update an immutable one -- is not in the list, and that is what keeps
// a client from setting it (CLAUDE.md, "no mass assignment").
func TestBodyMembersFor_Full(t *testing.T) {
	schema := loadFixture(t, "full")
	article, user := schema.Lookup("article"), schema.Lookup("user")

	wantArticle := []string{
		"title Title: must be a string",
		"body Body: must be a string",
		"summary Summary: must be a string",
		"status Status: must be a string",
		"views Views: must be an integer from -2147483648 to 2147483647",
		"rank Rank: must be an integer from -9223372036854775808 to 9223372036854775807",
		"score Score: must be a finite number",
		"price Price: must be a decimal number",
		"featured Featured: must be true or false",
		"lang Lang: must be a string",
		"visibility Visibility: must be a string",
		"due_on DueOn: must be an RFC 3339 timestamp",
		"metadata Metadata: must be valid JSON",
		"author_id AuthorID: must be a UUID string",
	}
	cases := []struct {
		name     string
		entity   *ir.Entity
		presence func(*ir.Field) ir.FieldPresence
		want     []string
	}{
		// No slug (readonly), no created_at (readonly), no id, no version.
		{"article create", article, createPresence, wantArticle},
		{"article update", article, updatePresence, wantArticle},
		{"user create", user, createPresence, []string{
			"email Email: must be a string",
			"handle Handle: must be a string",
		}},
		// handle is immutable: a member of create, none of update.
		{"user update", user, updatePresence, []string{
			"email Email: must be a string",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := bodyMemberLines(bodyMembersFor(c.entity, c.presence)); !reflect.DeepEqual(got, c.want) {
				t.Errorf("members:\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

// TestBodyMembersFor_UsesPresence: the list is whatever the presence function
// says is visible, in declaration order, and nothing else. A version that asked
// "is it the primary key" instead would pass the full fixture and fail here,
// where the function says the key is on the wire.
func TestBodyMembersFor_UsesPresence(t *testing.T) {
	user := loadFixture(t, "full").Lookup("user")

	everything := func(*ir.Field) ir.FieldPresence { return ir.PresenceVisible }
	if got, want := bodyMemberLines(bodyMembersFor(user, everything)), []string{
		"id ID: must be a UUID string",
		"email Email: must be a string",
		"handle Handle: must be a string",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("all visible:\n got %q\nwant %q", got, want)
	}

	// Hidden is not visible: a hidden member has `json:"-"` and no key.
	hidden := func(*ir.Field) ir.FieldPresence { return ir.PresenceHidden }
	if got := bodyMembersFor(user, hidden); len(got) != 0 {
		t.Errorf("all hidden: %v, want none", got)
	}
	absent := func(*ir.Field) ir.FieldPresence { return ir.PresenceAbsent }
	if got := bodyMembersFor(user, absent); len(got) != 0 {
		t.Errorf("all absent: %v, want none", got)
	}

	onlyHandle := func(f *ir.Field) ir.FieldPresence {
		if f.Name.Value == "handle" {
			return ir.PresenceVisible
		}
		return ir.PresenceAbsent
	}
	if got, want := bodyMemberLines(bodyMembersFor(user, onlyHandle)), []string{"handle Handle: must be a string"}; !reflect.DeepEqual(got, want) {
		t.Errorf("only handle:\n got %q\nwant %q", got, want)
	}
}

// TestBodyMembersFor_Shapes: the types full does not reach -- a belongsTo whose
// scalar takes the target's text key, a bigint version's absence, a date, an
// enum with an underscored value -- and an entity that updates without
// creating.
func TestBodyMembersFor_Shapes(t *testing.T) {
	schema := loadFixture(t, "http_shapes")

	if got, want := bodyMemberLines(bodyMembersFor(schema.Lookup("item"), createPresence)), []string{
		"code Code: must be a string",
		"label Label: must be a string",
		"qty Qty: must be an integer from -2147483648 to 2147483647",
		"big Big: must be an integer from -9223372036854775808 to 9223372036854775807",
		"ratio Ratio: must be a finite number",
		"amount Amount: must be a decimal number",
		"active Active: must be true or false",
		"seen_at SeenAt: must be an RFC 3339 timestamp",
		"due_on DueOn: must be an RFC 3339 timestamp",
		"kind Kind: must be a string",
		"owner_id OwnerID: must be a string",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("item create:\n got %q\nwant %q", got, want)
	}

	if got, want := bodyMemberLines(bodyMembersFor(schema.Lookup("page"), updatePresence)), []string{
		"title Title: must be a string",
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("page update:\n got %q\nwant %q", got, want)
	}
}

// TestBodyMemberReason_EveryType pins plan A.5's table of reasons for a body
// member, whole, for every field type, and that the reason is never empty: the
// member function of a generated handler answers "" for "taken", so an empty
// reason would read a refused value as accepted. An out-of-range type answers a
// reason too, an obviously generic one, and never "".
func TestBodyMemberReason_EveryType(t *testing.T) {
	cases := []struct {
		typ  ir.FieldType
		want string
	}{
		{ir.FieldTypeUUID, "must be a UUID string"},
		{ir.FieldTypeString, "must be a string"},
		{ir.FieldTypeText, "must be a string"},
		{ir.FieldTypeInt, "must be an integer from -2147483648 to 2147483647"},
		{ir.FieldTypeBigint, "must be an integer from -9223372036854775808 to 9223372036854775807"},
		{ir.FieldTypeFloat, "must be a finite number"},
		{ir.FieldTypeDecimal, "must be a decimal number"},
		{ir.FieldTypeBool, "must be true or false"},
		{ir.FieldTypeTimestamp, "must be an RFC 3339 timestamp"},
		{ir.FieldTypeDate, "must be an RFC 3339 timestamp"},
		{ir.FieldTypeJSON, "must be valid JSON"},
		{ir.FieldTypeEnum, "must be a string"},
		{ir.FieldType(99), "has an invalid value"},
	}
	for _, c := range cases {
		t.Run(c.typ.String(), func(t *testing.T) {
			if got := bodyMemberReason(&ir.Field{Type: c.typ}); got != c.want {
				t.Errorf("bodyMemberReason(%s) = %q, want %q", c.typ, got, c.want)
			}
		})
	}
}
