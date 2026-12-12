package gen

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

// The messages a json member's Validate can answer with. They are the client
// contract, so each is spelled out here rather than read from the generator.
const (
	jsonbMsgNUL       = "must not contain a NUL character"
	jsonbMsgJSON      = "must be valid JSON"
	jsonbMsgUTF8      = "must be valid UTF-8"
	jsonbMsgSurrogate = "must not contain an unpaired UTF-16 surrogate escape"
	jsonbMsgNumber    = "must not contain a number outside the supported range"
)

// jsonbCase is one value for one json column, with what the generated
// Validate must answer and what Postgres must answer for the same value.
type jsonbCase struct {
	label string
	// via is how the value reaches the input: "decode" is the member of a
	// request body (raw is the member's JSON text), "set" is a hook calling
	// Optional.Set with raw, which no request body can express when raw is
	// not valid JSON.
	via string
	// op is the input type: "create" or "update".
	op     string
	entity string // "widget" (optional json meta) or "gadget" (required doc, defaulted extra)
	column string
	raw    string
	// sqlstate is what Postgres answers to an INSERT of the value, "" when it
	// stores it. message is what Validate files under the column, "" when it
	// accepts the value.
	sqlstate string
	message  string
}

// meta is the common case: widget.meta, decoded from a create body.
func meta(label, raw, sqlstate, message string) jsonbCase {
	return jsonbCase{label, "decode", "create", "widget", "meta", raw, sqlstate, message}
}

