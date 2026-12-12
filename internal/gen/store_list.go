package gen

import (
	"fmt"
	"strings"

	"github.com/cdhdt/lapigo/internal/ir"
)

// The store's list concern: list.go and one <entity>_list.go per entity that
// declares `list` (step 7 plan, A.2, task 4). The cursor codec is not here:
// it is planned by planStoreCursorFiles, and List only calls it.
//
//   - list.go (some entity lists): the page size every list shares,
//     DefaultLimit and MaxLimit, and ErrInvalidQuery, which a query the store
//     refuses before it sends anything wraps.
//   - <entity>_list.go (every entity that lists): <Entity>ListQuery, one
//     pointer per declared filter plus Limit and After, and List.
//
// List's statement is assembled at run time from literal fragments (plan B.4,
// spec §7.3): the filters present in the query, in declaration order, then the
// keyset predicate when there is a cursor, the sort and the limit. The text is
// a function of which filters are present and of whether there is a cursor, and
// of nothing else, so the driver prepares one statement per combination
// actually used.

const (
	// storeDefaultLimit is the page size of a query that names none (spec
	// §6.8).
	storeDefaultLimit = 20
	// storeMaxLimit is the largest page a store returns. It is applied by the
	// store itself, so a direct call (escape hatch 3) is bounded as well as a
	// request (spec §6.8; CLAUDE.md: "limit is capped by the generator").
	storeMaxLimit = 100
)

var storeListConcern = storeConcern{
	Name:       "list",
	PlanFixed:  planStoreListFixed,
	PlanEntity: planStoreListEntity,
	Declared:   storeListDeclared,
	Pending:    storeListPending,
}

// storeListFixedData is what templates/store_list.tmpl's list.go renders.
type storeListFixedData struct {
	fileData

	DefaultLimit int
	MaxLimit     int
}

// planStoreListFixed plans list.go when some entity declares `list`.
func planStoreListFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	if !anyEntity(s, (*ir.Entity).HasList) {
		return nil, nil
	}
	imports := []string{"errors"}
	return []OutputFile{{
		Path:     storeFixedFilePath("list"),
		Package:  packageStore,
		Imports:  imports,
		Template: "store/list.go",
		Data: storeListFixedData{
			fileData:     fileData{Package: packageStore, Imports: imports},
			DefaultLimit: storeDefaultLimit,
			MaxLimit:     storeMaxLimit,
		},
	}}, nil
}

// storeListFilter is one filter of an entity's ListQuery, with every decision
// the template would otherwise make already taken.
type storeListFilter struct {
	// GoName is the ListQuery member's name; Type its type without the
	// pointer, as package store writes it; Column the wire name, which the
	// messages and the comment call the filter.
	GoName string
	Type   string
	Column string

	// Where is the fragment of statement text that precedes the bound value,
	// already a raw string literal: `"status" = `.
	Where string
	// Bind is the expression whose value is bound. A time is bound in UTC
	// (plan B.11): pgx encodes a date from the zone of the value it is given,
	// so a value in the host's zone would name another calendar day than the
	// instant it stands for.
	Bind string

	// CheckValid is true for a filter whose type has a Valid flag (uuid,
	// decimal): an invalid one binds NULL, `col = NULL` matches no row, and
	// the page would be empty without a word.
	CheckValid bool
	// CheckNUL is true for a string or text filter: Postgres refuses a
	// parameter holding U+0000 with SQLSTATE 22021, which would surface as a
	// server error for a value the caller chose.
	CheckNUL bool
	// InvalidFormat and NULFormat are the Go string literals of the errors for
	// the two checks above.
	InvalidFormat string
	NULFormat     string
}

// storeListKey is one sort key as List binds it from a decoded cursor.
type storeListKey struct {
	// Bind is the expression whose value is bound: the decoded cursor's
	// member. A time in it is already UTC (the decoder normalises it).
	Bind string
}

// storeListEntityData is what templates/store_list.tmpl's entity_list.go
// renders.
type storeListEntityData struct {
	fileData

	GoName     string
	EntityName string
	StoreType  string
	ScanFunc   string
	ListQuery  string
	// EncodeFunc and DecodeFunc are the entity's cursor codec (PR #64).
	EncodeFunc string
	DecodeFunc string
	// DecodedType is the type DecodeFunc returns: the sort-key values of a
	// cursor, in the order the keyset predicate binds them.
	DecodedType string

	Filters []storeListFilter
	Keys    []storeListKey

	// SelectSQL is the statement up to the optional WHERE, KeysetOpen the
	// fragment that opens the keyset predicate and OrderSQL the sort and the
	// start of the limit, all raw string literals.
	SelectSQL  string
	KeysetOpen string
	OrderSQL   string

	// Direction is the sort's single direction in words, for the comment:
	// "descending" or "ascending". Operator is the comparison it implies.
	Direction string
	Operator  string

	// ErrFormat is the Go string literal of "<name> list: %w"; LimitFormat the
	// one of the page size's error.
	ErrFormat   string
	LimitFormat string
}

// storeValueGoType is the type of f's value as package store writes it: what a
// ListQuery member points at. Field.ValueGoType answers for package model,
// where an enum's type is a bare name; in the store it is model.<Name>.
func storeValueGoType(f *ir.Field) string {
	if f.Type == ir.FieldTypeEnum {
		return "model." + f.EnumGoType
	}
	return f.ValueGoType()
}

// planStoreListEntity plans <entity>_list.go for an entity that declares
// `list`.
func planStoreListEntity(e *ir.Entity, modulePath string) ([]OutputFile, error) {
	if !e.HasList() {
		return nil, nil
	}
	data, err := storeListEntityDataOf(e, modulePath)
	if err != nil {
		return nil, err
	}
	return []OutputFile{{
		Path:     storeEntityFilePath(e, "list"),
		Package:  packageStore,
		Imports:  data.Imports,
		Template: "store/entity_list.go",
		Data:     data,
	}}, nil
}

