package validate

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/ir"
)

// defaultProblem is why a `default:` cannot be used: the diagnostic's message
// and its hint.
type defaultProblem struct {
	message string
	hint    string
}

// validateDefaults reports issue #68: a `default:` the column cannot hold.
//
// internal/ddl writes a literal default into the column as a quoted SQL
// string, which Postgres coerces to the column's type, and an enum's values
// into a CHECK constraint. A default the field's own constraints refuse
// therefore applies cleanly and then fails the first time a create leaves the
// field to its default -- every such create a 500, from a schema that
// validated clean. This check is the compile-time half of that: it refuses
// the default where it is written.
//
// The oracle is Postgres itself, and defaults_db_test.go holds every verdict
// to it: Validate accepts a default only if the server takes the DDL and a
// row that relies on it. It is deliberately stricter than the server in the
// places the corpus marks `stricter`, where Postgres accepts a spelling that
// depends on its version or settings, or that would not survive the round
// trip through the generated JSON API.
//
// `default: now` and `default: uuid` keep their own meaning (spec §3.1): they
// are not literals and are not read as ones. What is checked for them is only
// whether the column can hold what they produce.
//
// The diagnostic blames DefaultValue.Span, the written value.
func validateDefaults(e *ir.Entity, file string, diags *diag.Diagnostics) {
	for _, f := range e.Fields {
		if f.Default == nil {
			continue
		}
		p := checkDefault(f)
		if p == nil {
			continue
		}
		diags.Add(diag.Diagnostic{
			Severity:  diag.Error,
			File:      file,
			Pos:       f.Default.Span.Start,
			EndColumn: f.Default.Span.End.Column,
			Message:   p.message,
			Hint:      p.hint,
		})
	}
}

// uuidTextLength is the length of the text `default: uuid` mints: 8-4-4-4-12
// hexadecimal digits and four hyphens.
const uuidTextLength = 36

// checkDefault returns what is wrong with f's default, or nil.
func checkDefault(f *ir.Field) *defaultProblem {
	d := f.Default
	switch d.Kind {
	case ir.DefaultNow:
		if f.Type == ir.FieldTypeTimestamp || f.Type == ir.FieldTypeDate {
			return nil
		}
		return &defaultProblem{
			message: fmt.Sprintf("field %q has type %q, which cannot take `default: now`", f.Name.Value, f.Type),
			hint:    "`default: now` fills a timestamp or date column with the insert time; give the field one of those types, or write a literal default",
		}
	case ir.DefaultUUID:
		if f.Type == ir.FieldTypeUUID || f.Type == ir.FieldTypeText {
			return nil
		}
		if f.Type == ir.FieldTypeString {
			if f.Max == nil || *f.Max >= uuidTextLength {
				return nil
			}
			return &defaultProblem{
				message: fmt.Sprintf("field %q has `max: %d`, too short for `default: uuid`", f.Name.Value, *f.Max),
				hint:    fmt.Sprintf("a generated uuid is %d characters long; raise `max` to at least %d, or give the field type `uuid`", uuidTextLength, uuidTextLength),
			}
		}
		return &defaultProblem{
			message: fmt.Sprintf("field %q has type %q, which cannot take `default: uuid`", f.Name.Value, f.Type),
			hint:    "`default: uuid` generates a uuid as text; give the field type `uuid`, `string` or `text`, or write a literal default",
		}
	case ir.DefaultLiteral:
		return checkLiteral(f, d.Literal)
	default:
		// An out-of-range DefaultKind is a bug in whoever built the IR, not
		// a schema mistake; parse.Parse only produces the three known ones.
		// Saying so beats passing it as fine.
		return &defaultProblem{
			message: fmt.Sprintf("field %q has a default of unknown kind %s", f.Name.Value, d.Kind),
			hint:    "this is a bug in lapigo, not in the schema; please report it",
		}
	}
}

