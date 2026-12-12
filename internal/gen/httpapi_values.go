package gen

import (
	"sort"

	"github.com/cdhdt/lapigo/internal/ir"
)

// The httpapi values concern: values.go, the parsers of a query parameter and
// of a path key (step 8 plan, A.2, task 2). It has no per-entity file.
//
// values.go exists when some entity filters, or has get, update or delete,
// which read their key from the path. It declares one parser per field type the
// schema reads from text -- a type nothing reads has no parser, because an
// unexported function nothing calls is a finding in the project that receives
// it. Task 0 plans it, a stub, at its final path, and states which parsers the
// schema calls for; task 2 writes them.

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
	return []OutputFile{httpapiStubFile(httpapiFixedFilePath("values"), "httpapi/values.go", nil, nil)}, nil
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

// httpapiValuesDeclared is what the values concern's template emits for s:
// nothing yet.
func httpapiValuesDeclared(*ir.Schema) []string { return nil }

// httpapiValuesPending is what spec §5.6 predicts for the values concern and no
// template emits yet (plan A.3). Deduplicated by declarationSet's sorted, as
// two types share a parser.
func httpapiValuesPending(s *ir.Schema) []string {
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
