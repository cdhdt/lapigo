package validate

import "strings"

// defaultCase is one `default:` literal on one field type, with the verdict
// Validate must reach and, where the verdict is stricter than Postgres's, why.
//
// The table is shared by two tests that must agree: TestValidateDefaults_Corpus
// (no database; runs everywhere) pins the validator's verdict on every row,
// and TestValidateDefaults_AgainstPostgres (defaults_db_test.go) applies the
// DDL internal/ddl emits for the same row to a real Postgres and holds the
// validator to it. A verdict written down here and never confronted with the
// database is the opinion this table exists to replace.
type defaultCase struct {
	// decl is the field's type clause as written in lapigo.yaml, e.g.
	// "type: string, max: 3".
	decl string
	// lit is the literal after `default:`, written quoted so that the YAML
	// scalar is a string and arrives in the IR byte for byte.
	lit string
	// ok is Validate's expected verdict: true when it must report nothing.
	ok bool
	// stricter is set on a row Validate rejects although Postgres accepts the
	// DDL, and says why the project refuses it anyway. The database test
	// requires it exactly there: a rejected row Postgres also rejects needs no
	// justification, and an unexplained one Postgres accepts is a drift.
	stricter string
}

const (
	whySpelling    = "Postgres accepts spellings that depend on its version or its DateStyle; the format is fixed instead"
	whyJSONNumber  = "the value is read back as JSON, which has no spelling for it"
	whyTruncation  = "Postgres truncates silently, so the stored default would not be the one written"
	whyNoZone      = "an offset-less timestamp is read in the session's time zone: the same migration would store two instants"
	whyJSONRange   = "the value would not marshal as JSON once read back"
	whyKeywordType = "the keyword would fill the column with text that is not what the field means"
)

var (
	enumDecl    = "type: enum, values: [a, b]"
	stringDecl  = "type: string, max: 3"
	stringBare  = "type: string"
	decimalDecl = "type: decimal"
)

// longDigits is the one literal that cannot be written inline: n nines.
func longDigits(n int) string { return strings.Repeat("9", n) }