// checkLiteral checks one `default: <literal>` against f's type and
// constraints.
func checkLiteral(f *ir.Field, lit string) *defaultProblem {
	// Postgres cannot store NUL in any text value, and a NUL in the SQL text
	// itself ends the statement; whatever the field's type, it is wrong.
	if strings.ContainsRune(lit, 0) {
		return &defaultProblem{
			message: fmt.Sprintf("default for field %q contains a NUL character", f.Name.Value),
			hint:    "Postgres cannot store a NUL character in a value; remove it",
		}
	}
	name := f.Name.Value
	switch f.Type {
	case ir.FieldTypeEnum:
		return checkEnumDefault(f, lit)
	case ir.FieldTypeString:
		if f.Max != nil {
			if n := utf8.RuneCountInString(lit); n > *f.Max {
				return &defaultProblem{
					message: fmt.Sprintf("default %q has %d characters, more than the max of %d for field %q", lit, n, *f.Max, name),
					hint:    fmt.Sprintf("the column is varchar(%d) and refuses a longer value; shorten the default or raise `max`", *f.Max),
				}
			}
		}
		return nil
	case ir.FieldTypeText:
		return nil
	case ir.FieldTypeInt:
		return checkIntegerDefault(f, lit, 32)
	case ir.FieldTypeBigint:
		return checkIntegerDefault(f, lit, 64)
	case ir.FieldTypeFloat:
		return checkFloatDefault(f, lit)
	case ir.FieldTypeDecimal:
		return checkDecimalDefault(f, lit)
	case ir.FieldTypeBool:
		if strings.EqualFold(lit, "true") || strings.EqualFold(lit, "false") {
			return nil
		}
		return &defaultProblem{
			message: fmt.Sprintf("default %q is not a valid bool for field %q", lit, name),
			hint:    "a bool default is `true` or `false`",
		}
	case ir.FieldTypeDate:
		if _, ok := parseDate(lit); ok {
			return nil
		}
		return &defaultProblem{
			message: fmt.Sprintf("default %q is not a valid date for field %q", lit, name),
			hint:    "a date default is written YYYY-MM-DD, names a real day, and has a year from 0001 to 9999, e.g. `2026-12-12`; " + keywordTail(lit, "now", "for the day of the insert"),
		}
	case ir.FieldTypeTimestamp:
		if validTimestamp(lit) {
			return nil
		}
		return &defaultProblem{
			message: fmt.Sprintf("default %q is not a valid timestamp for field %q", lit, name),
			hint:    "a timestamp default is RFC 3339 with an explicit offset, a year from 0001 to 9999 and at most six fractional digits, e.g. `2026-12-12T10:00:00Z`; " + keywordTail(lit, "now", "for the time of the insert"),
		}
	case ir.FieldTypeUUID:
		if uuidPattern.MatchString(lit) {
			return nil
		}
		return &defaultProblem{
			message: fmt.Sprintf("default %q is not a valid uuid for field %q", lit, name),
			hint:    "a uuid default is 8-4-4-4-12 hexadecimal digits, e.g. `123e4567-e89b-12d3-a456-426614174000`; " + keywordTail(lit, "uuid", "to generate one"),
		}
	case ir.FieldTypeJSON:
		if validJSONB(lit) {
			return nil
		}
		return &defaultProblem{
			message: fmt.Sprintf("default %q is not a valid json value for field %q", lit, name),
			hint:    "a json default must be valid JSON that jsonb can store (no \\u0000 escape, no unpaired \\uD800-\\uDFFF surrogate escape, no number beyond numeric's range), e.g. `'{}'` or `'[]'`",
		}
	default:
		return &defaultProblem{
			message: fmt.Sprintf("field %q has a default but its type %s is not a known FieldType", name, f.Type),
			hint:    "this is a bug in lapigo, not in the schema; please report it",
		}
	}
}

