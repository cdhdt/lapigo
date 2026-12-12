package parse

import (
	"bytes"
	"strings"
	"unicode/utf8"

	yaml "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/token"

	"github.com/cdhdt/lapigo/internal/diag"
	"github.com/cdhdt/lapigo/internal/source"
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
// separators, nor for a tag written right against a closing bracket
// (`default: !!str}`, `[draft, !!str]`). It fails first, with its own text,
// so the resolver never sees a node and buildDefault's refusal of a tag is
// out of reach. The diagnostic that replaces it names the tag and spans it.
//
// The test is structural, not textual (see findTag for the three shapes the
// error takes): goccy's wording is never read, so a library that rewords its
// errors changes nothing here. The tag is blamed even when the error is one
// that a tag with a value would also have caused (`!!map x`): lapigo
// refuses every tag, so the author has to remove it either way.
//
// src is the text goccy parsed, after stripBOM, since the positions it
// reports are offsets into that text.
func tagDiagnostic(file string, src []byte, err *yaml.SyntaxError) (diag.Diagnostic, bool) {
	tk := err.GetToken()
	if tk == nil {
		return diag.Diagnostic{}, false
	}
	t, ok := findTag(tk, src)
	if !ok {
		return diag.Diagnostic{}, false
	}

	d := diag.Diagnostic{
		Severity:  diag.Error,
		File:      file,
		Pos:       t.start,
		EndColumn: t.end.Column,
		Message:   "a value must not carry a tag (`" + t.text + "`)",
		Hint:      tagOtherHint,
	}
	// `key: !!str`: the key names what the tag is on, as buildDefault's
	// message does with the field's name.
	if colon := t.before; colon != nil && colon.Type == token.MappingValueType && colon.Prev != nil {
		switch colon.Prev.Type {
		case token.StringType, token.SingleQuoteType, token.DoubleQuoteType:
			d.Message = "`" + colon.Prev.Value + "` must not carry a tag (`" + t.text + "`)"
			if colon.Prev.Value == "default" {
				d.Hint = tagDefaultHint
			}
		}
	}
	return d, true
}

// foundTag is a refused tag as findTag located it: where it is written, what
// is written, and the token in front of it (the `:` of `key: !!str`).
type foundTag struct {
	start, end source.Pos
	text       string
	before     *token.Token
}

// findTag locates the tag a syntax error is about, from the error token tk.
// goccy's error has one of three shapes when a tag is the cause, none of
// which depends on its wording:
//
//  1. The error token follows a tag token, comments aside: the tag has no
//     value (`default: !!str }`), or is a verbatim tag cut at its comma.
//  2. The error token is an Invalid one that starts with `!`: the scanner
//     met `{` or `}` inside a tag, as in `default: !!str}`. Its text is the
//     whitespace, the tag and that character, and its position is the
//     character's.
//  3. The error token is the `[` of a flow sequence goccy found no end for:
//     the scanner reads `!!str]` as one tag token, so the `]` that closes
//     the sequence is inside the tag. The first such tag after the `[` is
//     blamed.
func findTag(tk *token.Token, src []byte) (foundTag, bool) {
	if tk.Type == token.InvalidType {
		return invalidTag(tk, src)
	}
	prev := tk.Prev
	for prev != nil && prev.Type == token.CommentType {
		prev = prev.Prev
	}
	if prev != nil && prev.Type == token.TagType {
		return tagToken(prev, src)
	}
	if tk.Type == token.SequenceStartType {
		for t := tk.Next; t != nil; t = t.Next {
			if t.Type == token.TagType && !isVerbatim(t.Value) && strings.Contains(t.Value, "]") {
				return tagToken(t, src)
			}
		}
	}
	return foundTag{}, false
}

// isVerbatim reports whether a tag token's text is a verbatim tag,
// `!<tag:yaml.org,2002:str>`.
func isVerbatim(tag string) bool { return strings.HasPrefix(tag, "!<") }

// tagToken reads where the tag token tag is written. Two things goccy gets
// wrong are corrected from what the tag can be:
//
//   - A verbatim tag in a flow mapping is cut at its first comma, so the
//     token is `!<tag:yaml.org`: the tag is read from the source, up to its
//     closing `>`.
//   - Any other tag stops at a flow indicator, but the scanner lets `]` run
//     on into the token (`!!str]`): the tag is cut before it.
func tagToken(tag *token.Token, src []byte) (foundTag, bool) {
	if tag.Position == nil {
		return foundTag{}, false
	}
	start, end := spanOf(tag)
	text := tag.Value
	if isVerbatim(text) {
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
	} else if i := strings.IndexByte(text, ']'); i >= 0 {
		text = text[:i]
		end = source.Pos{Line: start.Line, Column: start.Column + utf8.RuneCountInString(text)}
	}
	return foundTag{start: start, end: end, text: text, before: tag.Prev}, true
}

// invalidTag reads the tag out of the Invalid token goccy's scanner produces
// when `{` or `}` ends a tag. The source line is checked: a `!` must stand at
// the column computed from the token's position, or this is not the shape it
// was taken for and the error is left to be reported as goccy's own.
func invalidTag(tk *token.Token, src []byte) (foundTag, bool) {
	if tk.Position == nil {
		return foundTag{}, false
	}
	raw := []rune(strings.TrimSpace(tk.Value))
	if len(raw) < 2 || raw[0] != '!' {
		return foundTag{}, false
	}
	start := source.Pos{Line: tk.Position.Line, Column: tk.Position.Column - len(raw) + 1}
	line, ok := sourceLine(src, start.Line)
	if !ok || start.Column < 1 || start.Column > len([]rune(line)) || []rune(line)[start.Column-1] != '!' {
		return foundTag{}, false
	}
	// The tag ends where the scanner's last character, `{` or `}`, begins,
	// and at the first `]` before it (`[a, !!str]}`: the scanner lets that
	// one run on into the tag, see tagToken).
	text := string(raw[:len(raw)-1])
	if i := strings.IndexByte(text, ']'); i >= 0 {
		text = text[:i]
	}
	end := source.Pos{Line: start.Line, Column: start.Column + utf8.RuneCountInString(text)}
	return foundTag{start: start, end: end, text: text, before: tk.Prev}, true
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