var defaultCorpus = []defaultCase{
	// enum: the CHECK constraint is what refuses, and only at INSERT time --
	// CREATE TABLE accepts the bogus default, which is why the database
	// test inserts a row.
	{enumDecl, "a", true, ""},
	{enumDecl, "b", true, ""},
	{enumDecl, "bogus", false, ""},
	{enumDecl, "A", false, ""},
	{enumDecl, "a ", false, ""},
	{enumDecl, "", false, ""},

	// string with max: varchar(n) counts characters, not bytes.
	{stringDecl, "abc", true, ""},
	{stringDecl, "", true, ""},
	{stringDecl, "a'b", true, ""},
	{stringDecl, "日本語", true, ""},
	{stringDecl, "été", true, ""},
	{stringDecl, "abcd", false, ""},
	{stringDecl, "éééé", false, ""},
	{stringDecl, "日本語語", false, ""},
	{stringDecl, "abc   ", false, whyTruncation},
	{stringDecl, "a\u0000b", false, ""},
	{stringBare, strings.Repeat("x", 5000), true, ""},
	{stringBare, "a\u0000b", false, ""},
	{"type: text", "anything at all", true, ""},
	{"type: text", "a\u0000", false, ""},

	// int and bigint: decimal digits within the type's own bounds.
	{"type: int", "0", true, ""},
	{"type: int", "5", true, ""},
	{"type: int", "-5", true, ""},
	{"type: int", "007", true, ""},
	{"type: int", "2147483647", true, ""},
	{"type: int", "-2147483648", true, ""},
	{"type: int", "2147483648", false, ""},
	{"type: int", "-2147483649", false, ""},
	{"type: int", longDigits(40), false, ""},
	{"type: int", "5.0", false, ""},
	{"type: int", "1e3", false, ""},
	{"type: int", "abc", false, ""},
	{"type: int", "", false, ""},
	{"type: int", "- 5", false, ""},
	{"type: int", " 5 ", false, whySpelling},
	{"type: int", "+5", false, whySpelling},
	{"type: int", "0x10", false, whySpelling},
	{"type: int", "1_000", false, whySpelling},
	{"type: bigint", "9223372036854775807", true, ""},
	{"type: bigint", "-9223372036854775808", true, ""},
	{"type: bigint", "9223372036854775808", false, ""},
	{"type: bigint", "-9223372036854775809", false, ""},
	{"type: bigint", "1.5", false, ""},

	// float: JSON number grammar, within double precision.
	{"type: float", "0", true, ""},
	{"type: float", "-0", true, ""},
	{"type: float", "1.5", true, ""},
	{"type: float", "-1.5e-3", true, ""},
	{"type: float", "1e308", true, ""},
	{"type: float", "1e-320", true, ""},
	{"type: float", "0e-400", true, ""},
	{"type: float", "1e400", false, ""},
	{"type: float", "-1e400", false, ""},
	{"type: float", "1e-400", false, ""},
	{"type: float", "1.7976931348623159e308", false, ""},
	{"type: float", ".inf", false, ""},
	{"type: float", "1_0", false, ""},
	{"type: float", "abc", false, ""},
	{"type: float", "", false, ""},
	{"type: float", "NaN", false, whyJSONNumber},
	{"type: float", "Infinity", false, whyJSONNumber},
	{"type: float", ".5", false, whySpelling},
	{"type: float", "5.", false, whySpelling},
	{"type: float", "0x10", false, whySpelling},

	// decimal: JSON number grammar, within numeric's digit limits (131072
	// before the point, 16383 after, once the exponent has been applied).
	{decimalDecl, "0", true, ""},
	{decimalDecl, "1.5", true, ""},
	{decimalDecl, "-0.00", true, ""},
	{decimalDecl, "12.50", true, ""},
	{decimalDecl, "1e5", true, ""},
	{decimalDecl, "1e131071", true, ""},
	{decimalDecl, "1e-16383", true, ""},
	{decimalDecl, longDigits(131072), true, ""},
	{decimalDecl, "0." + strings.Repeat("0", 16382) + "1", true, ""},
	{decimalDecl, "1e131072", false, ""},
	{decimalDecl, "1e-16384", false, ""},
	{decimalDecl, "1e1000000", false, ""},
	{decimalDecl, "1e-1000000", false, ""},
	{decimalDecl, "1e99999999999999999999", false, ""},
	{decimalDecl, longDigits(131073), false, ""},
	{decimalDecl, "0." + strings.Repeat("0", 16383) + "1", false, ""},
	{decimalDecl, "abc", false, ""},
	{decimalDecl, "", false, ""},
	{decimalDecl, "1_0", false, whySpelling},
	{decimalDecl, "NaN", false, whyJSONNumber},
	{decimalDecl, "Infinity", false, whyJSONNumber},
	{decimalDecl, ".5", false, whySpelling},
	{decimalDecl, "5.", false, whySpelling},
	{decimalDecl, "0x10", false, whySpelling},

	// bool: the two words JSON and YAML share.
	{"type: bool", "true", true, ""},
	{"type: bool", "false", true, ""},
	{"type: bool", "TRUE", true, ""},
	{"type: bool", "False", true, ""},
	{"type: bool", "", false, ""},
	{"type: bool", "maybe", false, ""},
	{"type: bool", "truee", false, ""},
	{"type: bool", "yes", false, whySpelling},
	{"type: bool", "1", false, whySpelling},
	{"type: bool", "t", false, whySpelling},
	{"type: bool", "on", false, whySpelling},

	// date: YYYY-MM-DD, a real calendar day, year 0001 to 9999.
	{"type: date", "2026-12-12", true, ""},
	{"type: date", "0001-01-01", true, ""},
	{"type: date", "9999-12-31", true, ""},
	{"type: date", "2024-02-29", true, ""},
	{"type: date", "2025-02-29", false, ""},
	{"type: date", "2026-02-30", false, ""},
	{"type: date", "2026-13-01", false, ""},
	{"type: date", "2026-00-10", false, ""},
	{"type: date", "0000-01-01", false, ""},
	{"type: date", "x", false, ""},
	{"type: date", "", false, ""},
	{"type: date", "today", false, whySpelling},
	{"type: date", "infinity", false, whySpelling},
	{"type: date", "12/12/2026", false, whySpelling},
	{"type: date", "20261212", false, whySpelling},
	{"type: date", "2026-1-1", false, whySpelling},
	{"type: date", "99999-01-01", false, whySpelling},
	{"type: date", "2026-12-12 10:00:00", false, whySpelling},
	{"type: date", "2026-12-12T10:00:00Z", false, whySpelling},

	// timestamp: RFC 3339 with an explicit offset, within the years JSON can
	// carry, at microsecond precision.
	{"type: timestamp", "2026-12-12T10:00:00Z", true, ""},
	{"type: timestamp", "2026-12-12T10:00:00.123456Z", true, ""},
	{"type: timestamp", "2026-12-12T10:00:00+05:30", true, ""},
	{"type: timestamp", "2026-12-12T10:00:00-15:59", true, ""},
	{"type: timestamp", "2026-12-12T10:00:00+15:59", true, ""},
	{"type: timestamp", "0001-01-01T00:00:00Z", true, ""},
	{"type: timestamp", "9999-12-31T23:59:59Z", true, ""},
	{"type: timestamp", "2026-12-12T10:00:00+16:00", false, ""},
	{"type: timestamp", "2026-12-12T10:00:00+99:00", false, ""},
	{"type: timestamp", "2026-12-12T10:00:00+00:60", false, ""},
	{"type: timestamp", "0000-12-12T10:00:00Z", false, ""},
	{"type: timestamp", "2026-02-30T10:00:00Z", false, ""},
	{"type: timestamp", "2026-12-12T25:00:00Z", false, ""},
	{"type: timestamp", "2026-12-12T10:60:00Z", false, ""},
	{"type: timestamp", "x", false, ""},
	{"type: timestamp", "", false, ""},
	{"type: timestamp", "2026-12-12T10:00:00", false, whyNoZone},
	{"type: timestamp", "2026-12-12 10:00:00", false, whyNoZone},
	{"type: timestamp", "2026-12-12 10:00:00Z", false, whySpelling},
	{"type: timestamp", "2026-12-12t10:00:00z", false, whySpelling},
	{"type: timestamp", "2026-12-12T10:00:00+05", false, whySpelling},
	{"type: timestamp", "2026-12-12T23:59:60Z", false, whySpelling},
	{"type: timestamp", "2026-12-12T24:00:00Z", false, whySpelling},
	{"type: timestamp", "2026-12-12T10:00:00.1234567Z", false, whyTruncation},
	{"type: timestamp", "infinity", false, whySpelling},
	{"type: timestamp", "0001-01-01T00:00:00+15:00", false, whyJSONRange},
	{"type: timestamp", "9999-12-31T23:59:59-15:00", false, whyJSONRange},

	// uuid: the canonical 8-4-4-4-12 form.
	{"type: uuid", "123e4567-e89b-12d3-a456-426614174000", true, ""},
	{"type: uuid", "123E4567-E89B-12D3-A456-426614174000", true, ""},
	{"type: uuid", "00000000-0000-0000-0000-000000000000", true, ""},
	{"type: uuid", "123e4567-e89b-12d3-a456-42661417400", false, ""},
	{"type: uuid", "123e4567-e89b-12d3-a456-42661417400g", false, ""},
	{"type: uuid", "", false, ""},
	{"type: uuid", "{123e4567-e89b-12d3-a456-426614174000}", false, whySpelling},
	{"type: uuid", "123e4567e89b12d3a456426614174000", false, whySpelling},

	// json: valid JSON that jsonb can store.
	{"type: json", `{"a":1}`, true, ""},
	{"type: json", `[]`, true, ""},
	{"type: json", `null`, true, ""},
	{"type: json", `"x"`, true, ""},
	{"type: json", `5`, true, ""},
	{"type: json", ` 5 `, true, ""},
	{"type: json", `[1e5]`, true, ""},
	{"type: json", `{"a":"it's"}`, true, ""},
	{"type: json", `abc`, false, ""},
	{"type: json", ``, false, ""},
	{"type: json", `{"a":`, false, ""},
	{"type: json", `{"a":1,}`, false, ""},
	{"type: json", `"\u0000"`, false, ""},
	{"type: json", `{"\u0000":1}`, false, ""},
	{"type: json", `[1e999999]`, false, ""},

	// A lone UTF-16 surrogate escape: encoding/json turns it into U+FFFD and
	// accepts it, jsonb refuses it. Only a high surrogate immediately followed
	// by a low one is a character.
	{"type: json", `"\ud800"`, false, ""},
	{"type: json", `["\udfff"]`, false, ""},
	{"type: json", `{"\ud800":1}`, false, ""},
	{"type: json", `"\ude00\ud83d"`, false, ""},
	{"type: json", `"\ud83dx"`, false, ""},
	{"type: json", `"\ud83d\u0041"`, false, ""},
	{"type: json", `"\ud83d\ud83d\ude00"`, false, ""},
	{"type: json", `"\ud83d\ude00"`, true, ""},
	{"type: json", `"\uD83D\uDE00"`, true, ""},
	{"type: json", `"😀"`, true, ""},
	{"type: json", `"\\ud800"`, true, ""},
	{"type: json", `["\\", "\ud83d\ude00"]`, true, ""},
}

