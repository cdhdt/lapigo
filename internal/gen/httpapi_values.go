package gen

import (
	"fmt"
	"sort"
	"strings"

	"github.com/cdhdt/lapigo/internal/ir"
)

// The httpapi values concern: values.go, the parsers of a query parameter and
// of a path key (step 8 plan, A.2, task 2). It has no per-entity file.
//
// values.go exists when some entity filters, or has get, update or delete,
// which read their key from the path. It declares one parser per field type the
// schema reads from text -- a type nothing reads has no parser, because an
// unexported function nothing calls is a finding in the project that receives
// it. Every parser answers (value, reason): the reason is empty when the text
// is a value, and otherwise the fixed sentence the handler puts in "fields"
// (plan A.5). No parser returns, quotes or wraps the text of an error of
// strconv, time or pgtype: those are not the API's to reproduce (plan B.5, D.5).

var httpapiValuesConcern = httpapiConcern{
	Name:      "values",
	PlanFixed: planHTTPAPIValuesFixed,
	Declared:  httpapiValuesDeclared,
	Pending:   httpapiValuesPending,
}

// readsKeyFromPath reports whether e has an endpoint addressed by its primary
// key: get, update or delete.
func readsKeyFromPath(e *ir.Entity) bool { return e.HasGet() || e.HasUpdate() || e.HasDelete() }

// hasValuesFile reports whether e makes values.go necessary: it filters, or it
// reads its key from the path.
func hasValuesFile(e *ir.Entity) bool { return len(e.Filters) != 0 || readsKeyFromPath(e) }

// planHTTPAPIValuesFixed plans values.go when some entity filters or reads a
// key from the path.
func planHTTPAPIValuesFixed(s *ir.Schema, _ string) ([]OutputFile, error) {
	if !anyEntityHTTP(s, hasValuesFile) {
		return nil, nil
	}
	data := valuesDataOf(s)
	return []OutputFile{{
		Path:     httpapiFixedFilePath("values"),
		Package:  packageHTTPAPI,
		Imports:  data.Imports,
		Template: "httpapi/values.go",
		Data:     data,
	}}, nil
}

// The reason each parser gives for text it refuses (plan A.5's table). They are
// the contract of the response body, so each is a literal here, in one place:
// the template writes them and valueParserFor reports them, and the goldens and
// the drivers pin the same text.
const (
	valueReasonUUID    = "must be a canonical lower-case UUID"
	valueReasonInt32   = "must be an integer from -2147483648 to 2147483647"
	valueReasonInt64   = "must be an integer from -9223372036854775808 to 9223372036854775807"
	valueReasonFloat   = "must be a finite number"
	valueReasonDecimal = "must be a decimal number"
	valueReasonBool    = "must be true or false"
	valueReasonTime    = "must be an RFC 3339 timestamp"
	valueReasonText    = "must be valid UTF-8 without NUL characters"
)

// valuesData is what templates/httpapi_values.tmpl renders. Every decision is
// made here, in Go (spec §5.1): one flag per parser the schema calls for, and
// the reasons and limits as the literals the template writes.
type valuesData struct {
	fileData

	// PathKey is true when some entity has get, update or delete: badPathKey.
	PathKey bool
	// One flag per parser: true when some filter or path key has its type.
	UUID, Int32, Int64, Float, Decimal, Bool, Time, Text, Enum bool

	// The reasons, as Go string literals.
	UUIDReason, Int32Reason, Int64Reason, FloatReason string
	DecimalReason, BoolReason, TimeReason, TextReason string

	// DecimalMaxIntegerDigits and DecimalMaxScale are numeric's limits
	// (numericMaxIntegerDigits, numericMaxScale), the ones the store's own guard
	// holds a decimal filter to.
	DecimalMaxIntegerDigits int
	DecimalMaxScale         int
}

