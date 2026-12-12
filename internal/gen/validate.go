package gen

import (
	"fmt"
	"strings"

	"github.com/cdhdt/lapigo/internal/ir"
)

// This file is step 7's other half of spec §6.5 (issue #28): the generated
// Validate() error method on CreateInput and UpdateInput. Step 6 (input.go)
// built the structs and Optional[T] because hooks could not type-check
// without them; nothing here changes either. What this file adds is the
// method that actually enforces spec §6.5's "Question 2" (which members are
// mandatory), the Go half of §3.1's `max:` check, enum membership, and
// §6.6's rule that an explicit null is rejected against a member whose
// column does not accept NULL.
//
// validateMember mirrors input.go's inputMember: one field's contribution to
// a generated Validate method, computed once here so the template only
// selects among a small, enumerated set of shapes (spec §5.1) and never
// re-derives "is this member mandatory" or "does this column accept null"
// on its own. Every message a check can emit is a complete literal string,
// computed here at generation time from the schema's own Max and
// EnumValues -- never built with fmt.Sprintf in the generated code.
//
// What a check needs beyond what CreateInput/UpdateInput already import is
// three standard-library packages, each conditional:
//
//   - unicode/utf8, for the length test: `max:` is a character limit
//     (varchar(n), internal/ddl; Postgres counts characters, not bytes), so
//     the generated code must count runes, and len(v) would refuse a string
//     the database accepts;
//   - strings, for the NUL search of a string, text or json member;
//   - bytes, for the reader a json member's decoder walks.
//
// usesRuneCount, usesStrings and usesBytes below are where the three
// conditions live, so plan.go's authoritative import set (spec §5.2, §13) and
// the template cannot disagree about them.
type validateMember struct {
	GoName string // input struct member name, e.g. "Title"
	Column string // wire name; the map key a failure is filed under (spec §6.9.2)

	// IsCreate is true for a CreateInput member and false for an UpdateInput
	// member. It selects which "missing" test spec §6.5 prescribes:
	// !Present() || IsNull() on CreateInput; IsNull() alone on UpdateInput,
	// where an absent key means "unchanged" (spec §6.6).
	IsCreate bool

	// Mandatory is f.IsMandatory(). Asking it is safe here specifically
	// because validateMembersFor only ever builds a validateMember for a
	// field whose presence on THIS input type is ir.PresenceVisible --
	// IsMandatory's own doc comment says it means something only for such a
	// member, and is moot (not wrong) for anything else. A Hidden
	// (readonly) member's value is set by a hook, and a hook runs after
	// Validate in the fixed decode-Validate-transaction-BeforeX order, so
	// checking mandatoriness on it here would reject a request before the
	// hook ever got the chance to supply the value.
	Mandatory bool

	// NullCheck is true for a member that is optional (not Mandatory) but
	// whose column does not accept NULL: `required: true` with a
	// `default:` (spec §3.1, §6.5) is exactly that shape -- absence is
	// fine, because the default supplies the value at insert, but an
	// explicit null is not, because the column is NOT NULL. A Mandatory
	// member's own null case is already covered by its "missing" test
	// above (a null there means "required", not "must not be null"), so
	// the two are mutually exclusive by construction.
	NullCheck bool

	// HasMax, Max and MaxMessage carry spec §3.1's Go half of `max:`: the
	// database gets varchar(n) (internal/ddl), and this is the check that
	// keeps a client from ever discovering the mismatch as an unmapped
	// 500 from Postgres (spec §6.7). Max is a number of characters, the
	// unit varchar(n) uses, so the template counts runes.
	HasMax     bool
	Max        int
	MaxMessage string

	// IsEnum, EnumGoType, EnumValues and EnumMessage carry the enum
	// membership check (spec §6.5, §6.7): the CHECK constraint is the
	// database's backstop, not the first line, because a violation there is
	// a 500 through §6.7's mapping, and §6.7's whole point is that a client
	// error must not become one. EnumValues lets the template build a
	// switch over the field's own generated constants
	// (model_entity.tmpl's EnumGoType+GoName), so a schema value is never
	// compared as a bare string at runtime.
	IsEnum      bool
	EnumGoType  string
	EnumValues  []ir.EnumValue
	EnumMessage string

	// CheckNUL, CheckJSONNUL and NULMessage carry issue #67's check: a NUL
	// byte is refused by Postgres in every text-carrying column (SQLSTATE
	// 22021, invalid byte sequence for encoding "UTF8": 0x00) and a \u0000
	// escape is refused by jsonb in any string or key of a document
	// (22P05), and neither SQLSTATE is mapped by spec §6.7, so a value the
	// database is certain to reject must be a 422 here instead of a 500
	// there -- the same reasoning as enum membership above.
	//
	// CheckNUL is a string or text member: the value is searched for a NUL
	// byte. CheckJSONNUL is a json member: the document's tokens are walked
	// and each decoded string (keys included) is searched, which is what
	// tells a real \u0000 escape from the five characters of "\\u0000" (an
	// escaped backslash followed by u0000), a difference no search of the raw
	// text could make without re-implementing the JSON string grammar. The
	// decoder runs with UseNumber: without it a number outside float64's
	// range (1e400, which jsonb accepts) makes Token fail and the walk stop,
	// so a NUL later in the document was never examined. The
	// two are mutually exclusive, and an enum member has neither: its
	// values exclude control characters at parse time (spec §13,
	// 2026-08-22), so the membership switch already refuses a NUL.
	CheckNUL     bool
	CheckJSONNUL bool
	NULMessage   string
}

