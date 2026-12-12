package validate

import (
	"fmt"
	"testing"

	"github.com/cdhdt/lapigo/internal/ir"
)

// nulDefaultCases is one `default:` holding a NUL character per field type, and
// the diagnostic Validate must render for it, whole (issue #110, from the
// reviews of #92 and #109).
//
// The NUL rule in checkLiteral runs before the field's type is looked at, so
// the message a NUL default reports is the NUL message whatever the type. A
// suite that sees only the verdict, or the NUL text for two types, cannot tell:
// delete the rule for one type and that type's own check (`not a valid bool`,
// `not a valid uuid`, ...) still refuses the value, with another message. Each
// literal is `a` and a NUL; the types that would take a bare `a` as a value
// (string, text) are refused only because of the NUL, and the others also by
// their own check, which is the message that must lose.
var nulDefaultCases = []struct {
	typ  ir.FieldType
	decl string
	want string
}{
	{ir.FieldTypeString, "type: string, max: 3",
		"lapigo.yaml:5:43: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: string, max: 3, default: \"a\\0\" }\n" +
			"     |                                           ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
	{ir.FieldTypeText, "type: text",
		"lapigo.yaml:5:33: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: text, default: \"a\\0\" }\n" +
			"     |                                 ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
	{ir.FieldTypeInt, "type: int",
		"lapigo.yaml:5:32: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: int, default: \"a\\0\" }\n" +
			"     |                                ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
	{ir.FieldTypeBigint, "type: bigint",
		"lapigo.yaml:5:35: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: bigint, default: \"a\\0\" }\n" +
			"     |                                   ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
	{ir.FieldTypeFloat, "type: float",
		"lapigo.yaml:5:34: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: float, default: \"a\\0\" }\n" +
			"     |                                  ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
	{ir.FieldTypeDecimal, "type: decimal",
		"lapigo.yaml:5:36: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: decimal, default: \"a\\0\" }\n" +
			"     |                                    ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
	{ir.FieldTypeBool, "type: bool",
		"lapigo.yaml:5:33: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: bool, default: \"a\\0\" }\n" +
			"     |                                 ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
	{ir.FieldTypeDate, "type: date",
		"lapigo.yaml:5:33: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: date, default: \"a\\0\" }\n" +
			"     |                                 ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
	{ir.FieldTypeTimestamp, "type: timestamp",
		"lapigo.yaml:5:38: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: timestamp, default: \"a\\0\" }\n" +
			"     |                                      ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
	{ir.FieldTypeUUID, "type: uuid",
		"lapigo.yaml:5:33: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: uuid, default: \"a\\0\" }\n" +
			"     |                                 ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
	{ir.FieldTypeJSON, "type: json",
		"lapigo.yaml:5:33: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: json, default: \"a\\0\" }\n" +
			"     |                                 ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
	{ir.FieldTypeEnum, "type: enum, values: [a, b]",
		"lapigo.yaml:5:49: default for field \"c\" contains a NUL character\n" +
			"   5 |       c: { type: enum, values: [a, b], default: \"a\\0\" }\n" +
			"     |                                                 ^^^^^\n" +
			"   Postgres cannot store a NUL character in a value; remove it",
	},
}

// TestValidateDefaults_NULMessageForEveryType holds the whole rendered
// diagnostic of a NUL default, on every field type.
func TestValidateDefaults_NULMessageForEveryType(t *testing.T) {
	for _, c := range nulDefaultCases {
		t.Run(c.typ.String(), func(t *testing.T) {
			src, _, _ := defaultSchema(c.decl, `"a\0"`)
			schema, f := parseFrozen(t, src)
			if got := Validate(schema, f.Name).Render(f); got != c.want {
				t.Errorf("Render() =\n%s\nwant:\n%s", got, c.want)
			}
		})
	}
}

// TestValidateDefaults_NULCasesCoverEveryFieldType keeps the table above whole:
// a field type added to the IR without a row would be the one type whose NUL
// message nothing pins.
func TestValidateDefaults_NULCasesCoverEveryFieldType(t *testing.T) {
	covered := map[ir.FieldType]bool{}
	for _, c := range nulDefaultCases {
		covered[c.typ] = true
	}
	n := 0
	// FieldType.String renders an out-of-range value as FieldType(<n>), so the
	// first such value ends the enumeration.
	for ft := ir.FieldType(0); ft.String() != fmt.Sprintf("FieldType(%d)", int(ft)); ft++ {
		n++
		if !covered[ft] {
			t.Errorf("field type %s has no row in nulDefaultCases", ft)
		}
	}
	if n != len(nulDefaultCases) {
		t.Errorf("the IR has %d field types, nulDefaultCases has %d rows", n, len(nulDefaultCases))
	}
}
