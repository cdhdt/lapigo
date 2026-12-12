package validate

import (
	"fmt"
	"unicode"
	"unicode/utf8"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
	"github.com/cdhdt/lapigo/internal/source"
)

// leadingDigitHint is the one fix for every leading-digit diagnostic: the
// name has to change, and the reason it is not obvious is that the Go name
// drops underscores, so the digit is the first thing left once they are gone.
const leadingDigitHint = "a Go identifier cannot begin with a digit, and the Go name drops every underscore; " +
	"rename it so that its first character after any underscores is a letter (spec §5.6)"

// beginsWithDigit reports whether s, a generated Go identifier, starts with a
// digit -- which Go does not accept, so a declaration named s fails to parse.
//
// The identifier grammar (internal/parse's identifierPattern,
// `^[A-Za-z_][A-Za-z0-9_]*$`) lets `_1x` through: it starts with an
// underscore, and goName drops underscores, so its Go name is `1x` (issue
// #78). Any Unicode digit counts, not only 0-9, because the Go spec makes an
// identifier's first character a letter or `_` and nothing else; an enum
// value is not held to the grammar, so its Go name may start with one.
func beginsWithDigit(s string) bool {
	r, size := utf8.DecodeRuneInString(s)
	return size > 0 && unicode.IsDigit(r)
}

// validateLeadingDigits reports spec §5.6's "leading digits": every name of e
// whose generated Go identifier begins with a digit, at the name's own span.
// "Reject, never mangle" -- the Go name is not repaired with a prefix, which
// would make it a function of the generator's version.
//
// What is checked is the identifier the generator emits, not the schema name's
// Go name in isolation. For an entity or a field the two are the same, and
// for a belongsTo the identifier is the foreign-key field's `<Name>ID`. For an
// enum value they differ, and the identifier wins: a constant is
// EnumGoType + GoName, so a value `1x` on entity `article` field `status` is
// `ArticleStatus1x`, valid Go, and stays legal. Rejecting it would refuse
// every value like `2fa` or `4k` that compiles, and the issue's own criterion
// is the computed identifier, not the raw value.
//
// One name is reported once. A belongsTo is a field and a relation on the
// same span, so the field, which comes first, speaks for both. An enum type
// and its constants are built on the entity's Go name and the constants on the
// type's, so a name already reported takes everything built on it with it:
// reporting each would bury the one name to rename under its consequences,
// and collisions among such names are excluded for the same reason (names.go,
// and spec §13 2026-09-09's second finding on PR #39).
func validateLeadingDigits(e *ir.Entity, file string, diags *diag.Diagnostics) {
	reported := make(map[source.Pos]bool)
	for _, m := range entityMembers(e) {
		if !beginsWithDigit(m.goName) || reported[m.pos] {
			continue
		}
		reported[m.pos] = true
		diags.Add(diag.Diagnostic{
			Severity:  diag.Error,
			File:      file,
			Pos:       m.pos,
			EndColumn: m.end.Column,
			Message:   fmt.Sprintf("%s of entity %q has Go name %q, which begins with a digit", m.label, e.Name, m.goName),
			Hint:      leadingDigitHint,
		})
	}

	var entityBad, typeBad bool
	for _, d := range entityPackageDecls(e) {
		bad := beginsWithDigit(d.goName)
		switch d.kind {
		case "entity":
			entityBad, typeBad = bad, bad
		case "enum type":
			typeBad = entityBad || bad
			bad = bad && !entityBad
		default: // "enum value"
			bad = bad && !typeBad
		}
		if !bad {
			continue
		}
		diags.Add(diag.Diagnostic{
			Severity:  diag.Error,
			File:      file,
			Pos:       d.pos,
			EndColumn: d.end.Column,
			Message:   fmt.Sprintf("%s %q has Go name %q, which begins with a digit", d.kind, d.label, d.goName),
			Hint:      leadingDigitHint,
		})
	}
}
