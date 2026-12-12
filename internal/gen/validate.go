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
// two standard-library packages in the entity file, each conditional:
//
//   - unicode/utf8, for the length test: `max:` is a character limit
//     (varchar(n), internal/ddl; Postgres counts characters, not bytes), so
//     the generated code must count runes, and len(v) would refuse a string
//     the database accepts;
//   - strings, for the NUL search of a string or text member.
//
// usesRuneCount and usesStrings below are where those conditions live, so
// plan.go's authoritative import set (spec §5.2, §13) and the template cannot
// disagree about them. A json member's checks are not inlined in the entity
// file: they are one function, jsonbRefusal, declared once in model/
// validate.go when some entity has a json member (jsonbHelperFor), and each
// member's check is a call to it.
type validateMember struct {
	GoName string // input struct member name, e.g. "Title"
	Column string // wire name; the map key a failure is filed under (spec §6.9.2)

	// IsCreate is true for a CreateInput member and false for an UpdateInput
	// member. It selects which "missing" test spec §6.5 prescribes:
	// !Present() || IsNull() on CreateInput; IsNull() alone on UpdateInput,
	// where an absent key means "unchanged" (spec §6.6).
	IsCreate bool

	// Mandatory is f.IsMandatory() for a member on the wire
	// (ir.PresenceVisible), and false for a Hidden (readonly) one.
	// IsMandatory's own doc comment says it means something only for a
	// Visible member, and for a Hidden one the answer would be wrong to act
	// on: its value is set by a hook, which runs after the handler's Validate
	// in the fixed decode-Validate-transaction-BeforeX order, so requiring it
	// there would reject a request before the hook ever got the chance to
	// supply the value. The store's own Validate, after the hook, has the
	// same view of it; a readonly field the schema made required has a
	// default (spec §6.5), which is the value when the hook sets none.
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

	// CheckNUL and NULMessage carry issue #67's check for a string or text
	// member: a NUL byte is refused by Postgres in every text-carrying column
	// (SQLSTATE 22021, invalid byte sequence for encoding "UTF8": 0x00), and
	// that SQLSTATE is not mapped by spec §6.7, so a value the database is
	// certain to reject must be a 422 here instead of a 500 there -- the same
	// reasoning as enum membership above. An enum member has no such check:
	// its values exclude control characters at parse time (spec §13,
	// 2026-08-22), so the membership switch already refuses a NUL.
	CheckNUL   bool
	NULMessage string

	// CheckJSON is a json member: its value is handed to jsonbRefusal
	// (model/validate.go), which refuses every document jsonb would -- one
	// that is not JSON (a hook can set any bytes), invalid UTF-8 (22021), a
	// \u0000 escape (22P05), an unpaired surrogate escape (22P02) or a number
	// outside numeric's range (22003) -- with the message of the first it
	// meets. Issue #83 widened it from #67's NUL search: each of those is a
	// value Validate used to let through into an unmapped 500.
	CheckJSON bool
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
// the fields whose presence on this input type (per presenceOf --
// ir.Field.CreateInputPresence or UpdateInputPresence) is ir.PresenceVisible
// or ir.PresenceHidden. An Absent field (pk, version, an immutable field on
// UpdateInput) has no struct member to check.
//
// A Hidden (readonly) field has a member that is never decoded from a request
// -- DisallowUnknownFields rejects the key -- but a hook can set it, after the
// handler's Validate, and the store validates again once the hook has run
// (spec §6.5, §13, issue #96): so its value is held to what a visible
// member's is (length, enum, NUL, jsonb, and an explicit null against a NOT
// NULL column). What it is never held to is mandatoriness: before the hook
// has run it is legitimately absent, and a readonly field with no default
// that the schema made required is a schema error (§6.5), so no Hidden member
// is mandatory in a schema that validated.
//
// A field that survives that filter but has nothing at all for Validate to
// say -- optional, nullable, and not a string, text, json or enum -- is
// still dropped: the returned slice, and therefore the generated method,
// carries no dead branch for a member that can never fail.
func validateMembersFor(e *ir.Entity, presenceOf func(*ir.Field) ir.FieldPresence, isCreate bool) []validateMember {
	var out []validateMember
	for _, f := range e.Fields {
		presence := presenceOf(f)
		if presence != ir.PresenceVisible && presence != ir.PresenceHidden {
			continue
		}

		m := validateMember{
			GoName:   f.GoName,
			Column:   f.Column,
			IsCreate: isCreate,
			// Asked of a member on the wire only: see IsMandatory.
			Mandatory: presence == ir.PresenceVisible && f.IsMandatory(),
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
			m.CheckJSON = true
		}
		if f.Type == ir.FieldTypeEnum {
			m.IsEnum = true
			m.EnumGoType = f.EnumGoType
			m.EnumValues = f.EnumValues
			m.EnumMessage = "must be one of: " + enumValueList(f.EnumValues)
		}

		if !m.Mandatory && !m.NullCheck && !m.HasMax && !m.IsEnum && !m.CheckNUL && !m.CheckJSON {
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

// nulMessage is what a client is told when a string or text member carries a
// NUL. A json member's NUL has the same message, filed by jsonbRefusal.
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
// string or text.
func usesStrings(e *ir.Entity) bool {
	for _, m := range validatedMembers(e) {
		if m.CheckNUL {
			return true
		}
	}
	return false
}

// jsonbHelper is what model/validate.go's template needs to declare
// jsonbRefusal: every message it can answer with, as complete literals, and
// the numeric limits it holds a number to. It is nil, and the function is not
// declared, when no entity has a json member that Validate checks -- an
// unused unexported function is a staticcheck finding in the project that
// receives it.
type jsonbHelper struct {
	NUL         string
	InvalidJSON string
	InvalidUTF8 string
	Surrogate   string
	Number      string

	// MaxIntegerDigits and MaxScale are Postgres's numeric limits
	// (src/include/utils/numeric.h), the same two internal/validate holds a
	// json default to: 131072 digits before the decimal point, a scale of at
	// most 16383. MaxExponent is the largest exponent numeric_in reads at
	// all, INT_MAX/2, measured against PostgreSQL 17 (spec §13, 2026-12-12).
	MaxIntegerDigits int
	MaxScale         int
	MaxExponent      int
}

// jsonbHelperFor returns the helper s needs, or nil when no entity of s has a
// validated json member. It asks validatedMembers, the same question the
// entity template's own member list answers, so the helper exists exactly
// when some Validate calls it.
func jsonbHelperFor(s *ir.Schema) *jsonbHelper {
	for _, e := range s.Entities {
		for _, m := range validatedMembers(e) {
			if m.CheckJSON {
				return &jsonbHelper{
					NUL:              nulMessage,
					InvalidJSON:      "must be valid JSON",
					InvalidUTF8:      "must be valid UTF-8",
					Surrogate:        "must not contain an unpaired UTF-16 surrogate escape",
					Number:           "must not contain a number outside the supported range",
					MaxIntegerDigits: 131072,
					MaxScale:         16383,
					MaxExponent:      1073741823,
				}
			}
		}
	}
	return nil
}

// imports returns the standard-library packages jsonbRefusal needs, which are
// model/validate.go's whole import set; nil for a nil helper.
func (h *jsonbHelper) imports() []string {
	if h == nil {
		return nil
	}
	return []string{"encoding/json", "strconv", "strings", "unicode/utf8"}
}