// valuesDataOf decides what values.go carries for s: the parsers of the types
// valueTypesUsed names, badPathKey when a key is read from the path, and the
// import set those need.
func valuesDataOf(s *ir.Schema) valuesData {
	d := valuesData{
		fileData:                fileData{Package: packageHTTPAPI},
		PathKey:                 anyEntityHTTP(s, readsKeyFromPath),
		UUIDReason:              goString(valueReasonUUID),
		Int32Reason:             goString(valueReasonInt32),
		Int64Reason:             goString(valueReasonInt64),
		FloatReason:             goString(valueReasonFloat),
		DecimalReason:           goString(valueReasonDecimal),
		BoolReason:              goString(valueReasonBool),
		TimeReason:              goString(valueReasonTime),
		TextReason:              goString(valueReasonText),
		DecimalMaxIntegerDigits: numericMaxIntegerDigits,
		DecimalMaxScale:         numericMaxScale,
	}
	imports := map[string]bool{}
	if d.PathKey {
		imports["net/http"] = true
	}
	for _, t := range valueTypesUsed(s) {
		switch t {
		case ir.FieldTypeUUID:
			d.UUID = true
			imports[pgtypeImport] = true
		case ir.FieldTypeInt:
			d.Int32 = true
			imports["strconv"] = true
		case ir.FieldTypeBigint:
			d.Int64 = true
			imports["strconv"] = true
		case ir.FieldTypeFloat:
			d.Float = true
			imports["strconv"] = true
		case ir.FieldTypeDecimal:
			d.Decimal = true
			imports[pgtypeImport] = true
		case ir.FieldTypeBool:
			d.Bool = true
		case ir.FieldTypeTimestamp, ir.FieldTypeDate:
			d.Time = true
			imports["time"] = true
		case ir.FieldTypeString, ir.FieldTypeText:
			d.Text = true
		case ir.FieldTypeEnum:
			// parseEnumValue refuses what parseTextValue refuses, so the text
			// parser comes with it (plan A.3).
			d.Enum = true
			d.Text = true
		}
	}
	if d.Text {
		imports["strings"] = true
		imports["unicode/utf8"] = true
	}

	// Sorted before it leaves the function: derived from a map (spec §5.3).
	for p := range imports {
		d.Imports = append(d.Imports, p)
	}
	sort.Strings(d.Imports)
	return d
}

// valueParser describes how a handler reads the text of one field's value: the
// call that parses it, the reason it gives, and the Go type of what it yields.
// The list handler writes one for each filter and the key handlers for each
// path key (plan A.4).
type valueParser struct {
	// Call is the Go the handler calls. For every type but an enum it is the
	// name of a function of values.go, func(string) (T, string), whose second
	// result is the reason ("" for a value): the handler writes
	// "<Call>(raw)". For an enum, Enum is true and Call is the whole call,
	// over a variable named raw, that yields (T, bool): the members of the
	// generated type are spelled out in it, from the IR.
	Call string
	// Reason is the sentence a refused value is named with: the one the
	// parser itself returns or, for an enum, the list of its members.
	Reason string
	// GoType is the type of the parsed value as package httpapi writes it:
	// never a pointer, whatever the column's nullability, and model.<Name> for
	// an enum.
	GoType string
	// Enum is true when Call is a whole call returning (value, ok bool).
	Enum bool
}