// createValidateMembers returns e's CreateInput members that Validate must
// check, in declaration order (spec §5.3: never a map).
func createValidateMembers(e *ir.Entity) []validateMember {
	return validateMembersFor(e, (*ir.Field).CreateInputPresence, true)
}

// updateValidateMembers returns e's UpdateInput members that Validate must
// check, in declaration order.
func updateValidateMembers(e *ir.Entity) []validateMember {
	return validateMembersFor(e, (*ir.Field).UpdateInputPresence, false)
}

// validateMembersFor walks e.Fields once, in declaration order, and keeps
// only the fields whose presence on this input type (per presenceOf --
// ir.Field.CreateInputPresence or UpdateInputPresence) is
// ir.PresenceVisible: an Absent field (pk, version, an immutable field on
// UpdateInput) has no struct member to check, and a Hidden (readonly) field
// has a member but it is never decoded from a request -- DisallowUnknownFields
// rejects the key -- so nothing about it is ever "missing" or "null" in the
// sense Validate exists to catch (spec §6.5's "off the wire, not out of the
// struct").
//
// A field that survives that filter but has nothing at all for Validate to
// say -- optional, nullable, and not a string, text, json or enum -- is
// still dropped: the returned slice, and therefore the generated method,
// carries no dead branch for a member that can never fail.
func validateMembersFor(e *ir.Entity, presenceOf func(*ir.Field) ir.FieldPresence, isCreate bool) []validateMember {
	var out []validateMember
	for _, f := range e.Fields {
		if presenceOf(f) != ir.PresenceVisible {
			continue
		}

		m := validateMember{
			GoName:    f.GoName,
			Column:    f.Column,
			IsCreate:  isCreate,
			Mandatory: f.IsMandatory(),
		}
		m.NullCheck = !m.Mandatory && !f.Nullable

		if f.Type == ir.FieldTypeString && f.Max != nil {
			m.HasMax = true
			m.Max = *f.Max
			m.MaxMessage = fmt.Sprintf("must be at most %d characters", *f.Max)
		}
		switch f.Type {
		case ir.FieldTypeString, ir.FieldTypeText:
			m.CheckNUL = true
			m.NULMessage = nulMessage
		case ir.FieldTypeJSON:
			m.CheckJSONNUL = true
			m.NULMessage = nulMessage
		}
		if f.Type == ir.FieldTypeEnum {
			m.IsEnum = true
			m.EnumGoType = f.EnumGoType
			m.EnumValues = f.EnumValues
			m.EnumMessage = "must be one of: " + enumValueList(f.EnumValues)
		}

		if !m.Mandatory && !m.NullCheck && !m.HasMax && !m.IsEnum && !m.CheckNUL && !m.CheckJSONNUL {
			continue
		}
		out = append(out, m)
	}
	return out
}

// enumValueList renders values' own written names (never their Go
// identifiers) joined for a client-facing message, in the schema's own
// declaration order -- the same order model_entity.tmpl emits their
// generated constants in.
func enumValueList(values []ir.EnumValue) string {
	names := make([]string, len(values))
	for i, v := range values {
		names[i] = v.Name.Value
	}
	return strings.Join(names, ", ")
}

// nulMessage is what a client is told when a string, text or json member
// carries a NUL. One sentence for all three: a json member's NUL arrives as
// the escape \u0000 inside a string or a key, and the client's remedy is the
// same.
const nulMessage = "must not contain a NUL character"

// validatedMembers returns every member of every input type e actually has
// (HasCreate/HasUpdate) that Validate checks, create's first. It is what the
// import predicates below ask, and it asks the same two functions the
// template does, so the import set that plan.go computes from them cannot say
// something the rendered file does not.
func validatedMembers(e *ir.Entity) []validateMember {
	var members []validateMember
	if e.HasCreate() {
		members = append(members, createValidateMembers(e)...)
	}
	if e.HasUpdate() {
		members = append(members, updateValidateMembers(e)...)
	}
	return members
}

// usesRuneCount reports whether e's generated model file contains a length
// check, and therefore references utf8.RuneCountInString: some member of an
// input type e actually has is a string with a `max:` that Validate checks.
func usesRuneCount(e *ir.Entity) bool {
	for _, m := range validatedMembers(e) {
		if m.HasMax {
			return true
		}
	}
	return false
}

// usesStrings reports whether e's generated model file contains a NUL search,
// and therefore references strings.Contains: some validated member is a
// string, text or json.
func usesStrings(e *ir.Entity) bool {
	for _, m := range validatedMembers(e) {
		if m.CheckNUL || m.CheckJSONNUL {
			return true
		}
	}
	return false
}

// usesBytes reports whether e's generated model file walks a json document,
// and therefore references bytes.NewReader: some validated member is a json.
func usesBytes(e *ir.Entity) bool {
	for _, m := range validatedMembers(e) {
		if m.CheckJSONNUL {
			return true
		}
	}
	return false
}