// jsonbCases is the corpus both tests below run: the first through the
// generated Validate alone, the second against Postgres too. Every value
// class jsonb refuses -- an unpaired surrogate escape (22P02), invalid UTF-8
// (22021), a number outside numeric's range (22003), text that is not JSON at
// all (22P02) -- and, for each, the neighbouring values it accepts, because a
// check that refuses too much is a 422 for a document Postgres stores
// without complaint.
func jsonbCases() []jsonbCase {
	cases := []jsonbCase{
		// Unpaired surrogate escapes.
		meta("lone high surrogate in a string value", `{"a":"\ud800"}`, "22P02", jsonbMsgSurrogate),
		meta("lone low surrogate in a top-level string", `"\udc00"`, "22P02", jsonbMsgSurrogate),
		meta("lone low surrogate, the last one", `"\udfff"`, "22P02", jsonbMsgSurrogate),
		meta("lone high surrogate, the last one", `"\udbff"`, "22P02", jsonbMsgSurrogate),
		meta("high surrogate followed by a high one", `"\ud800\ud800"`, "22P02", jsonbMsgSurrogate),
		meta("high surrogate followed by an ordinary escape", `"\ud800\u0041"`, "22P02", jsonbMsgSurrogate),
		meta("high surrogate followed by a plain character", `"\ud800x"`, "22P02", jsonbMsgSurrogate),
		meta("high surrogate followed by an escaped character that is not a u escape", `"\ud800\n"`, "22P02", jsonbMsgSurrogate),
		// These four are as long as a pair, so the bound on the length does not
		// stop them: only the check that a backslash follows (no x, no \n) and
		// only the check that it is followed by a u (no \n, \/, \t after it) can.
		meta("high surrogate followed by a plain character, long enough for a pair", `"\ud800xudc00"`, "22P02", jsonbMsgSurrogate),
		meta("high surrogate followed by an escaped n, long enough for a pair", `"\ud800\ndc00"`, "22P02", jsonbMsgSurrogate),
		meta("high surrogate followed by an escaped slash, long enough for a pair", `"\ud800\/dc00"`, "22P02", jsonbMsgSurrogate),
		meta("high surrogate followed by an escaped tab in an object key, long enough for a pair", `{"k\ud800\tDC00":1}`, "22P02", jsonbMsgSurrogate),
		meta("high surrogate at the end of its string, another string after it", `["\ud800","\udc00"]`, "22P02", jsonbMsgSurrogate),
		meta("lone surrogate in an object key", `{"\ud800":1}`, "22P02", jsonbMsgSurrogate),
		meta("lone surrogate nested in arrays and objects", `[["a",{"b":"\udfff"}]]`, "22P02", jsonbMsgSurrogate),
		meta("a valid pair, then a lone high surrogate", `"\ud83d\ude00\ud800"`, "22P02", jsonbMsgSurrogate),
		meta("a valid pair, then a lone low surrogate", `"\ud83d\ude00\ude00"`, "22P02", jsonbMsgSurrogate),
		meta("a backslash escaped by another, then a real lone surrogate", `"\\\ud800"`, "22P02", jsonbMsgSurrogate),
		meta("a lone surrogate, then a NUL: the first in the document wins", `["\ud800","\u0000"]`, "22P02", jsonbMsgSurrogate),
		meta("a NUL, then a lone surrogate: the first in the document wins", `["\u0000","\ud800"]`, "22P05", jsonbMsgNUL),
		meta("a lone surrogate in a key, then an out-of-range number", `{"\ud800":1e131072}`, "22P02", jsonbMsgSurrogate),
		meta("a valid pair is accepted", `"\ud83d\ude00"`, "", ""),
		meta("a valid pair in capitals is accepted", `"\uD83D\uDE00"`, "", ""),
		meta("a valid pair in a key is accepted", `{"\ud83d\ude00":1}`, "", ""),
		meta("the first and last valid pairs are accepted", `["\ud800\udc00","\udbff\udfff"]`, "", ""),
		meta("a valid pair, then a NUL", `"\ud83d\ude00\u0000"`, "22P05", jsonbMsgNUL),
		meta("an escaped backslash before ud800 is not an escape", `"\\ud800"`, "", ""),
		meta("an escaped backslash before udc00 is not an escape", `{"a":"\\udc00"}`, "", ""),
		meta("the escapes either side of the surrogate range are accepted", `"\ud7ff\ue000"`, "", ""),
		meta("a surrogate in a text that is not an escape is accepted", `"ud800 and \\ud800"`, "", ""),

		// Invalid UTF-8 inside a string.
		meta("a byte that starts no sequence", "\"a\xffb\"", "22021", jsonbMsgUTF8),
		meta("a lone continuation byte", "\"\x80\"", "22021", jsonbMsgUTF8),
		meta("a truncated sequence", "\"\xe2\x82\"", "22021", jsonbMsgUTF8),
		meta("an overlong encoding of NUL", "\"\xc0\x80\"", "22021", jsonbMsgUTF8),
		meta("a surrogate encoded in UTF-8", "\"\xed\xa0\x80\"", "22021", jsonbMsgUTF8),
		meta("a code point above U+10FFFF", "\"\xf4\x90\x80\x80\"", "22021", jsonbMsgUTF8),
		meta("invalid UTF-8 in an object key", "{\"\xff\":1}", "22021", jsonbMsgUTF8),
		meta("invalid UTF-8 at the end of a nested document", "[{\"a\":[\"ok\",\"x\xfe\"]}]", "22021", jsonbMsgUTF8),
		meta("valid multi-byte text is accepted", "{\"é\":\"日本語😀\"}", "", ""),
		meta("U+10FFFF is accepted", "\"\xf4\x8f\xbf\xbf\"", "", ""),
		meta("the non-character U+FFFE is accepted", "\"\xef\xbf\xbe\"", "", ""),
		meta("the replacement character, written out, is accepted", "\"\xef\xbf\xbd\"", "", ""),
		meta("the replacement character, as an escape, is accepted", `"\ufffd"`, "", ""),

		// Numbers outside numeric's range.
		meta("one digit past the integer limit", `1e131072`, "22003", jsonbMsgNumber),
		meta("the last integer digit", `1e131071`, "", ""),
		meta("a negative number past the integer limit", `-1e131072`, "22003", jsonbMsgNumber),
		meta("a negative number at the integer limit", `-1e131071`, "", ""),
		meta("a negative number at the scale limit", `-1e-16383`, "", ""),
		meta("a negative fraction at the scale limit", `-0.5e-16382`, "", ""),
		meta("a number past the integer limit in an array", `[1,2,1e131072]`, "22003", jsonbMsgNumber),
		meta("a number past the integer limit as an object value", `{"a":{"b":1e131072}}`, "22003", jsonbMsgNumber),
		meta("a number past the integer limit after a string", `["a",1e131072]`, "22003", jsonbMsgNumber),
		meta("an uppercase signed exponent past the limit", `1E+131072`, "22003", jsonbMsgNumber),
		meta("an uppercase signed exponent at the limit", `1E+131071`, "", ""),
		meta("a fraction shifted past the limit", `0.1e131073`, "22003", jsonbMsgNumber),
		meta("a fraction shifted to the limit", `0.1e131072`, "", ""),
		meta("a fraction with leading zeros shifted past the limit", `0.001e131075`, "22003", jsonbMsgNumber),
		meta("a fraction with leading zeros shifted to the limit", `0.001e131074`, "", ""),
		meta("two integer digits past the limit", `10e131071`, "22003", jsonbMsgNumber),
		meta("two integer digits at the limit", `10e131070`, "", ""),
		meta("a thousand integer digits past the limit", "1"+strings.Repeat("0", 999)+"e130073", "22003", jsonbMsgNumber),
		meta("a thousand integer digits at the limit", "1"+strings.Repeat("0", 999)+"e130072", "", ""),
		meta("a scale one past the limit", `1e-16384`, "22003", jsonbMsgNumber),
		meta("a scale at the limit", `1e-16383`, "", ""),
		meta("a scale raised by a trailing fraction zero", `1.0e-16383`, "22003", jsonbMsgNumber),
		meta("a scale kept by a fraction digit", `1.5e-16382`, "", ""),
		meta("a fraction of zeros past the scale limit", `0.0e-16383`, "22003", jsonbMsgNumber),
		meta("a fraction of zeros at the scale limit", `0.0e-16382`, "", ""),
		meta("a long fraction past the scale limit", "0."+strings.Repeat("0", 16383)+"1", "22003", jsonbMsgNumber),
		meta("a long fraction at the scale limit", "0."+strings.Repeat("0", 16382)+"1", "", ""),
		meta("a negative fraction past the scale limit", `-0.0e-16383`, "22003", jsonbMsgNumber),
		meta("zero with a scale past the limit", `0e-16384`, "22003", jsonbMsgNumber),
		meta("zero with a scale at the limit", `0e-16383`, "", ""),
		meta("zero with a huge positive exponent is still zero", `0e131072`, "", ""),
		meta("negative zero", `-0`, "", ""),
		meta("zero with the largest exponent numeric reads", `0e1073741823`, "", ""),
		meta("zero with an exponent past the largest numeric reads", `0e1073741824`, "22003", jsonbMsgNumber),
		meta("an exponent beyond any integer", `1e999999999999`, "22003", jsonbMsgNumber),
		meta("a negative exponent beyond any integer", `1e-999999999999`, "22003", jsonbMsgNumber),
		meta("zero with an exponent beyond any integer", `0e999999999999`, "22003", jsonbMsgNumber),
		meta("an exponent too long for an int64", `1e99999999999999999999`, "22003", jsonbMsgNumber),
		meta("an exponent padded with zeros", `1e0000000000000000000000001`, "", ""),
		meta("a number beyond float64 but within numeric", `[1e400,-1e309]`, "", ""),
		meta("ordinary numbers", `[0,-1,2.5,1e3,-2.5E-3,12345678901234567890]`, "", ""),
		meta("a number-looking string is not a number", `"1e131072"`, "", ""),
		meta("a number-looking key is not a number", `{"1e999999999999":1}`, "", ""),
		meta("a number-looking string after an escaped quote is not a number", `["a\"1e999999999999",1]`, "", ""),
		meta("a number after a string holding an escaped backslash", `["a\\",1e131072]`, "22003", jsonbMsgNumber),

		// NUL, unchanged by the single walk that now covers it.
		meta("NUL in a string value", `{"a":"x\u0000y"}`, "22P05", jsonbMsgNUL),
		meta("NUL in an object key", `{"x\u0000y":1}`, "22P05", jsonbMsgNUL),
		meta("an out-of-range number, then a NUL: the first in the document wins", `{"a":1e131072,"b":"\u0000"}`, "22003", jsonbMsgNumber),
		meta("an escaped backslash before u0000 is not a NUL", `{"a":"x\\u0000y"}`, "", ""),
		meta("a real NUL after an escaped backslash", `"\\\u0000"`, "22P05", jsonbMsgNUL),

		// Text that is not JSON, which only a hook can put in a member.
		{"a hook sets an unfinished object", "set", "create", "widget", "meta", `{"a":`, "22P02", jsonbMsgJSON},
		{"a hook sets an empty value", "set", "create", "widget", "meta", ``, "22P02", jsonbMsgJSON},
		{"a hook sets text after a document", "set", "create", "widget", "meta", `{"a":1} x`, "22P02", jsonbMsgJSON},
		{"a hook sets two documents", "set", "create", "widget", "meta", `{"a":1}{"b":2}`, "22P02", jsonbMsgJSON},
		{"a hook sets a trailing comma", "set", "create", "widget", "meta", `[1,]`, "22P02", jsonbMsgJSON},
		{"a hook sets single quotes", "set", "create", "widget", "meta", `{'a':1}`, "22P02", jsonbMsgJSON},
		{"a hook sets NaN", "set", "create", "widget", "meta", `NaN`, "22P02", jsonbMsgJSON},
		{"a hook sets a leading zero", "set", "create", "widget", "meta", `01`, "22P02", jsonbMsgJSON},
		{"a hook sets a bad escape", "set", "create", "widget", "meta", `"\x"`, "22P02", jsonbMsgJSON},
		{"a hook sets a truncated u escape", "set", "create", "widget", "meta", `"\u12"`, "22P02", jsonbMsgJSON},
		{"a hook sets a valid document", "set", "create", "widget", "meta", `{"a":[1,"b",null]}`, "", ""},
		{"a hook sets a JSON null as a value", "set", "create", "widget", "meta", `null`, "", ""},
		{"a hook sets a document with a lone surrogate", "set", "create", "widget", "meta", `"\ud800"`, "22P02", jsonbMsgSurrogate},
		{"a hook sets a document with invalid UTF-8", "set", "create", "widget", "meta", "\"\xff\"", "22021", jsonbMsgUTF8},
		{"a hook sets a number out of range", "set", "create", "widget", "meta", `1e131072`, "22003", jsonbMsgNumber},
		{"a hook sets a document with a NUL", "set", "create", "widget", "meta", `"\u0000"`, "22P05", jsonbMsgNUL},

		// The two required shapes, whose branches of the template differ.
		{"required json, lone surrogate", "decode", "create", "gadget", "doc", `{"a":"\ud800"}`, "22P02", jsonbMsgSurrogate},
		{"required json, lone surrogate in a key", "decode", "create", "gadget", "doc", `{"\udc00":1}`, "22P02", jsonbMsgSurrogate},
		{"required json, a valid pair", "decode", "create", "gadget", "doc", `["\ud83d\ude00"]`, "", ""},
		{"required json, invalid UTF-8", "decode", "create", "gadget", "doc", "\"\xff\"", "22021", jsonbMsgUTF8},
		{"required json, number past the limit", "decode", "create", "gadget", "doc", `[1e131072]`, "22003", jsonbMsgNumber},
		{"required json, number at the limit", "decode", "create", "gadget", "doc", `[1e131071]`, "", ""},
		{"required json, a hook sets an unfinished document", "set", "create", "gadget", "doc", `[1,`, "22P02", jsonbMsgJSON},
		{"required json with a default, lone surrogate", "decode", "create", "gadget", "extra", `{"a":"\ud800"}`, "22P02", jsonbMsgSurrogate},
		{"required json with a default, a valid pair", "decode", "create", "gadget", "extra", `["\ud83d\ude00"]`, "", ""},
		{"required json with a default, invalid UTF-8", "decode", "create", "gadget", "extra", "{\"\xff\":1}", "22021", jsonbMsgUTF8},
		{"required json with a default, number past the scale limit", "decode", "create", "gadget", "extra", `1e-16384`, "22003", jsonbMsgNumber},
		{"required json with a default, number at the scale limit", "decode", "create", "gadget", "extra", `1e-16383`, "", ""},
		{"required json with a default, a hook sets an empty value", "set", "create", "gadget", "extra", ``, "22P02", jsonbMsgJSON},

		// The same members through UpdateInput.
		{"update: lone surrogate", "decode", "update", "widget", "meta", `{"a":"\udc00"}`, "22P02", jsonbMsgSurrogate},
		{"update: a valid pair", "decode", "update", "widget", "meta", `"\ud83d\ude00"`, "", ""},
		{"update: invalid UTF-8", "decode", "update", "widget", "meta", "\"\xff\"", "22021", jsonbMsgUTF8},
		{"update: number past the limit", "decode", "update", "widget", "meta", `1e131072`, "22003", jsonbMsgNumber},
		{"update: a hook sets an unfinished document", "set", "update", "widget", "meta", `{"a"`, "22P02", jsonbMsgJSON},
		{"update: required json, lone surrogate", "decode", "update", "gadget", "doc", `"\ud800"`, "22P02", jsonbMsgSurrogate},
		{"update: required json, a hook sets an empty value", "set", "update", "gadget", "doc", ``, "22P02", jsonbMsgJSON},
		{"update: required json with a default, number past the limit", "decode", "update", "gadget", "extra", `1e131072`, "22003", jsonbMsgNumber},
		{"update: required json with a default, invalid UTF-8", "decode", "update", "gadget", "extra", "\"\xff\"", "22021", jsonbMsgUTF8},
	}
	return cases
}

