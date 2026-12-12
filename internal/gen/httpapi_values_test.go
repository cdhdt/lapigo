package gen

import (
	"reflect"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// wantValuesHTTPImports is the exact import set the plan must carry for
// httpapi/values.go (see wantHTTPAPIImports). A stub for now.
func wantValuesHTTPImports(path, modulePath string) []string {
	return nil
}

// TestValueTypesUsed pins which field types need a value parser (plan A.3): the
// type of every filter, and the type of the primary key of an entity that has
// get, update or delete -- the key is read from the path. Declaration order of
// ir.FieldType, never map order.
func TestValueTypesUsed(t *testing.T) {
	cases := map[string][]ir.FieldType{
		// article filters on an enum and a uuid; both entities key on a uuid.
		"full": {ir.FieldTypeUUID, ir.FieldTypeEnum},
		// list has no path key and note has no filter: nothing to parse.
		"list_only": nil,
		"no_list":   {ir.FieldTypeUUID},
		// calendar keys on a date, tick on a timestamp, reading on a uuid.
		"store_times": {ir.FieldTypeUUID, ir.FieldTypeTimestamp, ir.FieldTypeDate},
		"http_shapes": {
			ir.FieldTypeUUID, ir.FieldTypeString, ir.FieldTypeText, ir.FieldTypeInt, ir.FieldTypeBigint,
			ir.FieldTypeFloat, ir.FieldTypeDecimal, ir.FieldTypeBool, ir.FieldTypeTimestamp, ir.FieldTypeDate,
			ir.FieldTypeEnum,
		},
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			if got := valueTypesUsed(loadFixture(t, name)); !reflect.DeepEqual(got, want) {
				t.Errorf("valueTypesUsed(%s) = %v, want %v", name, got, want)
			}
		})
	}
}

// TestHTTPAPIValuesDeclarations_Conditions: badPathKey follows get, update and
// delete; a parser follows the type of a filter or of a path key; an enum asks
// for the text parser as well as its own; timestamp and date share one.
func TestHTTPAPIValuesDeclarations_Conditions(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{"a list with no filter reads nothing", httpapiEndpointsSchema(t, "list"), nil},
		{"a get reads a uuid key", httpapiEndpointsSchema(t, "get"),
			[]string{"badPathKey", "parseUUIDValue"}},
		// update and delete alone: every fixture that has one also has get,
		// so a condition reduced to HasGet() passes them all.
		{"an update alone reads a uuid key", httpapiEndpointsSchema(t, "update"),
			[]string{"badPathKey", "parseUUIDValue"}},
		{"a delete alone reads a uuid key", httpapiEndpointsSchema(t, "delete"),
			[]string{"badPathKey", "parseUUIDValue"}},
		{"a create reads nothing", httpapiEndpointsSchema(t, "create"), nil},
		{"a filter on a string and a path key on a date", `entities:
  a:
    fields:
      day: { type: date, pk: true }
      s:   { type: string }
    filters: [s]
    endpoints: [list, get]
`, []string{"badPathKey", "parseTimeValue", "parseTextValue"}},
		{"a filter on an enum", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
      e:  { type: enum, values: [x, y] }
    filters: [e]
    endpoints: [list]
`, []string{"parseTextValue", "parseEnumValue"}},
		{"a filter on a timestamp reads one time parser", `entities:
  a:
    fields:
      id: { type: uuid, pk: true }
      t:  { type: timestamp }
      d:  { type: date }
    filters: [t, d]
    endpoints: [list]
`, []string{"parseTimeValue"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			schema := loadSchemaFromYAML(t, c.src)
			assertStringSetsEqual(t, "the values concern's declarations",
				concatStrings(httpapiValuesDeclared(schema), httpapiValuesPending(schema)), c.want)
		})
	}
}
