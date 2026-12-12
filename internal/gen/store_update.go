package gen

import (
	"fmt"
	"strings"

	"github.com/cdhdt/lapigo/internal/ir"
)

// The store's update concern: one <entity>_update.go per entity that declares
// `update` (step 7 plan, A.2, task 6). It has no fixed file.
//
// Update is the one write whose statement depends on the request twice over:
// which columns it sets is whichever members of the <Entity>UpdateInput are
// Present() once BeforeUpdate has run (spec §6.5, "the store selects the
// columns ... from Present()"), and whether it carries a version predicate is
// whether the caller passed an If-Match (spec §6.6). The statement is
// therefore assembled at run time by the sqlBuilder of sql.go, from fragments
// this file computes -- each a literal in the generated code -- in the order
// the entity declares its fields (plan B.4), so that the text is a function of
// which members are present and nothing else.

var storeUpdateConcern = storeConcern{
	Name:       "update",
	PlanEntity: planStoreUpdateEntity,
	Declared:   storeUpdateDeclared,
	Pending:    nil,
}

// storeUpdateMember is one column Update can set: one member of the entity's
// UpdateInput.
type storeUpdateMember struct {
	// GoName is the member's name in model.<Entity>UpdateInput.
	GoName string
	// Assign is the raw string literal of the statement fragment that opens
	// the assignment (`"title" = `, backticks included), the placeholder
	// following it.
	Assign string
	// BindArg is the expression Update binds for a present, non-null value,
	// given the value as `v`: `v`, or `v.UTC()` for a timestamp or a date
	// (plan B.11: every time.Time the store binds is bound in UTC).
	BindArg string
}

// storeUpdateData is what templates/store_update.tmpl renders. Every decision
// is made here, in Go (spec §5.1): the template substitutes names and loops
// over the members, which are already in declaration order.
type storeUpdateData struct {
	fileData

	GoName     string
	EntityName string
	StoreType  string
	ScanFunc   string

	// PKType is the key parameter's type; PKArg the expression bound as the
	// key (`id`, or `id.UTC()` for a time key).
	PKType string
	PKArg  string
	// IfMatchType is the type of the ifMatch parameter, `*int32` or `*int64`,
	// and empty on an entity with no version column, which has no parameter.
	IfMatchType string

	// Members are the columns Update can set, in declaration order. Empty when
	// every field of the entity is off the update path.
	Members []storeUpdateMember

	// The statement fragments, each a raw string literal.
	//
	// UpdateHead opens the UPDATE; VersionBump follows the SET list on a
	// versioned entity (empty otherwise); WhereKey, WhereVersion and
	// Returning finish it. SelectHead, WhereKey, WhereVersion and ForUpdate
	// are the empty-patch statement (plan B.5).
	UpdateHead   string
	VersionBump  string
	WhereKey     string
	WhereVersion string
	Returning    string
	SelectHead   string
	ForUpdate    string

	// Error formats: Go string literals, the entity's name already in them.
	NilInputMessage string
	ErrFormat       string
	PanicMessage    string
	EntityLiteral   string

	// Copies are the members of the model that the copy handed to
	// AfterUpdateCommitted must rebuild, in declaration order: the same list,
	// from the same function, as Create's, so that the two committed hooks give
	// the same guarantee.
	Copies []storeCreateCopy
}