// keywordTail is the end of the hint of a date, timestamp or uuid default that
// is not a valid value, and it names the keyword that does what the author may
// have meant: `now`, or `uuid`.
//
// A bare keyword never reaches checkLiteral -- the parser makes it a
// DefaultNow or a DefaultUUID -- so a literal spelled exactly like one was
// written in quotes. Telling that author to "use `default: now`" is telling
// them to write what they wrote, with the one difference the diagnostic does
// not show, so the hint says the quotes are the problem (issue #94).
func keywordTail(lit, keyword, purpose string) string {
	if lit == keyword {
		return fmt.Sprintf("`%s` in quotes is text, so %s write it without quotes", keyword, purpose)
	}
	return fmt.Sprintf("use `default: %s` %s", keyword, purpose)
}

// checkEnumDefault requires lit to be one of f's values, byte for byte: the
// CHECK constraint is a case-sensitive IN list.
func checkEnumDefault(f *ir.Field, lit string) *defaultProblem {
	names := make([]string, len(f.EnumValues))
	for i, v := range f.EnumValues {
		if v.Name.Value == lit {
			return nil
		}
		names[i] = "`" + v.Name.Value + "`"
	}
	return &defaultProblem{
		message: fmt.Sprintf("default %q is not a value of enum field %q", lit, f.Name.Value),
		hint:    "the column's CHECK constraint rejects it, so every create that leaves the field out would fail; use one of " + strings.Join(names, ", "),
	}
}

