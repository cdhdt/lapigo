package gen

import (
	"fmt"
	"math/big"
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

// What Postgres holds of a time, as Go expressions (issue #116). The range of
// a timestamp is 4714-11-24 BC to 294276-12-31 (the last instant is a
// microsecond before 294277-01-01), and a date's is 4714-11-24 BC to
// 5874897-12-31; Go numbers the year before 1 AD as 0, so 4714 BC is -4713.
// A value outside the range is SQLSTATE 22008 -- except that pgx counts
// microseconds in an int64 and days in an int32, so a year far enough out is
// wrapped into range and Postgres is asked about another instant, with no
// error at all. Each range is half open: first is in it, end is not.
const (
	timestampFirst = "time.Date(-4713, time.November, 24, 0, 0, 0, 0, time.UTC)"
	timestampEnd   = "time.Date(294277, time.January, 1, 0, 0, 0, 0, time.UTC)"
	dateFirst      = timestampFirst
	dateEnd        = "time.Date(5874898, time.January, 1, 0, 0, 0, 0, time.UTC)"
)

// outsideInstants is the Go condition "v is not in [first, end)". Before
// compares instants, so the zone a caller wrote the value in does not matter,
// as it does not to the UTC value that is bound.
func outsideInstants(v, first, end string) string {
	return "(" + v + ".Before(" + first + ") || !" + v + ".Before(" + end + "))"
}

// numeric's limits (src/include/utils/numeric.h), the ones internal/validate
// holds a decimal default to: up to 131072 digits before the decimal point
// and a scale of at most 16383. Past the scale Postgres answers 22P03. Past
// the digits it answers nothing: pgx writes the weight in an int16, so a
// number of 131073 digits or more arrives as another number (10^131072 as 0,
// 10^262144 as 1), and a filter on it would be a silently wrong page.
const (
	numericMaxIntegerDigits = 131072
	numericMaxScale         = 16383
)

// numericMaxBits is the bit length above which a mantissa has more digits
// than numeric can hold in all (the digits before the point and the scale,
// 147455): it is the length of 10^147455, so a number longer than that is
// above 10^147455. The generated guard tests it before it counts digits, so
// that a mantissa of the caller's choosing, a million digits wide, is refused
// without being converted to a string.
var numericMaxBits = new(big.Int).Exp(big.NewInt(10), big.NewInt(numericMaxIntegerDigits+numericMaxScale), nil).BitLen()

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

	// Guards are the refusals List makes of this filter's value before it
	// sends anything, in the order they are tested. A filter whose type
	// Postgres accepts every value of has none.
	Guards []storeListGuard
}

// storeListGuard is one refusal of a filter's value.
type storeListGuard struct {
	// Cond is a Go expression, true when the filter is set to a value to
	// refuse. It tests the pointer first, so it is safe on an unset filter.
	Cond string
	// Format is the Go string literal of the error: a message with one %w,
	// for ErrInvalidQuery, and no other verb.
	Format string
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

	// NumericFits is true when some filter is a decimal: List then defines
	// the function its guards call (a local, so that it names nothing in
	// package store). The limits are numeric's own.
	NumericFits             bool
	NumericMaxIntegerDigits int
	NumericMaxScale         int
	NumericMaxBits          int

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
	data.NumericMaxIntegerDigits = numericMaxIntegerDigits
	data.NumericMaxScale = numericMaxScale
	data.NumericMaxBits = numericMaxBits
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
		v := "q." + f.GoName
		refuse := func(cond, why string) {
			lf.Guards = append(lf.Guards, storeListGuard{
				Cond:   v + " != nil && " + cond,
				Format: goString(prefix + ": filter " + f.Column + " " + why),
			})
		}
		switch f.Type {
		case ir.FieldTypeUUID:
			refuse("!"+v+".Valid", "is not a valid uuid")
		case ir.FieldTypeDecimal:
			refuse("!"+v+".Valid", "is not a valid decimal")
			refuse("!numericFits(*"+v+")", fmt.Sprintf("is outside the numeric range (%d digits before the decimal point, scale %d)", numericMaxIntegerDigits, numericMaxScale))
			data.NumericFits = true
		case ir.FieldTypeTimestamp:
			lf.Bind = v + ".UTC()"
			refuse(outsideInstants(v, timestampFirst, timestampEnd), "is outside the timestamp range (4714-11-24 BC to 294276-12-31)")
		case ir.FieldTypeDate:
			lf.Bind = v + ".UTC()"
			refuse(outsideInstants(v, dateFirst, dateEnd), "is outside the date range (4714-11-24 BC to 5874897-12-31)")
		case ir.FieldTypeString, ir.FieldTypeText, ir.FieldTypeEnum:
			// An enum is text in the database (a CHECK, not a type), so a
			// value of it is refused for what a text parameter is refused.
			text := "*" + v
			if f.Type == ir.FieldTypeEnum {
				text = "string(" + text + ")"
			}
			refuse("strings.IndexByte("+text+", 0) >= 0", "contains a NUL byte")
			refuse("!utf8.ValidString("+text+")", "is not valid UTF-8")
			base = append(base, "strings", "unicode/utf8")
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
