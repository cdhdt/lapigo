package gen

import "github.com/cdhdt/lapigo/internal/ir"

// The httpapi body concern: body.go, the reading of a request body -- media
// type, the 1 MiB bound, UTF-8, one JSON object with exact keys (step 8 plan,
// A.2, task 3). It has no per-entity file.
//
// body.go exists when some entity declares create or update, the two endpoints
// that read a body; a get and a delete read none (plan B.13). It declares
// readJSONObject and the two constants it is written with. What it does not
// know is the input types: it walks the members of the object and hands each,
// by its exact key, to a function the handler writes (the closure of tasks 8
// and 9), whose switch is built from bodyMembersFor.

var httpapiBodyConcern = httpapiConcern{
	Name:      "body",
	PlanFixed: planHTTPAPIBodyFixed,
	Declared:  httpapiBodyDeclared,
	Pending:   httpapiBodyPending,
}

// readsBody reports whether e has an endpoint that reads a request body.
func readsBody(e *ir.Entity) bool { return e.HasCreate() || e.HasUpdate() }

// bodyImports is body.go's import set, sorted: it uses nothing of the project,
// because readJSONObject does not know an input type. Each path is accounted
// for in wantBodyHTTPImports.
var bodyImports = []string{
	"bytes", "encoding/json", "errors", "io", "mime", "net/http", "strconv", "unicode/utf8",
}

// planHTTPAPIBodyFixed plans body.go when some entity creates or updates.
func planHTTPAPIBodyFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	if !anyEntityHTTP(s, readsBody) {
		return nil, nil
	}
	imports := append([]string(nil), bodyImports...)
	return []OutputFile{httpapiStubFile(httpapiFixedFilePath("body"), "httpapi/body.go", imports, nil)}, nil
}

// httpapiBodyDeclared is what the body concern's template emits for s (plan
// A.3): the bound, the reason of an unknown member and the reader, all three
// whenever the file exists.
func httpapiBodyDeclared(s *ir.Schema) []string {
	if !anyEntityHTTP(s, readsBody) {
		return nil
	}
	return []string{"maxBodyBytes", "unknownField", "readJSONObject"}
}

// httpapiBodyPending is what spec §5.6 predicts for the body concern and no
// template emits yet: nothing, now that body.go is written.
func httpapiBodyPending(*ir.Schema) []string { return nil }

// bodyMember is one member a request body may carry for an input type: the
// exact JSON key (the column, spec §6.9.2), the Go field of the input struct it
// fills, and the reason given for a value of the wrong type. The handler's
// member function (tasks 8 and 9) is one case per bodyMember, and a key that is
// the case of none is unknownField.
type bodyMember struct {
	Key, GoName, Reason string
}

// bodyMembersFor returns the members of e's input type that are on the wire:
// those presence calls ir.PresenceVisible, in declaration order. A hidden
// member (readonly, `json:"-"`) is in the struct for a hook and not on the
// wire, an absent one (the key, the version, an immutable field on update) is
// not in the struct, and neither is a case of the closure: a client that names
// either gets unknownField, which is what keeps it from setting them
// (CLAUDE.md, "no mass assignment"; spec §6.5).
//
// presence is ir.Field.CreateInputPresence or UpdateInputPresence, the same
// function inputMembersFor is given: the question is asked in one place per
// input type, and this list is its answer, never a second derivation.
func bodyMembersFor(e *ir.Entity, presence func(*ir.Field) ir.FieldPresence) []bodyMember {
	var out []bodyMember
	for _, f := range e.Fields {
		if presence(f) != ir.PresenceVisible {
			continue
		}
		out = append(out, bodyMember{Key: f.Column, GoName: f.GoName, Reason: bodyMemberReason(f)})
	}
	return out
}

// bodyMemberReason is the reason a body member of f's type that cannot be read
// is refused with (plan A.5): the one sentence a client sees under `fields`,
// fixed per type so that it never carries a word of encoding/json, time or
// pgtype.
//
// It is never empty: the member function of a handler answers "" for "taken",
// so an empty reason would read a refusal as success. A json member accepts any
// valid JSON, which readJSONObject has already checked, so its reason is
// unreachable and exists to keep that rule; an out-of-range type, which the IR
// does not produce, gets a generic one rather than a panic or a silence.
func bodyMemberReason(f *ir.Field) string {
	switch f.Type {
	case ir.FieldTypeUUID:
		return "must be a UUID string"
	case ir.FieldTypeString, ir.FieldTypeText, ir.FieldTypeEnum:
		return "must be a string"
	case ir.FieldTypeInt:
		return "must be an integer from -2147483648 to 2147483647"
	case ir.FieldTypeBigint:
		return "must be an integer from -9223372036854775808 to 9223372036854775807"
	case ir.FieldTypeFloat:
		return "must be a finite number"
	case ir.FieldTypeDecimal:
		return "must be a decimal number"
	case ir.FieldTypeBool:
		return "must be true or false"
	case ir.FieldTypeTimestamp, ir.FieldTypeDate:
		return "must be an RFC 3339 timestamp"
	case ir.FieldTypeJSON:
		return "must be valid JSON"
	default:
		return "has an invalid value"
	}
}