// planStoreUpdateEntity plans <entity>_update.go for an entity that declares
// `update`.
func planStoreUpdateEntity(e *ir.Entity, modulePath string) ([]OutputFile, error) {
	if !e.HasUpdate() {
		return nil, nil
	}

	// The copy the committed hook is given is Create's (committedCopies): a
	// decimal member names math/big, a json one slices.
	copies := committedCopies(e)
	base := []string{"context", "errors", "fmt", "log/slog", pgxImport, modelImportPath(modulePath)}
	for _, c := range copies {
		if c.Numeric {
			base = append(base, "math/big")
		}
		if c.JSON {
			base = append(base, "slices")
		}
	}
	imports, err := storeImportsFor([]*ir.Field{e.PK}, base...)
	if err != nil {
		return nil, fmt.Errorf("gen: entity %q update: %w", e.Name, err)
	}

	data := storeUpdateData{
		fileData:   fileData{Package: packageStore, Imports: imports, Entity: e},
		GoName:     e.GoName,
		EntityName: e.Name,
		PKType:     storeGoType(e.PK),
		PKArg:      "id",
		Copies:     copies,
	}
	data.StoreType, data.ScanFunc, _ = storeTypeIdents(e.GoName)
	members, err := storeUpdateMembers(e)
	if err != nil {
		return nil, err
	}
	data.Members = members
	if e.PK.Type == ir.FieldTypeTimestamp || e.PK.Type == ir.FieldTypeDate {
		// The same rule as Get's (plan B.11): pgx encodes a date from the zone
		// of the value it is given.
		data.PKArg = "id.UTC()"
	}

	// The entity's name is an operand of a format string, so a percent sign in
	// it would be read as a verb; the identifier grammar has none, and
	// doubling it keeps that from being the only thing that says so.
	named := strings.ReplaceAll(e.Name, "%", "%%")
	data.ErrFormat = goString(named + " update: %w")
	data.NilInputMessage = goString(e.Name + " update: nil input")
	data.PanicMessage = goString("after update committed hook panicked")
	data.EntityLiteral = goString(e.Name)

	table, key := sqlIdent(e.Table), sqlIdent(e.PK.Column)
	cols := selectColumns(e)

	// lit renders statement text as the raw string literal the template
	// writes it as. The first refusal (a backtick) is kept and returned after
	// the fragments are built, so that the list below reads as the statement.
	var rawErr error
	lit := func(parts ...string) string {
		s, err := goRawString(strings.Join(parts, ""))
		if err != nil && rawErr == nil {
			rawErr = fmt.Errorf("gen: entity %q update: %w", e.Name, err)
		}
		return s
	}
	data.UpdateHead = lit("UPDATE ", table, " SET ")
	data.WhereKey = lit(" WHERE ", key, " = ")
	data.Returning = lit(" RETURNING ", cols)
	data.SelectHead = lit("SELECT ", cols, " FROM ", table, " WHERE ", key, " = ")
	data.ForUpdate = lit(" FOR UPDATE")
	if e.Version != nil {
		version := sqlIdent(e.Version.Column)
		data.IfMatchType = "*" + e.Version.ValueGoType()
		data.VersionBump = lit(", ", version, " = ", version, " + 1")
		data.WhereVersion = lit(" AND ", version, " = ")
	}
	if rawErr != nil {
		return nil, rawErr
	}

	return []OutputFile{{
		Path:     storeEntityFilePath(e, "update"),
		Package:  packageStore,
		Imports:  imports,
		Template: "store/entity_update.go",
		Data:     data,
	}}, nil
}

// storeUpdateMembers returns the columns Update can set for e: every field
// that has a member in <Entity>UpdateInput, in declaration order. It asks the
// same question input.go's updateInputMembers asks -- ir.Field.UpdateInputPresence
// -- and a test pins that the two lists are the same, so the struct a hook
// receives and the columns the store writes cannot drift.
//
// A readonly field is among them: it is off the wire, not out of the struct
// (spec §6.5), and a hook that sets it must see it written.
func storeUpdateMembers(e *ir.Entity) ([]storeUpdateMember, error) {
	var out []storeUpdateMember
	for _, f := range e.Fields {
		if f.UpdateInputPresence() == ir.PresenceAbsent {
			continue
		}
		assign, err := goRawString(sqlIdent(f.Column) + " = ")
		if err != nil {
			return nil, fmt.Errorf("gen: entity %q update: field %q: %w", e.Name, f.Name.Value, err)
		}
		m := storeUpdateMember{GoName: f.GoName, Assign: assign, BindArg: "v"}
		if f.Type == ir.FieldTypeTimestamp || f.Type == ir.FieldTypeDate {
			m.BindArg = "v.UTC()"
		}
		out = append(out, m)
	}
	return out, nil
}

// storeUpdateDeclared is what the update concern's template emits for s (spec
// §5.6 as completed by the step 7 plan, B.3), keyed as declarationSet keys it:
// one Update method per entity that declares `update`.
func storeUpdateDeclared(s *ir.Schema) []string {
	var out []string
	for _, e := range s.Entities {
		if e.HasUpdate() {
			storeType, _, _ := storeTypeIdents(e.GoName)
			out = append(out, storeType+".Update")
		}
	}
	return out
}