// jsonbHarnessSrc is a hand-written program that Validates, one per
// command-line argument, an input of the generated model package and prints
// one line per argument: "accepted", or "rejected " and the Fields of the
// *model.ValidationError, which fmt prints with its keys sorted. An argument
// is "via|op|entity|column|raw": see jsonbCase. For via "decode", raw is a
// complete request body; for "set" it is the value a hook gives the member,
// the rest of a create body being the smallest valid one. %[1]s is the
// generated model package's import path (runGeneratedHarness).
const jsonbHarnessSrc = `package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"%[1]s"
)

var createBase = map[string]string{
	"widget": ` + "`" + `{"name":"ok","status":"draft","code":"c"}` + "`" + `,
	"gadget": ` + "`" + `{"doc":{}}` + "`" + `,
}

func main() {
	for _, arg := range os.Args[1:] {
		f := strings.SplitN(arg, "|", 5)
		via, op, entity, column, raw := f[0], f[1], f[2], f[3], f[4]

		body := raw
		if via == "set" {
			body = "{}"
			if op == "create" {
				body = createBase[entity]
			}
		}

		var in interface{ Validate() error }
		var set func(json.RawMessage)
		switch op + " " + entity + " " + column {
		case "create widget meta":
			v := new(model.WidgetCreateInput)
			in, set = v, v.Meta.Set
		case "update widget meta":
			v := new(model.WidgetUpdateInput)
			in, set = v, v.Meta.Set
		case "create gadget doc":
			v := new(model.GadgetCreateInput)
			in, set = v, v.Doc.Set
		case "create gadget extra":
			v := new(model.GadgetCreateInput)
			in, set = v, v.Extra.Set
		case "update gadget doc":
			v := new(model.GadgetUpdateInput)
			in, set = v, v.Doc.Set
		case "update gadget extra":
			v := new(model.GadgetUpdateInput)
			in, set = v, v.Extra.Set
		default:
			panic("unknown member " + op + " " + entity + " " + column)
		}
		if err := json.Unmarshal([]byte(body), in); err != nil {
			panic(err)
		}
		if via == "set" {
			set(json.RawMessage(raw))
		}

		switch err := in.Validate().(type) {
		case nil:
			fmt.Println("accepted")
		case *model.ValidationError:
			fmt.Println("rejected", err.Fields)
		default:
			panic(fmt.Sprintf("Validate returned a %%T", err))
		}
	}
}
`

