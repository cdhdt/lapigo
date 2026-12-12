package validate

import "testing"

// TestValidateDefaults_UnquotedScalars holds Validate to a default written the
// way a user writes it: bare, not as the quoted string the corpus
// (defaults_corpus_test.go) uses to keep the YAML scalar a string whatever it
// looks like. A bare `0x10` is an integer to YAML, and what reaches the
// validator is the text written, not the number it stands for (spec §3.1.1,
// "read as written"); the corpus rows for `0x10`, `+5` and `1_000` pass
// whether or not the parser does that, because by then they are strings.
//
// Each diagnostic is rendered whole, caret and hint included: the message is
// the contract, and it quotes the literal exactly as the user wrote it.
func TestValidateDefaults_UnquotedScalars(t *testing.T) {
	const intHint = "   an int default is a whole number in decimal digits, e.g. `default: 5`"
	const floatHint = "   a float default is a decimal number such as `1.5` or `-2e-3`; NaN, Infinity and hexadecimal forms are not accepted"
	const timestampHint = "   a timestamp default is RFC 3339 with an explicit offset, a year from 0001 to 9999 and at most six fractional digits, e.g. `2026-12-12T10:00:00Z`; use `default: now` for the time of the insert"
	const uuidHint = "   a uuid default is 8-4-4-4-12 hexadecimal digits, e.g. `123e4567-e89b-12d3-a456-426614174000`; use `default: uuid` to generate one"

	tests := []struct {
		name    string
		decl    string
		written string
		want    string // "" when Validate must report nothing
	}{
		{
			name: "int 0x10 is not a decimal integer", decl: "type: int", written: "0x10",
			want: "lapigo.yaml:5:32: default \"0x10\" is not a valid int for field \"c\"\n" +
				"   5 |       c: { type: int, default: 0x10 }\n" +
				"     |                                ^^^^\n" + intHint,
		},
		{
			name: "int +5 is not a decimal integer", decl: "type: int", written: "+5",
			want: "lapigo.yaml:5:32: default \"+5\" is not a valid int for field \"c\"\n" +
				"   5 |       c: { type: int, default: +5 }\n" +
				"     |                                ^^\n" + intHint,
		},
		{
			name: "int 1_000 is not a decimal integer", decl: "type: int", written: "1_000",
			want: "lapigo.yaml:5:32: default \"1_000\" is not a valid int for field \"c\"\n" +
				"   5 |       c: { type: int, default: 1_000 }\n" +
				"     |                                ^^^^^\n" + intHint,
		},
		{
			name: "bigint 0o17 is not a decimal integer", decl: "type: bigint", written: "0o17",
			want: "lapigo.yaml:5:35: default \"0o17\" is not a valid bigint for field \"c\"\n" +
				"   5 |       c: { type: bigint, default: 0o17 }\n" +
				"     |                                   ^^^^\n" +
				"   a bigint default is a whole number in decimal digits, e.g. `default: 5`",
		},
		{name: "int 007 keeps its zeros and is a decimal integer", decl: "type: int", written: "007"},
		{name: "int -007", decl: "type: int", written: "-007"},
		{name: "int 5", decl: "type: int", written: "5"},
		{
			name: "int .inf", decl: "type: int", written: ".inf",
			want: "lapigo.yaml:5:32: default \".inf\" is not a valid int for field \"c\"\n" +
				"   5 |       c: { type: int, default: .inf }\n" +
				"     |                                ^^^^\n" + intHint,
		},
		{
			name: "float .inf is not a number", decl: "type: float", written: ".inf",
			want: "lapigo.yaml:5:34: default \".inf\" is not a valid float for field \"c\"\n" +
				"   5 |       c: { type: float, default: .inf }\n" +
				"     |                                  ^^^^\n" + floatHint,
		},
		{
			name: "float -.Inf keeps its case", decl: "type: float", written: "-.Inf",
			want: "lapigo.yaml:5:34: default \"-.Inf\" is not a valid float for field \"c\"\n" +
				"   5 |       c: { type: float, default: -.Inf }\n" +
				"     |                                  ^^^^^\n" + floatHint,
		},
		{
			name: "float .NaN keeps its case", decl: "type: float", written: ".NaN",
			want: "lapigo.yaml:5:34: default \".NaN\" is not a valid float for field \"c\"\n" +
				"   5 |       c: { type: float, default: .NaN }\n" +
				"     |                                  ^^^^\n" + floatHint,
		},
		{name: "float 1.50", decl: "type: float", written: "1.50"},
		{name: "float -1.5E+3", decl: "type: float", written: "-1.5E+3"},
		{name: "text .inf is the text .inf", decl: "type: text", written: ".inf"},
		{name: "text .nan is the text .nan", decl: "type: text", written: ".nan"},
		{name: "bounded string .NaN is the text .NaN", decl: "type: string, max: 4", written: ".NaN"},
		{
			name: "bounded string .inf counts its four characters", decl: "type: string, max: 3", written: ".inf",
			want: "lapigo.yaml:5:43: default \".inf\" has 4 characters, more than the max of 3 for field \"c\"\n" +
				"   5 |       c: { type: string, max: 3, default: .inf }\n" +
				"     |                                           ^^^^\n" +
				"   the column is varchar(3) and refuses a longer value; shorten the default or raise `max`",
		},
		{
			name: "timestamp Now is a literal, not the keyword", decl: "type: timestamp", written: "Now",
			want: "lapigo.yaml:5:38: default \"Now\" is not a valid timestamp for field \"c\"\n" +
				"   5 |       c: { type: timestamp, default: Now }\n" +
				"     |                                      ^^^\n" + timestampHint,
		},
		{
			name: "timestamp NOW is a literal, not the keyword", decl: "type: timestamp", written: "NOW",
			want: "lapigo.yaml:5:38: default \"NOW\" is not a valid timestamp for field \"c\"\n" +
				"   5 |       c: { type: timestamp, default: NOW }\n" +
				"     |                                      ^^^\n" + timestampHint,
		},
		{
			name: "uuid UUID is a literal, not the keyword", decl: "type: uuid", written: "UUID",
			want: "lapigo.yaml:5:33: default \"UUID\" is not a valid uuid for field \"c\"\n" +
				"   5 |       c: { type: uuid, default: UUID }\n" +
				"     |                                 ^^^^\n" + uuidHint,
		},
		{name: "text Now is the text Now", decl: "type: text", written: "Now"},
		{name: "text UUID is the text UUID", decl: "type: text", written: "UUID"},
		{name: "bounded string Now fits its max", decl: "type: string, max: 3", written: "Now"},
		{name: "enum member Now is a value of the enum", decl: "type: enum, values: [Now, later]", written: "Now"},
		// The controls: the lowercase keywords, bare, still are keywords.
		{name: "timestamp now", decl: "type: timestamp", written: "now"},
		{name: "uuid uuid", decl: "type: uuid", written: "uuid"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			src, _, _ := defaultSchema(tc.decl, tc.written)
			schema, f := parseFrozen(t, src)
			got := Validate(schema, f.Name).Render(f)
			if got != tc.want {
				t.Errorf("rendered diagnostics mismatch.\n got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}