var (
	integerPattern = regexp.MustCompile(`^-?[0-9]+$`)
	// numberPattern is the JSON number grammar, leading zeros aside: the one
	// spelling of a float or decimal that Postgres, YAML and JSON agree on.
	// Capture groups: sign, integer digits, fraction digits, exponent.
	numberPattern    = regexp.MustCompile(`^(-?)([0-9]+)(?:\.([0-9]+))?(?:[eE]([+-]?[0-9]+))?$`)
	datePattern      = regexp.MustCompile(`^([0-9]{4})-([0-9]{2})-([0-9]{2})$`)
	timestampPattern = regexp.MustCompile(`^([0-9]{4})-([0-9]{2})-([0-9]{2})T([0-9]{2}):([0-9]{2}):([0-9]{2})(?:\.([0-9]{1,6}))?(?:Z|([+-])([0-9]{2}):([0-9]{2}))$`)
	uuidPattern      = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

func checkIntegerDefault(f *ir.Field, lit string, bits int) *defaultProblem {
	typ := f.Type.String()
	if !integerPattern.MatchString(lit) {
		return &defaultProblem{
			message: fmt.Sprintf("default %q is not a valid %s for field %q", lit, typ, f.Name.Value),
			hint:    fmt.Sprintf("%s default is a whole number in decimal digits, e.g. `default: 5`", withArticle(typ)),
		}
	}
	if _, err := strconv.ParseInt(lit, 10, bits); err != nil {
		lo, hi := "-2147483648", "2147483647"
		if bits == 64 {
			lo, hi = "-9223372036854775808", "9223372036854775807"
		}
		return &defaultProblem{
			message: fmt.Sprintf("default %q is out of range for %s field %q", lit, typ, f.Name.Value),
			hint:    fmt.Sprintf("%s holds %d-bit integers, from %s to %s", typ, bits, lo, hi),
		}
	}
	return nil
}

// withArticle prefixes the integer type names with the right indefinite
// article: "an int", "a bigint".
func withArticle(typ string) string {
	if strings.HasPrefix(typ, "i") {
		return "an " + typ
	}
	return "a " + typ
}

func checkFloatDefault(f *ir.Field, lit string) *defaultProblem {
	m := numberPattern.FindStringSubmatch(lit)
	if m == nil {
		return &defaultProblem{
			message: fmt.Sprintf("default %q is not a valid float for field %q", lit, f.Name.Value),
			hint:    "a float default is a decimal number such as `1.5` or `-2e-3`; NaN, Infinity and hexadecimal forms are not accepted",
		}
	}
	v, err := strconv.ParseFloat(lit, 64)
	// strconv reports an overflow as an error and an underflow as a silent
	// zero; Postgres refuses both, so a zero that came from a non-zero
	// mantissa is out of range too.
	nonzero := strings.Trim(m[2]+m[3], "0") != ""
	if err != nil || math.IsInf(v, 0) || (v == 0 && nonzero) {
		return &defaultProblem{
			message: fmt.Sprintf("default %q is out of range for float field %q", lit, f.Name.Value),
			hint:    "float is a double precision number: magnitudes from about 5e-324 to 1.8e308",
		}
	}
	return nil
}

func checkDecimalDefault(f *ir.Field, lit string) *defaultProblem {
	m := numberPattern.FindStringSubmatch(lit)
	if m == nil {
		return &defaultProblem{
			message: fmt.Sprintf("default %q is not a valid decimal for field %q", lit, f.Name.Value),
			hint:    "a decimal default is a plain decimal number such as `12.50` or `-3`; NaN, Infinity and hexadecimal forms are not accepted",
		}
	}
	if !numericInRange(m) {
		return &defaultProblem{
			message: fmt.Sprintf("default %q is out of range for decimal field %q", lit, f.Name.Value),
			hint:    fmt.Sprintf("numeric holds at most %d digits before the decimal point and %d after it", numericMaxIntegerDigits, numericMaxScale),
		}
	}
	return nil
}

// Postgres's numeric limits (src/include/utils/numeric.h): 131072 digits
// before the decimal point and a display scale of at most 16383.
const (
	numericMaxIntegerDigits = 131072
	numericMaxScale         = 16383
	// maxExponentDigits bounds the exponent a number may be written with
	// before it is parsed: beyond it the value overflows numeric whatever the
	// mantissa, and strconv.Atoi would overflow int on the way to saying so.
	maxExponentDigits = 7
)

// numericInRange reports whether the number numberPattern matched as m fits
// Postgres's numeric: at most numericMaxIntegerDigits digits before the
// decimal point and a scale of at most numericMaxScale, once the exponent
// has been applied.
func numericInRange(m []string) bool {
	intPart, frac, expStr := m[2], m[3], m[4]
	exp := 0
	if expStr != "" {
		digits := strings.TrimLeft(strings.TrimLeft(expStr, "+-"), "0")
		if len(digits) > maxExponentDigits {
			return false
		}
		exp, _ = strconv.Atoi(expStr)
	}
	scale := len(frac) - exp
	if scale > numericMaxScale {
		return false
	}
	// Digits before the decimal point once the exponent is applied, leading
	// zeros of the whole digit string not counted.
	all := intPart + frac
	significant := strings.TrimLeft(all, "0")
	if significant == "" {
		return true // zero
	}
	leadingZeros := len(all) - len(significant)
	return len(intPart)+exp-leadingZeros <= numericMaxIntegerDigits
}

// parseDate reads YYYY-MM-DD naming a real day in a year from 0001 to 9999.
func parseDate(s string) (time.Time, bool) {
	m := datePattern.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}, false
	}
	return calendarDay(m[1], m[2], m[3])
}

// calendarDay builds the day year-month-day from its digit strings, or
// reports false if it does not exist: time.Date normalises February 30th to
// March, so the round trip is what tells a real day from an overflowing one.
func calendarDay(year, month, day string) (time.Time, bool) {
	y, _ := strconv.Atoi(year)
	mo, _ := strconv.Atoi(month)
	d, _ := strconv.Atoi(day)
	if y < 1 {
		return time.Time{}, false // Postgres has no year 0000
	}
	t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	if t.Year() != y || int(t.Month()) != mo || t.Day() != d {
		return time.Time{}, false
	}
	return t, true
}

// Postgres accepts a time zone displacement of up to 15:59:59 either side.
const maxOffsetHours = 15