// jsonbArgs renders cases as the harness's arguments, and wantTranscript as
// the lines it must print.
func jsonbArgs(t *testing.T, cases []jsonbCase) (args, wantTranscript []string) {
	t.Helper()
	for _, c := range cases {
		raw := c.raw
		if c.via == "decode" {
			raw = jsonbBody(t, c)
		}
		args = append(args, strings.Join([]string{c.via, c.op, c.entity, c.column, raw}, "|"))
		if c.message == "" {
			wantTranscript = append(wantTranscript, "accepted")
		} else {
			wantTranscript = append(wantTranscript, fmt.Sprintf("rejected map[%s:%s]", c.column, c.message))
		}
	}
	return args, wantTranscript
}

// jsonbBody is the request body of a "decode" case: the column's value in the
// smallest valid body of its input type, which for an update is no other
// member at all.
func jsonbBody(t *testing.T, c jsonbCase) string {
	t.Helper()
	member := `"` + c.column + `":` + c.raw
	switch {
	case c.op == "update":
		return "{" + member + "}"
	case c.entity == "widget" && c.column == "meta":
		return `{"name":"ok","status":"draft","code":"c",` + member + "}"
	case c.entity == "gadget" && c.column == "doc":
		return "{" + member + "}"
	case c.entity == "gadget" && c.column == "extra":
		return `{"doc":{},` + member + "}"
	}
	t.Fatalf("%s: no body for %s.%s", c.label, c.entity, c.column)
	return ""
}

