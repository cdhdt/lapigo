package ddl

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"testing"
)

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
	if len(name) > 63 {
		t.Fatalf("schema name %q is %d bytes: Postgres would truncate it at 63", name, len(name))
	}
	return name
}

// TestUniqueSchemaName pins the shape of the throwaway Postgres schema names
// the database tiers use. A fixed name made two concurrent runs against one
// database drop each other's schema mid-test (issue #93); the contract is the
// prefix, an underscore and 16 lowercase hex characters, different on every
// call, so a unique-per-run name cannot silently regress to a constant.
func TestUniqueSchemaName(t *testing.T) {
	re := regexp.MustCompile(`^lapigo_apply_canonical\_[0-9a-f]{16}$`)
	a := uniqueSchemaName(t, "lapigo_apply_canonical")
	b := uniqueSchemaName(t, "lapigo_apply_canonical")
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