// validTimestamp reports whether s is an RFC 3339 timestamp with an explicit
// offset that Postgres takes and the generated API can carry: a real day and
// time, an offset within Postgres's, microsecond precision at most, and an
// instant between 0001-01-01T00:00:00Z and the last microsecond of year 9999
// (encoding/json refuses to marshal a time.Time outside year 0 to 9999, and
// a UTC instant before year 1 would not have a positive year to begin with).
func validTimestamp(s string) bool {
	m := timestampPattern.FindStringSubmatch(s)
	if m == nil {
		return false
	}
	day, ok := calendarDay(m[1], m[2], m[3])
	if !ok {
		return false
	}
	hh, _ := strconv.Atoi(m[4])
	mm, _ := strconv.Atoi(m[5])
	ss, _ := strconv.Atoi(m[6])
	if hh > 23 || mm > 59 || ss > 59 {
		return false
	}
	nanos := 0
	if frac := m[7]; frac != "" {
		nanos, _ = strconv.Atoi(frac + strings.Repeat("0", 9-len(frac)))
	}
	offset := 0
	if m[8] != "" {
		oh, _ := strconv.Atoi(m[9])
		om, _ := strconv.Atoi(m[10])
		if oh > maxOffsetHours || om > 59 {
			return false
		}
		offset = oh*3600 + om*60
		if m[8] == "-" {
			offset = -offset
		}
	}
	utc := day.Add(time.Duration(hh)*time.Hour + time.Duration(mm)*time.Minute + time.Duration(ss)*time.Second + time.Duration(nanos)).
		Add(-time.Duration(offset) * time.Second)
	first := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC)
	last := time.Date(9999, 12, 31, 23, 59, 59, 999999000, time.UTC)
	return !utc.Before(first) && !utc.After(last)
}

// validJSONB reports whether s is JSON that Postgres's jsonb will store:
// well-formed, no string (or object key) containing the U+0000 escape, which
// jsonb cannot represent, no unpaired UTF-16 surrogate escape, and no number
// outside numeric's range.
func validJSONB(s string) bool {
	if !json.Valid([]byte(s)) || hasLoneSurrogateEscape(s) {
		return false
	}
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	for {
		tok, err := dec.Token()
		if err != nil {
			return true // io.EOF: json.Valid already vouched for the syntax
		}
		switch v := tok.(type) {
		case string:
			if strings.ContainsRune(v, 0) {
				return false
			}
		case json.Number:
			m := numberPattern.FindStringSubmatch(v.String())
			if m == nil || !numericInRange(m) {
				return false
			}
		}
	}
}

// hasLoneSurrogateEscape reports whether the well-formed JSON text s has, in
// a string or an object key, a \uD800-\uDFFF escape that is not half of a
// pair: a high surrogate must be followed at once by a \uDC00-\uDFFF escape,
// and a low one must have been consumed by such a pair. encoding/json turns a
// lone one into U+FFFD and says nothing, so the decoded strings cannot show
// it, and jsonb refuses it (22P02). The raw text is scanned, tracking string
// boundaries and escapes so that a backslash escaped by another (`\\ud800`)
// is not read as the start of one.
func hasLoneSurrogateEscape(s string) bool {
	inString := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !inString {
			inString = c == '"'
			continue
		}
		switch c {
		case '"':
			inString = false
		case '\\':
			if s[i+1] != 'u' { // json.Valid vouched for the text: an escape is complete
				i++
				continue
			}
			unit := hexUnit(s[i+2 : i+6])
			i += 5
			switch {
			case unit >= 0xDC00 && unit <= 0xDFFF:
				return true // a low surrogate with no high one before it
			case unit >= 0xD800 && unit <= 0xDBFF:
				if i+6 >= len(s) || s[i+1] != '\\' || s[i+2] != 'u' {
					return true
				}
				if low := hexUnit(s[i+3 : i+7]); low < 0xDC00 || low > 0xDFFF {
					return true
				}
				i += 6
			}
		}
	}
	return false
}

// hexUnit reads the four hexadecimal digits of a \u escape; json.Valid has
// already guaranteed they are four hexadecimal digits.
func hexUnit(h string) int {
	n, _ := strconv.ParseUint(h, 16, 16)
	return int(n)
}