func storeListEntityDataOf(e *ir.Entity, modulePath string) (storeListEntityData, error) {
	data := storeListEntityData{
		GoName:     e.GoName,
		EntityName: e.Name,
	}
	data.StoreType, data.ScanFunc, data.ListQuery = storeTypeIdents(e.GoName)
	cursor := cursorIdents(e.GoName)
	data.EncodeFunc, data.DecodeFunc, data.DecodedType = cursor.Encode, cursor.Decode, cursor.Decoded
	// The entity's name is a format-string operand here, so a percent sign in
	// it would be read as a verb. The identifier grammar has none; doubling
	// it keeps that from being the only thing that says so.
	prefix := strings.ReplaceAll(e.Name, "%", "%%") + " list: %w"
	data.ErrFormat = goString(prefix)
	data.LimitFormat = goString(prefix + ": limit %d outside 1..%d")

	if len(e.Sort.Keys) == 0 {
		// The validator gives every listing entity a sort (a declared one, or
		// the primary key's); a keyset predicate over no key is a statement
		// that pages nothing.
		return data, fmt.Errorf("gen: entity %q: the sort has no key to page on", e.Name)
	}

	base := []string{"context", "fmt", modelImportPath(modulePath)}
	var filterFields []*ir.Field
	for _, filt := range e.Filters {
		f := filt.Field
		switch f.GoName {
		case "Limit":
			return data, fmt.Errorf("gen: entity %q: filter %q would be %s's member Limit, which is the page size", e.Name, f.Name.Value, data.ListQuery)
		case "After":
			return data, fmt.Errorf("gen: entity %q: filter %q would be %s's member After, which is the page cursor", e.Name, f.Name.Value, data.ListQuery)
		}
		where, err := goRawString(sqlIdent(f.Column) + " " + filt.Op.SQL() + " ")
		if err != nil {
			return data, fmt.Errorf("entity %q filter %q: %w", e.Name, f.Name.Value, err)
		}
		lf := storeListFilter{
			GoName: f.GoName,
			Type:   storeValueGoType(f),
			Column: f.Column,
			Where:  where,
			Bind:   "*q." + f.GoName,
		}
		switch f.Type {
		case ir.FieldTypeUUID, ir.FieldTypeDecimal:
			lf.CheckValid = true
			kind := "uuid"
			if f.Type == ir.FieldTypeDecimal {
				kind = "decimal"
			}
			lf.InvalidFormat = goString(prefix + ": filter " + f.Column + " is not a valid " + kind)
		case ir.FieldTypeTimestamp, ir.FieldTypeDate:
			lf.Bind = "q." + f.GoName + ".UTC()"
		case ir.FieldTypeString, ir.FieldTypeText:
			lf.CheckNUL = true
			lf.NULFormat = goString(prefix + ": filter " + f.Column + " contains a NUL byte")
			base = append(base, "strings")
		}
		data.Filters = append(data.Filters, lf)
		filterFields = append(filterFields, f)
	}

	cols := make([]string, len(e.Sort.Keys))
	order := make([]string, len(e.Sort.Keys))
	for i, k := range e.Sort.Keys {
		cols[i] = sqlIdent(k.Field.Column)
		order[i] = cols[i] + " " + e.Sort.Direction()
		data.Keys = append(data.Keys, storeListKey{Bind: "cur." + k.Field.GoName})
	}
	data.Direction, data.Operator = "ascending", ">"
	if e.Sort.Desc {
		data.Direction, data.Operator = "descending", "<"
	}

	var err error
	if data.SelectSQL, err = goRawString("SELECT " + selectColumns(e) + " FROM " + sqlIdent(e.Table)); err != nil {
		return data, fmt.Errorf("entity %q list: %w", e.Name, err)
	}
	// A single key is written as a row value all the same: `("id") < ($1)`.
	// One shape for every length is one rule to read, and it is the same
	// predicate as the scalar comparison.
	if data.KeysetOpen, err = goRawString("(" + strings.Join(cols, ", ") + ") " + data.Operator + " ("); err != nil {
		return data, fmt.Errorf("entity %q list: %w", e.Name, err)
	}
	if data.OrderSQL, err = goRawString(" ORDER BY " + strings.Join(order, ", ") + " LIMIT "); err != nil {
		return data, fmt.Errorf("entity %q list: %w", e.Name, err)
	}

	data.Imports, err = storeImportsFor(filterFields, base...)
	if err != nil {
		return data, fmt.Errorf("gen: entity %q list: %w", e.Name, err)
	}
	data.fileData = fileData{Package: packageStore, Imports: data.Imports, Entity: e}
	return data, nil
}

// storeListDeclared is what the list concern's templates emit for s (spec
// §5.6 as completed by the step 7 plan, B.3), keyed as declarationSet keys
// them.
func storeListDeclared(s *ir.Schema) []string {
	var out []string
	if anyEntity(s, (*ir.Entity).HasList) {
		out = append(out, "DefaultLimit", "MaxLimit", "ErrInvalidQuery")
	}
	for _, e := range s.Entities {
		if !e.HasList() {
			continue
		}
		storeType, _, listQuery := storeTypeIdents(e.GoName)
		out = append(out, listQuery, storeType+".List")
	}
	return out
}

// storeListPending is what spec §5.6 predicts for the list concern and no
// template emits yet: nothing, now that List is written.
func storeListPending(*ir.Schema) []string { return nil }
