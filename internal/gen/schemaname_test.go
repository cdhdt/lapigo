package gen

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"regexp"
	"sync"
	"testing"
)

// issuedSchemas holds every name uniqueSchemaName has returned in this
// process. checkIssuedSchema consults it, so the statements that create and
// drop a schema refuse a name that was typed instead of drawn.
var issuedSchemas sync.Map

// schemaSuffixBytes is what uniqueSchemaName appends to a prefix: an
// underscore and 16 hex characters.
const schemaSuffixBytes = 1 + 16

// uniqueSchemaName returns prefix plus an underscore and 16 random hex
// characters: the name of a Postgres schema no other run shares. Postgres
// silently truncates an identifier at 63 bytes, which would make two long
// prefixes collide again, so a name past that fails the test instead.
func uniqueSchemaName(t *testing.T, prefix string) string {
	t.Helper()
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatalf("random schema suffix: %v", err)
	}
	name := prefix + "_" + hex.EncodeToString(b[:])
	if len(name) > maxSchemaNameBytes {
		t.Fatalf("schema name %q is %d bytes: Postgres would truncate it at %d", name, len(name), maxSchemaNameBytes)
	}
	issuedSchemas.Store(name, struct{}{})
	return name
}

// checkIssuedSchema returns an error unless name was returned by
// uniqueSchemaName in this process. It is what holds the call sites to the
// helper: schemaResetSQL and schemaDropSQL are the only way the database
// tiers build a schema statement, and both go through it.
func checkIssuedSchema(name string) error {
	if _, ok := issuedSchemas.Load(name); !ok {
		return fmt.Errorf("schema name %q was not drawn from uniqueSchemaName: "+
			"a name shared by every run lets two runs against one database drop each other's schema (issue #93)", name)
	}
	return nil
}

// schemaResetSQL returns the statements that give the connection an empty
// schema called name and point its search_path there. It fails the test when
// name was not drawn from uniqueSchemaName.
func schemaResetSQL(t *testing.T, name string) string {
	t.Helper()
	if err := checkIssuedSchema(name); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`DROP SCHEMA IF EXISTS %[1]q CASCADE; CREATE SCHEMA %[1]q; SET search_path TO %[1]q;`, name)
}

// schemaDropSQL returns the statement that removes the schema called name. It
// fails the test when name was not drawn from uniqueSchemaName.
func schemaDropSQL(t *testing.T, name string) string {
	t.Helper()
	if err := checkIssuedSchema(name); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`DROP SCHEMA IF EXISTS %q CASCADE`, name)
}

// TestUniqueSchemaName pins the helper and nothing else: the name it returns
// is the prefix, an underscore and 16 lowercase hex characters, and two calls
// return different names. It does not notice a call site that stopped calling
// the helper. Call sites are held to it at run time instead: every schema
// statement the database tiers run is built by schemaResetSQL or
// schemaDropSQL, which refuse a name uniqueSchemaName did not return
// (TestCheckIssuedSchema pins that refusal). That guard fires only where a
// database is configured, which CI makes mandatory.
func TestUniqueSchemaName(t *testing.T) {
	re := regexp.MustCompile(`^lapigo_validate_max\_[0-9a-f]{16}$`)
	a := uniqueSchemaName(t, "lapigo_validate_max")
	b := uniqueSchemaName(t, "lapigo_validate_max")
	if !re.MatchString(a) {
		t.Errorf("first name = %q, want it to match %s", a, re)
	}
	if !re.MatchString(b) {
		t.Errorf("second name = %q, want it to match %s", b, re)
	}
	if a == b {
		t.Errorf("two calls returned the same name %q: concurrent runs would collide", a)
	}
}

// TestCheckIssuedSchema pins the guard that makes the call sites, not only
// the helper, refuse a fixed schema name: a name is accepted only when this
// process drew it from uniqueSchemaName. A literal, a bare prefix, and a
// well-formed but hand-typed name are all refused with the same text.
func TestCheckIssuedSchema(t *testing.T) {
	if err := checkIssuedSchema(uniqueSchemaName(t, "lapigo_validate_max")); err != nil {
		t.Errorf("a name drawn from uniqueSchemaName was refused: %v", err)
	}
	for name, want := range map[string]string{
		"lapigo_validate_max":                  `schema name "lapigo_validate_max" was not drawn from uniqueSchemaName: a name shared by every run lets two runs against one database drop each other's schema (issue #93)`,
		"lapigo_validate_max_0123456789abcdef": `schema name "lapigo_validate_max_0123456789abcdef" was not drawn from uniqueSchemaName: a name shared by every run lets two runs against one database drop each other's schema (issue #93)`,
	} {
		err := checkIssuedSchema(name)
		if err == nil {
			t.Errorf("checkIssuedSchema(%q) = nil, want an error", name)
			continue
		}
		if err.Error() != want {
			t.Errorf("checkIssuedSchema(%q) =\n%s\nwant\n%s", name, err.Error(), want)
		}
	}
}

// TestSchemaSQL pins the statements the database tiers run for a drawn name.
func TestSchemaSQL(t *testing.T) {
	name := uniqueSchemaName(t, "lapigo_validate_max")
	wantReset := `DROP SCHEMA IF EXISTS "` + name + `" CASCADE; CREATE SCHEMA "` + name + `"; SET search_path TO "` + name + `";`
	if got := schemaResetSQL(t, name); got != wantReset {
		t.Errorf("schemaResetSQL =\n%s\nwant\n%s", got, wantReset)
	}
	wantDrop := `DROP SCHEMA IF EXISTS "` + name + `" CASCADE`
	if got := schemaDropSQL(t, name); got != wantDrop {
		t.Errorf("schemaDropSQL =\n%s\nwant\n%s", got, wantDrop)
	}
}