// TestGeneratedValidate_JSONBRuns executes the generated Validate over
// jsonbCases (issue #83) and compares what it answers to a literal, line by
// line. It needs no database: the SQLSTATE column of the corpus is
// TestGeneratedValidate_JSONBAgreesWithPostgres's to check.
func TestGeneratedValidate_JSONBRuns(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping: it shells out to `go run`")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skipf("no go toolchain on PATH: %v", err)
	}

	cases := jsonbCases()
	args, want := jsonbArgs(t, cases)
	got := strings.Split(strings.TrimSuffix(string(runGeneratedHarness(t, validateRunSchema(t), jsonbHarnessSrc, args...)), "\n"), "\n")
	if len(got) != len(cases) {
		t.Fatalf("the harness printed %d verdicts for %d inputs:\n%s", len(got), len(cases), strings.Join(got, "\n"))
	}
	for i, c := range cases {
		if got[i] != want[i] {
			t.Errorf("%s: Validate said %q, want %q", c.label, got[i], want[i])
		}
	}
}

// TestGeneratedValidate_JSONBAgreesWithPostgres is issue #83's boundary test:
// for every value of jsonbCases the generated Validate refuses it exactly when
// Postgres's jsonb does, and Postgres's own SQLSTATE is the one the corpus
// records. A value Validate lets through and jsonb refuses is a 500 (spec
// §6.7 maps none of 22P02, 22021, 22003); a value Validate refuses and jsonb
// stores is a 422 for a document the database would have kept.
//
// The INSERT goes through the table internal/ddl emits for validateRunSchema,
// with the value as a parameter; a case Postgres answers with something that
// is not a database error (the driver refusing to send it) fails the test,
// since that proves nothing about jsonb. The accepted cases are as
// load-bearing as the refused ones.
func TestGeneratedValidate_JSONBAgreesWithPostgres(t *testing.T) {
	url := requireValidateDB(t)

	cases := jsonbCases()
	args, wantTranscript := jsonbArgs(t, cases)
	schema := validateRunSchema(t)
	transcript := strings.Split(strings.TrimSuffix(string(runGeneratedHarness(t, schema, jsonbHarnessSrc, args...)), "\n"), "\n")
	if len(transcript) != len(cases) {
		t.Fatalf("the harness printed %d verdicts for %d inputs:\n%s", len(transcript), len(cases), strings.Join(transcript, "\n"))
	}

	ctx, conn := freshValidateSchema(t, url, "lapigo_validate_jsonb", schema)

	for i, c := range cases {
		gotCode, err := insertValidateRow(t, ctx, conn, c.entity, c.column, c.raw, c.label)
		if gotCode != c.sqlstate {
			t.Errorf("%s: Postgres SQLSTATE = %q, want %q (%v)", c.label, gotCode, c.sqlstate, err)
		}
		validateAccepted := transcript[i] == "accepted"
		if dbAccepted := gotCode == ""; validateAccepted != dbAccepted {
			t.Errorf("%s: Validate says %q, Postgres SQLSTATE %q -- they must agree on every value", c.label, transcript[i], gotCode)
		}
		if transcript[i] != wantTranscript[i] {
			t.Errorf("%s: Validate said %q, want %q", c.label, transcript[i], wantTranscript[i])
		}
	}
}