// valueParserFor returns how a value of type f is read from a query parameter
// or a path segment (spec §6.9.4). A foreign key is read as the key it points
// at: its field already carries the target's type. A field with no text form --
// json, or a type this function does not know -- is an error naming it, never a
// guessed parser; so is an enum with no Go type, which is a foreign key to an
// enum key (issue #114) that internal/validate rejects.
func valueParserFor(f *ir.Field) (valueParser, error) {
	goType := storeValueGoType(f)
	switch f.Type {
	case ir.FieldTypeUUID:
		return valueParser{Call: "parseUUIDValue", Reason: valueReasonUUID, GoType: goType}, nil
	case ir.FieldTypeInt:
		return valueParser{Call: "parseInt32Value", Reason: valueReasonInt32, GoType: goType}, nil
	case ir.FieldTypeBigint:
		return valueParser{Call: "parseInt64Value", Reason: valueReasonInt64, GoType: goType}, nil
	case ir.FieldTypeFloat:
		return valueParser{Call: "parseFloatValue", Reason: valueReasonFloat, GoType: goType}, nil
	case ir.FieldTypeDecimal:
		return valueParser{Call: "parseDecimalValue", Reason: valueReasonDecimal, GoType: goType}, nil
	case ir.FieldTypeBool:
		return valueParser{Call: "parseBoolValue", Reason: valueReasonBool, GoType: goType}, nil
	case ir.FieldTypeTimestamp, ir.FieldTypeDate:
		return valueParser{Call: "parseTimeValue", Reason: valueReasonTime, GoType: goType}, nil
	case ir.FieldTypeString, ir.FieldTypeText:
		return valueParser{Call: "parseTextValue", Reason: valueReasonText, GoType: goType}, nil
	case ir.FieldTypeEnum:
		if f.EnumGoType == "" {
			return valueParser{}, fmt.Errorf("gen: field %q is an enum with no Go type (issue #114); "+
				"internal/validate rejects a foreign key to an enum key", f.Name.Value)
		}
		members := make([]string, len(f.EnumValues))
		names := make([]string, len(f.EnumValues))
		for i, v := range f.EnumValues {
			members[i] = packageModel + "." + f.EnumGoType + v.GoName
			names[i] = v.Name.Value
		}
		return valueParser{
			Call:   "parseEnumValue(raw, []" + goType + "{" + strings.Join(members, ", ") + "})",
			Reason: "must be one of: " + strings.Join(names, ", "),
			GoType: goType,
			Enum:   true,
		}, nil
	default:
		// json has no text form (spec §6.9.4); a type outside the enumeration
		// has none either.
		return valueParser{}, fmt.Errorf("gen: field %q has type %s, which has no query or path form", f.Name.Value, f.Type)
	}
}

// valueTypesUsed returns, in the order of ir.FieldType, the types of field of
// s that are read from text: the type of every filter, and the type of the
// primary key of every entity that has get, update or delete. A belongsTo's
// scalar already carries the target's key type, and a json field has no text
// form (spec §6.9.4) -- it is not filterable, and a json key is rejected by the
// validator -- so it is never in the list.
func valueTypesUsed(s *ir.Schema) []ir.FieldType {
	used := map[ir.FieldType]bool{}
	for _, e := range s.Entities {
		for _, f := range e.Filters {
			used[f.Field.Type] = true
		}
		if readsKeyFromPath(e) {
			used[e.PK.Type] = true
		}
	}

	// Sorted by the type's own order, never left to the map's (spec §5.3).
	var out []ir.FieldType
	for t := range used {
		if t != ir.FieldTypeJSON {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// valueParserNames returns the declarations the parser of a field of type t
// is: one function, or two for an enum, which is parsed as text and then looked
// up among its members (plan A.3). timestamp and date share parseTimeValue and
// string and text parseTextValue.
func valueParserNames(t ir.FieldType) []string {
	switch t {
	case ir.FieldTypeUUID:
		return []string{"parseUUIDValue"}
	case ir.FieldTypeInt:
		return []string{"parseInt32Value"}
	case ir.FieldTypeBigint:
		return []string{"parseInt64Value"}
	case ir.FieldTypeFloat:
		return []string{"parseFloatValue"}
	case ir.FieldTypeDecimal:
		return []string{"parseDecimalValue"}
	case ir.FieldTypeBool:
		return []string{"parseBoolValue"}
	case ir.FieldTypeTimestamp, ir.FieldTypeDate:
		return []string{"parseTimeValue"}
	case ir.FieldTypeString, ir.FieldTypeText:
		return []string{"parseTextValue"}
	case ir.FieldTypeEnum:
		return []string{"parseTextValue", "parseEnumValue"}
	default:
		// json has no text form; an unknown type has no parser either, and the
		// planner that reaches it reports it.
		return nil
	}
}

// httpapiValuesDeclared is what the values concern's template emits for s
// (plan A.3): badPathKey when a key is read from the path, and the parser of
// each type read from text. Deduplicated by sorted, as two types share a
// parser.
func httpapiValuesDeclared(s *ir.Schema) []string {
	if !anyEntityHTTP(s, hasValuesFile) {
		return nil
	}
	var out []string
	if anyEntityHTTP(s, readsKeyFromPath) {
		out = append(out, "badPathKey")
	}
	for _, t := range valueTypesUsed(s) {
		out = append(out, valueParserNames(t)...)
	}
	return sorted(out)
}

// httpapiValuesPending is what spec §5.6 predicts for the values concern and no
// template emits yet: nothing, now that the whole file is written.
func httpapiValuesPending(*ir.Schema) []string { return nil }
