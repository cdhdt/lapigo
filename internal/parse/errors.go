package parse

import (
	"bytes"
	"strings"
	"unicode/utf8"

	yaml "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/token"

	"github.com/cdhdt/lapigo/internal/diag"
)

// syntaxErrorDiagnostic converts a *yaml.SyntaxError into the same
// Diagnostic type every check in this package produces (spec §4.4), using
// the offending token's own position rather than the multi-line,
// source-annotated text SyntaxError.Error() would otherwise produce --
// diag.Render builds that annotation itself, from the same source every
// other diagnostic in the report is rendered against, so letting goccy
// render its own copy would print the snippet twice in two different
// formats.
func syntaxErrorDiagnostic(file string, err *yaml.SyntaxError) diag.Diagnostic {
	tok := err.GetToken()
	d := diag.Diagnostic{
		Severity: diag.Error,
		File:     file,
		Message:  err.GetMessage(),
	}
	if tok != nil && tok.Position != nil {
		start, end := spanOf(tok)
		d.Pos = start
		d.EndColumn = end.Column
	}
	return d
}

// tagDefaultHint is the hint of every refused tag that sits on a `default:`,
// whether buildDefault reached it as a node or tagDiagnostic read it off a
// syntax error.
const tagDefaultHint = "remove the tag; the field's `type:` decides how the value is read"

// tagOtherHint is the hint of a refused tag anywhere else.
const tagOtherHint = "remove the tag; lapigo reads every value as written"

// tagDiagnostic recognises a syntax error that is a tag lapigo refuses, and
// reports it as that (issue #95, spec §13 2026-12-12).
//
// goccy cannot build a node for a tag that has no value to qualify (`default:
// !!str }`, `default: !!null` followed by the next key), nor for a verbatim
// tag in a flow mapping, whose commas its scanner takes for entry
// separators. It fails first, with its own text ("unexpected scalar value
// type") at the token after the tag, so the resolver never sees a node and
// buildDefault's refusal of a tag is out of reach. The diagnostic that
// replaces it names the tag and spans it.
//
// The test is structural, not textual: the error token's predecessor, past
// any comments, is a tag token. goccy's wording is never read, so a library
// that rewords its errors changes nothing here. The tag is blamed even when
// the error is one that a tag with a value would also have caused (`!!map
// x`): lapigo refuses every tag, so the author has to remove it either way.
//
// src is the text goccy parsed, after stripBOM, since the positions it
// reports are offsets into that text.
func tagDiagnostic(file string, src []byte, err *yaml.SyntaxError) (diag.Diagnostic, bool) {
	tk := err.GetToken()
	if tk == nil {
		return diag.Diagnostic{}, false
	}
	tag := tk.Prev
	for tag != nil && tag.Type == token.CommentType {
		tag = tag.Prev
	}
	if tag == nil || tag.Type != token.TagType || tag.Position == nil {
		return diag.Diagnostic{}, false
	}

	start, end := spanOf(tag)
	text := tag.Value
	// A verbatim tag, `!<tag:yaml.org,2002:str>`, is cut by goccy at its
	// first comma in a flow mapping, so the token is `!<tag:yaml.org`: the
	// tag is read from the source, up to its closing `>`.
	if strings.HasPrefix(tag.Value, "!<") {
		if line, ok := sourceLine(src, start.Line); ok && start.Column >= 1 {
			if rest := []rune(line); start.Column-1 < len(rest) {
				rest = rest[start.Column-1:]
				if i := strings.IndexRune(string(rest), '>'); i >= 0 {
					n := utf8.RuneCountInString(string(rest)[:i+1])
					end.Column = start.Column + n
					text = string(rest[:n])
				}
			}
		}
	}

	d := diag.Diagnostic{
		Severity:  diag.Error,
		File:      file,
		Pos:       start,
		EndColumn: end.Column,
		Message:   "a value must not carry a tag (`" + text + "`)",
		Hint:      tagOtherHint,
	}
	// `key: !!str`: the key names what the tag is on, as buildDefault's
	// message does with the field's name.
	if colon := tag.Prev; colon != nil && colon.Type == token.MappingValueType && colon.Prev != nil {
		switch colon.Prev.Type {
		case token.StringType, token.SingleQuoteType, token.DoubleQuoteType:
			d.Message = "`" + colon.Prev.Value + "` must not carry a tag (`" + text + "`)"
			if colon.Prev.Value == "default" {
				d.Hint = tagDefaultHint
			}
		}
	}
	return d, true
}

// sourceLine returns the text of the 1-based line n of src, without its
// `\n` (a `\r` before it stays; nothing here looks at the end of the line).
func sourceLine(src []byte, n int) (string, bool) {
	if n < 1 {
		return "", false
	}
	for _, l := range bytes.Split(src, []byte("\n")) {
		n--
		if n == 0 {
			return string(l), true
		}
	}
	return "", false
}