// keywordCase is `default: now` or `default: uuid` on one field type. The
// keywords keep their own meaning (spec §3.1): they are not literals, so what
// is checked is only whether the column can hold what they produce.
type keywordCase struct {
	decl     string
	keyword  string
	ok       bool
	stricter string
}

var keywordCorpus = []keywordCase{
	{"type: timestamp", "now", true, ""},
	{"type: date", "now", true, ""},
	{"type: int", "now", false, ""},
	{"type: bigint", "now", false, ""},
	{"type: float", "now", false, ""},
	{"type: decimal", "now", false, ""},
	{"type: bool", "now", false, ""},
	{"type: uuid", "now", false, ""},
	{"type: json", "now", false, ""},
	{"type: string, max: 5", "now", false, ""},
	{enumDecl, "now", false, ""},
	{"type: text", "now", false, whyKeywordType},
	{stringBare, "now", false, whyKeywordType},
	{"type: string, max: 100", "now", false, whyKeywordType},

	// uuid is minted client-side as 36 characters of text, so a column can
	// hold it only if it is a uuid or text wide enough.
	{"type: uuid", "uuid", true, ""},
	{"type: text", "uuid", true, ""},
	{stringBare, "uuid", true, ""},
	{"type: string, max: 36", "uuid", true, ""},
	{"type: string, max: 40", "uuid", true, ""},
	{"type: string, max: 35", "uuid", false, ""},
	{"type: int", "uuid", false, ""},
	{"type: bigint", "uuid", false, ""},
	{"type: float", "uuid", false, ""},
	{"type: decimal", "uuid", false, ""},
	{"type: bool", "uuid", false, ""},
	{"type: timestamp", "uuid", false, ""},
	{"type: date", "uuid", false, ""},
	{"type: json", "uuid", false, ""},
	{enumDecl, "uuid", false, ""},
}
